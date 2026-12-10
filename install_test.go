package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fixture struct {
	dir, claude, codex, binDir, self string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	d := t.TempDir()
	f := fixture{dir: d, claude: filepath.Join(d, "settings.json"), codex: filepath.Join(d, "config.toml"), binDir: filepath.Join(d, "bin"), self: filepath.Join(d, "self-binary")}
	must(t, os.WriteFile(f.claude, []byte(sampleSettings), 0o600))
	must(t, os.WriteFile(f.codex, []byte(sampleCodex), 0o640))
	must(t, os.WriteFile(f.self, []byte("binary-v1"), 0o755))
	return f
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f fixture) opts(apply bool) InstallOptions {
	return InstallOptions{
		Apply: apply, BinDir: f.binDir, Self: f.self, Home: filepath.Join(f.dir, "home"),
		Configs: map[string]string{"claude": f.claude, "codex": f.codex},
		Now:     func() time.Time { return time.Date(2026, 12, 4, 15, 4, 5, 0, time.UTC) },
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	must(t, err)
	return string(b)
}

func TestDryRunChangesNothing(t *testing.T) {
	f := newFixture(t)
	var out bytes.Buffer
	must(t, Install(f.opts(false), &out))
	if read(t, f.claude) != sampleSettings || read(t, f.codex) != sampleCodex {
		t.Fatal("dry run edited a file")
	}
	if _, err := os.Stat(f.binDir); err == nil {
		t.Fatal("dry run created the bin dir")
	}
	if !strings.Contains(out.String(), "dry run") {
		t.Fatalf("output should say it was a dry run:\n%s", out.String())
	}
}

func TestApplyEditsBacksUpAndInstallsTheBinary(t *testing.T) {
	f := newFixture(t)
	var out bytes.Buffer
	must(t, Install(f.opts(true), &out))
	if !strings.Contains(read(t, f.claude), "register --harness claude") || !strings.Contains(read(t, f.codex), "register --harness codex") {
		t.Fatal("configs not edited")
	}
	if got := read(t, filepath.Join(f.binDir, "agent-bridge")); got != "binary-v1" {
		t.Fatalf("binary not copied: %q", got)
	}
	if got := read(t, f.claude+".agent-bridge-bak-20261204-150405"); got != sampleSettings {
		t.Fatal("claude backup missing or wrong")
	}
	if got := read(t, f.codex+".agent-bridge-bak-20261204-150405"); got != sampleCodex {
		t.Fatal("codex backup missing or wrong")
	}
	info, _ := os.Stat(f.codex)
	if info.Mode().Perm() != 0o640 {
		t.Fatalf("file mode changed to %v", info.Mode().Perm())
	}
}

func TestSecondApplyChangesAndBacksUpNothing(t *testing.T) {
	f := newFixture(t)
	must(t, Install(f.opts(true), &bytes.Buffer{}))
	before := read(t, f.claude)
	later := f.opts(true)
	later.Now = func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) }
	must(t, Install(later, &bytes.Buffer{}))
	if read(t, f.claude) != before {
		t.Fatal("second apply changed the file")
	}
	if _, err := os.Stat(f.claude + ".agent-bridge-bak-20261205-090000"); err == nil {
		t.Fatal("second apply made a backup though nothing changed")
	}
}

func TestUninstallRestoresBothFiles(t *testing.T) {
	f := newFixture(t)
	must(t, Install(f.opts(true), &bytes.Buffer{}))
	must(t, Uninstall(f.opts(true), &bytes.Buffer{}))
	if read(t, f.claude) != sampleSettings || read(t, f.codex) != sampleCodex {
		t.Fatal("uninstall did not restore the originals")
	}
}

func TestAForeignCodexHooksSettingStopsBeforeAnyWrite(t *testing.T) {
	f := newFixture(t)
	must(t, os.WriteFile(f.codex, []byte("hooks = {}\n"), 0o600))
	err := Install(f.opts(true), &bytes.Buffer{})
	if err == nil {
		t.Fatal("want an error")
	}
	if read(t, f.claude) != sampleSettings {
		t.Fatal("claude was edited although codex refused: nothing may be written when any file fails")
	}
	if _, statErr := os.Stat(f.binDir); statErr == nil {
		t.Fatal("binary installed although codex refused")
	}
}

func TestMissingConfigFilesAreCreatedOnApply(t *testing.T) {
	f := newFixture(t)
	os.Remove(f.claude)
	os.Remove(f.codex)
	must(t, Install(f.opts(true), &bytes.Buffer{}))
	if !strings.Contains(read(t, f.claude), "agent-bridge") || !strings.Contains(read(t, f.codex), "agent-bridge") {
		t.Fatal("missing files should be created")
	}
}

func TestBinDirWithASpaceIsRefused(t *testing.T) {
	f := newFixture(t)
	o := f.opts(false)
	o.BinDir = filepath.Join(f.dir, "has space")
	if err := Install(o, &bytes.Buffer{}); err == nil {
		t.Fatal("hook commands are not quoted, so a space must be refused")
	}
}
