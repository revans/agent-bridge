package main

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func testRegistry(t *testing.T) *Registry {
	t.Helper()
	return NewRegistry(filepath.Join(t.TempDir(), "sessions.yaml"))
}

func self() Entry {
	return Entry{Harness: "claude", UUID: "u-self", PID: os.Getpid(), PIDStart: pidStart(os.Getpid())}
}

func TestUpsertReplacesSameHarnessAndUUID(t *testing.T) {
	r := testRegistry(t)
	a := self()
	a.Name = "first"
	b := self()
	b.Name = "second"
	if err := r.Register(a); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(b); err != nil {
		t.Fatal(err)
	}
	got, err := r.List(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "second" {
		t.Fatalf("want one entry named second, got %+v", got)
	}
}

func TestSameUUIDOnDifferentHarnessesStaysSeparate(t *testing.T) {
	r := testRegistry(t)
	a := self()
	b := self()
	b.Harness = "codex"
	r.Register(a)
	r.Register(b)
	got, _ := r.List(false)
	if len(got) != 2 {
		t.Fatalf("want 2 entries, got %+v", got)
	}
}

func TestUnregisterRemovesByHarnessAndUUID(t *testing.T) {
	r := testRegistry(t)
	r.Register(self())
	if err := r.Unregister("claude", "u-self"); err != nil {
		t.Fatal(err)
	}
	got, _ := r.List(false)
	if len(got) != 0 {
		t.Fatalf("want empty, got %+v", got)
	}
}

func TestUnregisterUnknownIsNotAnError(t *testing.T) {
	r := testRegistry(t)
	if err := r.Unregister("codex", "nope"); err != nil {
		t.Fatalf("a hook must not fail on a missing entry: %v", err)
	}
}

func TestListHidesDeadUnlessAll(t *testing.T) {
	r := testRegistry(t)
	dead := Entry{Harness: "codex", UUID: "u-dead", PID: 2147483000, PIDStart: 1}
	r.Register(self())
	r.Register(dead)
	live, _ := r.List(false)
	if len(live) != 1 || live[0].UUID != "u-self" {
		t.Fatalf("live list wrong: %+v", live)
	}
	all, _ := r.List(true)
	if len(all) != 2 {
		t.Fatalf("all list wrong: %+v", all)
	}
}

func TestPidReuseWithDifferentStartTimeIsDead(t *testing.T) {
	e := self()
	e.PIDStart = e.PIDStart + 1
	if e.Alive() {
		t.Fatal("same pid with a different start time must count as dead")
	}
}

func TestPruneRemovesDeadAndReportsCount(t *testing.T) {
	r := testRegistry(t)
	r.Register(self())
	r.Register(Entry{Harness: "codex", UUID: "u-dead", PID: 2147483000, PIDStart: 1})
	n, err := r.Prune()
	if err != nil || n != 1 {
		t.Fatalf("want 1 pruned, got %d err %v", n, err)
	}
	all, _ := r.List(true)
	if len(all) != 1 {
		t.Fatalf("want 1 left, got %+v", all)
	}
}

func TestConcurrentRegistersLoseNothing(t *testing.T) {
	r := testRegistry(t)
	var wg sync.WaitGroup
	for i := 0; i < 25; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e := self()
			e.UUID = "u-" + string(rune('a'+i))
			if err := r.Register(e); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	got, _ := r.List(false)
	if len(got) != 25 {
		t.Fatalf("lost entries: want 25, got %d", len(got))
	}
}

func TestMissingFileListsEmpty(t *testing.T) {
	r := testRegistry(t)
	got, err := r.List(true)
	if err != nil || len(got) != 0 {
		t.Fatalf("want empty and no error, got %+v %v", got, err)
	}
}

func TestFileIsMode0600(t *testing.T) {
	r := testRegistry(t)
	r.Register(self())
	info, err := os.Stat(r.path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("want 0600, got %v", info.Mode().Perm())
	}
}
