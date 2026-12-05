package main

import (
	"os"
	"testing"
)

func TestPidStartOfSelfIsStable(t *testing.T) {
	a, b := pidStart(os.Getpid()), pidStart(os.Getpid())
	if a == 0 || a != b {
		t.Fatalf("want a stable nonzero start time, got %d and %d", a, b)
	}
}

func TestPidStartOfMissingProcessIsZero(t *testing.T) {
	if got := pidStart(2147483000); got != 0 {
		t.Fatalf("want 0, got %d", got)
	}
}

func TestFindAncestorByExeName(t *testing.T) {
	// the test binary is not named "nope", so no ancestor matches
	if pid := findAncestor(os.Getpid(), "definitely-not-a-process"); pid != 0 {
		t.Fatalf("want 0, got %d", pid)
	}
	// our own exe name matches when we start at our own pid
	name := exeBase(os.Getpid())
	if pid := findAncestor(os.Getpid(), name); pid != os.Getpid() {
		t.Fatalf("want self %d, got %d", os.Getpid(), pid)
	}
}
