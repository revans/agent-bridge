package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const binaryName = "agent-bridge"

// InstallOptions says what to change and where. Config paths default to each
// harness's own file; Configs overrides them by harness name (used by tests and
// by a dry run against a copy).
type InstallOptions struct {
	Apply   bool              // false = a dry run that writes nothing
	BinDir  string            // where the binary goes, e.g. ~/.local/bin
	Home    string            // the user's home: configs, notes and skills live under it
	Self    string            // the binary to copy there
	Configs map[string]string // harness name -> config path override
	Now     func() time.Time
}

// editor adds or removes the bridge's hooks in one config format.
type editor struct {
	add    func(raw []byte, bin string) ([]byte, bool, error)
	remove func(raw []byte) ([]byte, bool, error)
}

func editorFor(format string) (editor, error) {
	switch format {
	case "claude-json":
		return editor{add: claudeInstall, remove: claudeUninstall}, nil
	case "codex-toml":
		return editor{add: textEdit2(codexInstall), remove: textEdit1(codexUninstall)}, nil
	}
	return editor{}, fmt.Errorf("no editor for config format %q", format)
}

func textEdit2(f func(string, string) (string, bool, error)) func([]byte, string) ([]byte, bool, error) {
	return func(raw []byte, bin string) ([]byte, bool, error) {
		out, changed, err := f(string(raw), bin)
		return []byte(out), changed, err
	}
}

func textEdit1(f func(string) (string, bool, error)) func([]byte) ([]byte, bool, error) {
	return func(raw []byte) ([]byte, bool, error) {
		out, changed, err := f(string(raw))
		return []byte(out), changed, err
	}
}

// configChange is one config file and what editing it would do.
type configChange struct {
	harness, path string
	existed       bool
	mode          os.FileMode
	before, after []byte
	changed       bool
	delete        bool // remove the file instead of writing after
}

// Install adds the hooks to every managed harness config and puts the binary in
// BinDir. It plans every change first and writes nothing if any plan fails.
func Install(o InstallOptions, w io.Writer) error {
	if strings.ContainsAny(o.BinDir, " \t\"'") {
		return fmt.Errorf("bin dir %q has a space or quote; hook commands are not quoted, so use another directory", o.BinDir)
	}
	bin := filepath.Join(o.BinDir, binaryName)
	changes, err := planConfigs(o, func(e editor, raw []byte) ([]byte, bool, error) { return e.add(raw, bin) })
	if err != nil {
		return err
	}
	docs, err := planDocs(o, false)
	if err != nil {
		return err
	}
	needBinary, err := binaryNeedsInstall(o.Self, bin)
	if err != nil {
		return err
	}
	describe(w, o, changes, "add hooks to", "hooks already present in")
	describe(w, o, docs, "write", "already current:")
	fmt.Fprintf(w, "binary: %s\n", map[bool]string{true: "install " + bin, false: bin + " is current"}[needBinary])
	if !o.Apply {
		fmt.Fprintln(w, "dry run: nothing written. Run again with --apply.")
		return nil
	}
	if needBinary {
		if err := installBinary(o.Self, o.BinDir, bin); err != nil {
			return err
		}
	}
	if err := applyChanges(o, append(changes, docs...), w); err != nil {
		return err
	}
	fmt.Fprintln(w, "Restart open sessions so they pick this up.")
	fmt.Fprintln(w, "Grok receives only in leader mode: add use_leader = true under [cli] in ~/.grok/config.toml.")
	return nil
}

// Uninstall removes only what install added. It leaves the binary alone.
func Uninstall(o InstallOptions, w io.Writer) error {
	changes, err := planConfigs(o, func(e editor, raw []byte) ([]byte, bool, error) { return e.remove(raw) })
	if err != nil {
		return err
	}
	docs, err := planDocs(o, true)
	if err != nil {
		return err
	}
	describe(w, o, changes, "remove hooks from", "no agent-bridge hooks in")
	describe(w, o, docs, "remove from", "nothing to remove in")
	if !o.Apply {
		fmt.Fprintln(w, "dry run: nothing written. Run again with --apply.")
		return nil
	}
	return applyChanges(o, append(changes, docs...), w)
}

func planConfigs(o InstallOptions, edit func(editor, []byte) ([]byte, bool, error)) ([]configChange, error) {
	var out []configChange
	for _, h := range harnesses {
		if h.ConfigFormat == "" {
			continue
		}
		path := configPath(h, o)
		ed, err := editorFor(h.ConfigFormat)
		if err != nil {
			return nil, err
		}
		c, err := readConfig(h.Name, path)
		if err != nil {
			return nil, err
		}
		c.after, c.changed, err = edit(ed, c.before)
		if err != nil {
			return nil, fmt.Errorf("%s (%s): %w", h.Name, path, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func configPath(h Harness, o InstallOptions) string {
	if p := o.Configs[h.Name]; p != "" {
		return p
	}
	if rest, ok := strings.CutPrefix(h.ConfigFile, "~/"); ok {
		return filepath.Join(o.Home, rest)
	}
	return h.ConfigFile
}

func readConfig(harness, path string) (configChange, error) {
	c := configChange{harness: harness, path: path, mode: 0o600}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, fmt.Errorf("read %s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return c, fmt.Errorf("stat %s: %w", path, err)
	}
	c.existed, c.mode, c.before = true, info.Mode().Perm(), raw
	return c, nil
}

func describe(w io.Writer, o InstallOptions, changes []configChange, did, nothing string) {
	for _, c := range changes {
		verb := nothing
		if c.changed {
			verb = did
		}
		fmt.Fprintf(w, "%-7s %s %s\n", c.harness, verb, c.path)
	}
}

func applyChanges(o InstallOptions, changes []configChange, w io.Writer) error {
	stamp := o.Now().Format("20060102-150405")
	for _, c := range changes {
		if !c.changed {
			continue
		}
		if !c.existed {
			if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
				return fmt.Errorf("create directory for %s: %w", c.path, err)
			}
		} else if !bytes.Equal(c.before, skillText) { // our own skill needs no backup
			backup := c.path + ".agent-bridge-bak-" + stamp
			if err := writeFileAtomic(backup, c.before, c.mode); err != nil {
				return fmt.Errorf("back up %s: %w", c.path, err)
			}
			fmt.Fprintf(w, "backup  %s\n", backup)
		}
		if c.delete {
			if err := os.Remove(c.path); err != nil {
				return fmt.Errorf("remove %s: %w", c.path, err)
			}
			if filepath.Base(filepath.Dir(c.path)) == binaryName {
				os.Remove(filepath.Dir(c.path)) // the skill's own folder; kept if not empty
			}
			continue
		}
		if err := writeFileAtomic(c.path, c.after, c.mode); err != nil {
			return err
		}
	}
	return nil
}

func binaryNeedsInstall(self, dest string) (bool, error) {
	want, err := os.ReadFile(self)
	if err != nil {
		return false, fmt.Errorf("read the binary to install: %w", err)
	}
	have, err := os.ReadFile(dest)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", dest, err)
	}
	return !bytes.Equal(want, have), nil
}

func installBinary(self, dir, dest string) error {
	data, err := os.ReadFile(self)
	if err != nil {
		return fmt.Errorf("read the binary to install: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	return writeFileAtomic(dest, data, 0o755)
}
