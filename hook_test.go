package main

import (
	"strings"
	"testing"
)

func TestClaudeEntryFromHook(t *testing.T) {
	stdin := `{"session_id":"abc","cwd":"/work","session_title":"my session","hook_event_name":"SessionStart"}`
	env := map[string]string{"CLAUDE_PID": "4242", "CLAUDE_CODE_MESSAGING_SOCKET": "/run/user/1000/cc-socks/4242.sock"}
	e, err := EntryFromHook("claude", strings.NewReader(stdin), func(k string) string { return env[k] }, 1)
	if err != nil {
		t.Fatal(err)
	}
	if e.UUID != "abc" || e.Name != "my session" || e.CWD != "/work" || e.PID != 4242 || e.Socket != "/run/user/1000/cc-socks/4242.sock" {
		t.Fatalf("wrong entry: %+v", e)
	}
}

func TestCodexIgnoresInheritedEnvUUID(t *testing.T) {
	// The probe showed CODEX_SESSION_ID in a hook is the PARENT session's id. stdin is the truth.
	stdin := `{"session_id":"from-stdin","cwd":"/work"}`
	env := map[string]string{"CODEX_SESSION_ID": "inherited-parent", "CODEX_THREAD_ID": "inherited-parent"}
	e, err := EntryFromHook("codex", strings.NewReader(stdin), func(k string) string { return env[k] }, 1)
	if err != nil {
		t.Fatal(err)
	}
	if e.UUID != "from-stdin" {
		t.Fatalf("must use stdin session_id, got %q", e.UUID)
	}
	if e.Name != "" {
		t.Fatalf("codex has no name field, got %q", e.Name)
	}
}

func TestHookWithoutSessionIDIsAnError(t *testing.T) {
	_, err := EntryFromHook("codex", strings.NewReader(`{"cwd":"/x"}`), func(string) string { return "" }, 1)
	if err == nil {
		t.Fatal("want an error when session_id is missing")
	}
}

func TestHookWithBadJSONIsAnError(t *testing.T) {
	_, err := EntryFromHook("claude", strings.NewReader(`not json`), func(string) string { return "" }, 1)
	if err == nil {
		t.Fatal("want an error for bad json")
	}
}

func TestUnknownHarnessIsAnError(t *testing.T) {
	_, err := EntryFromHook("gemini", strings.NewReader(`{"session_id":"x"}`), func(string) string { return "" }, 1)
	if err == nil {
		t.Fatal("want an error for unknown harness")
	}
}

// Every registered harness must be describable enough to register a session, so a
// new entry (grok) that forgets a field fails here and not in a user's hook.
func TestEveryHarnessIsComplete(t *testing.T) {
	for _, h := range harnesses {
		t.Run(h.Name, func(t *testing.T) {
			if h.Name == "" || h.ProcessName == "" {
				t.Fatalf("harness needs a Name and a ProcessName: %+v", h)
			}
			got, err := LookupHarness(h.Name)
			if err != nil || got.Name != h.Name {
				t.Fatalf("LookupHarness(%q) = %+v, %v", h.Name, got, err)
			}
		})
	}
}

func TestHarnessNamesAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for _, h := range harnesses {
		if seen[h.Name] {
			t.Fatalf("duplicate harness %q", h.Name)
		}
		seen[h.Name] = true
	}
}
