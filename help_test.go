package main

import (
	"strings"
	"testing"
)

func TestHelpShowsTheTitleAndTheCommands(t *testing.T) {
	for _, arg := range []string{"help", "--help", "-h"} {
		out, err := runCLI(t, t.TempDir(), "", arg)
		if err != nil || !strings.HasPrefix(out, banner) || !strings.Contains(out, usage) {
			t.Errorf("%s: %q, %v", arg, out, err)
		}
	}
}

// The title must not wrap in an ordinary terminal.
func TestBannerFitsEightyColumns(t *testing.T) {
	for _, line := range strings.Split(banner, "\n") {
		if len(line) > 80 {
			t.Errorf("%d columns: %q", len(line), line)
		}
	}
}
