package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"
)

func runCLI(t *testing.T, home, stdin string, args ...string) (string, error) {
	t.Helper()
	env := map[string]string{"AGENT_BRIDGE_HOME": home, "CLAUDE_PID": strconv.Itoa(os.Getpid())}
	var out bytes.Buffer
	err := run(args, strings.NewReader(stdin), &out, func(k string) string { return env[k] }, os.Getpid())
	return out.String(), err
}

func TestRegisterListUnregisterRoundTrip(t *testing.T) {
	home := t.TempDir()
	hook := `{"session_id":"s-1","cwd":"/w","session_title":"demo"}`
	if _, err := runCLI(t, home, hook, "register", "--harness", "claude"); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, home, "", "list")
	if err != nil || !strings.Contains(out, "s-1") || !strings.Contains(out, "demo") {
		t.Fatalf("list should show the session: %q %v", out, err)
	}
	if _, err := runCLI(t, home, hook, "unregister", "--harness", "claude"); err != nil {
		t.Fatal(err)
	}
	out, _ = runCLI(t, home, "", "list")
	if strings.Contains(out, "s-1") {
		t.Fatalf("session should be gone: %q", out)
	}
}

func TestCommandErrors(t *testing.T) {
	cases := []struct {
		name  string
		args  []string
		stdin string
	}{
		{"no command", nil, ""},
		{"unknown command", []string{"frobnicate"}, ""},
		{"register without harness", []string{"register"}, `{"session_id":"x"}`},
		{"register unknown harness", []string{"register", "--harness", "nope"}, `{"session_id":"x"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := runCLI(t, t.TempDir(), c.stdin, c.args...); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}
