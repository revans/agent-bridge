package main

import (
	"os"
	"testing"
)

func TestStateOpenForALiveProcessInOurNamespace(t *testing.T) {
	e := liveEntry("claude", "u", "")
	e.PIDNS = ownPIDNS()
	if got := e.State(); got != "open" {
		t.Fatalf("got %q", got)
	}
}

func TestStateDeadForAGoneProcessInOurNamespace(t *testing.T) {
	e := Entry{Harness: "claude", UUID: "u", PID: 2147483000, PIDStart: 1, PIDNS: ownPIDNS()}
	if got := e.State(); got != "dead" || e.Alive() {
		t.Fatalf("got %q alive=%v", got, e.Alive())
	}
}

// From inside a sandbox's own PID namespace every host pid looks gone. An entry
// registered in another namespace is therefore unverified, never dead.
func TestStateUnverifiedWhenRegisteredInAnotherPIDNamespace(t *testing.T) {
	e := Entry{Harness: "claude", UUID: "u", PID: 2147483000, PIDStart: 1, PIDNS: "pid:[1]"}
	if got := e.State(); got != "unverified" || !e.Alive() {
		t.Fatalf("got %q alive=%v", got, e.Alive())
	}
}

func TestEntriesWithoutANamespaceKeepTheOldPidCheck(t *testing.T) {
	e := Entry{Harness: "codex", UUID: "u", PID: os.Getpid(), PIDStart: pidStart(os.Getpid())}
	if e.State() != "open" {
		t.Fatalf("got %q", e.State())
	}
}

func TestListAndPruneKeepUnverifiedEntries(t *testing.T) {
	r := testRegistry(t)
	r.Register(Entry{Harness: "claude", UUID: "u-other-ns", PID: 2147483000, PIDStart: 1, PIDNS: "pid:[1]"})
	got, _ := r.List(false)
	if len(got) != 1 {
		t.Fatalf("an unverified entry must be listed: %+v", got)
	}
	n, _ := r.Prune()
	if n != 0 {
		t.Fatalf("prune must not remove what it cannot verify, removed %d", n)
	}
}

func TestResolveTargetAcceptsAnUnverifiedEntry(t *testing.T) {
	e := Entry{Harness: "claude", UUID: "abcdef01-1", Name: "peer", PID: 2147483000, PIDStart: 1, PIDNS: "pid:[1]"}
	if _, err := ResolveTarget([]Entry{e}, "peer"); err != nil {
		t.Fatalf("want it resolved: %v", err)
	}
}

func TestHookRecordsThePIDNamespaceOfTheToolProcess(t *testing.T) {
	if nsOf(os.Getpid()) == "" || nsOf(os.Getpid()) != ownPIDNS() {
		t.Fatalf("nsOf(self)=%q ownPIDNS=%q", nsOf(os.Getpid()), ownPIDNS())
	}
	if nsOf(2147483000) != "" {
		t.Fatal("a missing process has no namespace")
	}
}

func TestAnyWriteBackfillsTheNamespaceOfLiveLegacyEntries(t *testing.T) {
	r := testRegistry(t)
	legacy := self()
	legacy.UUID = "legacy"
	r.Register(legacy) // no PIDNS: written before the field existed
	r.Register(Entry{Harness: "claude", UUID: "other", PID: os.Getpid(), PIDStart: pidStart(os.Getpid())})
	all, _ := r.List(true)
	for _, e := range all {
		if e.PIDNS == "" {
			t.Errorf("%s was not backfilled", e.UUID)
		}
	}
}

func TestBackfillLeavesDeadEntriesAlone(t *testing.T) {
	r := testRegistry(t)
	r.Register(Entry{Harness: "codex", UUID: "dead", PID: 2147483000, PIDStart: 1})
	r.Register(self())
	all, _ := r.List(true)
	for _, e := range all {
		if e.UUID == "dead" && e.PIDNS != "" {
			t.Fatal("a dead entry has no namespace to record")
		}
	}
}
