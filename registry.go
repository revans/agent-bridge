package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"gopkg.in/yaml.v3"
)

// Entry is one open session on one harness.
type Entry struct {
	Harness  string `yaml:"harness"`
	Name     string `yaml:"name,omitempty"`
	UUID     string `yaml:"uuid"`
	PID      int    `yaml:"pid"`
	PIDStart uint64 `yaml:"pid_start"`
	PIDNS    string `yaml:"pid_ns,omitempty"` // the tool process's PID namespace when it registered
	Socket   string `yaml:"socket,omitempty"`
	CWD      string `yaml:"cwd,omitempty"`
	Started  string `yaml:"started,omitempty"`
}

// State is "open", "dead" or "unverified". A process cannot be checked from another
// PID namespace, as when a sandboxed tool such as Codex runs this command: there every
// host pid looks gone. An entry registered in a different namespace is "unverified",
// never "dead". Otherwise the pid must exist with the start time recorded.
func (e Entry) State() string {
	if e.PIDNS != "" && e.PIDNS != ownPIDNS() {
		return "unverified"
	}
	if processAlive(e.PID) && pidStart(e.PID) == e.PIDStart {
		return "open"
	}
	return "dead"
}

// Alive is true unless the entry is provably dead.
func (e Entry) Alive() bool { return e.State() != "dead" }

func (e Entry) sameSession(harness, uuid string) bool {
	return e.Harness == harness && e.UUID == uuid
}

type file struct {
	Sessions []Entry `yaml:"sessions"`
}

// Registry is the one YAML file of open sessions. Every change takes an exclusive
// lock, reads the file, edits it and renames a temp file over it, so concurrent
// hooks lose nothing and a reader never sees a half-written file.
type Registry struct{ path string }

func NewRegistry(path string) *Registry { return &Registry{path: path} }

// Register adds the entry, replacing any entry for the same harness and uuid.
func (r *Registry) Register(e Entry) error {
	return r.update(func(in []Entry) []Entry {
		return append(without(in, e.Harness, e.UUID), e)
	})
}

// Unregister removes the entry. A missing entry is not an error.
func (r *Registry) Unregister(harness, uuid string) error {
	return r.update(func(in []Entry) []Entry { return without(in, harness, uuid) })
}

// Prune removes entries whose process is gone and returns how many it removed.
func (r *Registry) Prune() (int, error) {
	removed := 0
	err := r.update(func(in []Entry) []Entry {
		var keep []Entry
		for _, e := range in {
			if e.Alive() {
				keep = append(keep, e)
			}
		}
		removed = len(in) - len(keep)
		return keep
	})
	return removed, err
}

// List returns the entries; with all false it leaves out the dead ones.
func (r *Registry) List(all bool) ([]Entry, error) {
	entries, err := r.read()
	if err != nil || all {
		return entries, err
	}
	var live []Entry
	for _, e := range entries {
		if e.Alive() {
			live = append(live, e)
		}
	}
	return live, nil
}

func without(in []Entry, harness, uuid string) []Entry {
	var out []Entry
	for _, e := range in {
		if !e.sameSession(harness, uuid) {
			out = append(out, e)
		}
	}
	return out
}

func (r *Registry) update(edit func([]Entry) []Entry) error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return fmt.Errorf("create registry directory: %w", err)
	}
	unlock, err := r.lock()
	if err != nil {
		return err
	}
	defer unlock()
	current, err := r.read()
	if err != nil {
		return err
	}
	return r.write(backfillNamespaces(edit(current)))
}

func (r *Registry) lock() (func(), error) {
	f, err := os.OpenFile(r.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock registry: %w", err)
	}
	return func() { syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
}

func (r *Registry) read() ([]Entry, error) {
	raw, err := os.ReadFile(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read registry: %w", err)
	}
	var f file
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse registry %s: %w", r.path, err)
	}
	return f.Sessions, nil
}

func (r *Registry) write(entries []Entry) error {
	raw, err := yaml.Marshal(file{Sessions: entries})
	if err != nil {
		return fmt.Errorf("encode registry: %w", err)
	}
	return writeFileAtomic(r.path, raw, 0o600)
}

// backfillNamespaces records the PID namespace of live entries written before the
// field existed, so they stay visible from a sandbox. Dead entries are left alone.
func backfillNamespaces(entries []Entry) []Entry {
	for i := range entries {
		if entries[i].PIDNS == "" && entries[i].State() == "open" {
			entries[i].PIDNS = nsOf(entries[i].PID)
		}
	}
	return entries
}
