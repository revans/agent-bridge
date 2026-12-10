package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The file shapes are the ones the three tools wrote after a rename on 2026-12-10.
func TestWithCurrentNamesReadsEachToolsOwnName(t *testing.T) {
	claude, codex, grok := t.TempDir(), t.TempDir(), t.TempDir()
	env := map[string]string{"CLAUDE_CONFIG_DIR": claude, "CODEX_HOME": codex, "GROK_HOME": grok}
	writeFile(t, filepath.Join(claude, "sessions", "11.json"), `{"pid":11,"sessionId":"c-1","name":"reviewer","nameSource":"user"}`)
	writeFile(t, filepath.Join(claude, "sessions", "12.json"), `{"pid":12,"sessionId":"someone-else","name":"stale"}`)
	writeFile(t, filepath.Join(codex, "session_index.jsonl"),
		`{"id":"x-1","thread_name":"first title"}`+"\nnot json\n"+`{"id":"x-1","thread_name":"builder"}`+"\n"+`{"id":"x-2","thread_name":"other"}`+"\n")
	writeFile(t, filepath.Join(grok, "sessions", "%2Fwork", "g-1", "summary.json"), `{"generated_title":"line one\nline\ttwo","title_is_manual":true}`)

	cases := []struct {
		name string
		in   Entry
		want string
	}{
		{"claude replaces the name from the hook", Entry{Harness: "claude", UUID: "c-1", PID: 11, Name: "old"}, "reviewer"},
		{"claude file of another session is ignored", Entry{Harness: "claude", UUID: "c-2", PID: 12, Name: "kept"}, "kept"},
		{"codex takes the last line for the id", Entry{Harness: "codex", UUID: "x-1"}, "builder"},
		{"codex without a name stays unnamed", Entry{Harness: "codex", UUID: "x-3"}, ""},
		{"grok title, control characters flattened", Entry{Harness: "grok", UUID: "g-1"}, "line one line two"},
		{"grok without a summary", Entry{Harness: "grok", UUID: "g-2"}, ""},
		{"a uuid cannot act as a glob", Entry{Harness: "grok", UUID: "*"}, ""},
	}
	for _, c := range cases {
		got := withCurrentNames([]Entry{c.in}, func(k string) string { return env[k] })
		if got[0].Name != c.want {
			t.Errorf("%s: name = %q, want %q", c.name, got[0].Name, c.want)
		}
	}
}

func TestListAndSendUseTheCurrentName(t *testing.T) {
	claude, reg := t.TempDir(), testRegistry(t)
	e := self()
	if err := reg.Register(e); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(claude, "sessions", fmt.Sprintf("%d.json", e.PID)), `{"sessionId":"u-self","name":"renamed"}`)
	getenv := func(k string) string {
		return map[string]string{"CLAUDE_CONFIG_DIR": claude}[k]
	}

	var out strings.Builder
	if err := runList(nil, &out, reg, getenv); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "renamed") {
		t.Errorf("list does not show the name:\n%s", out.String())
	}

	var sent Entry
	tr := Transports{"unix-socket": func(to Entry, _ string) error { sent = to; return nil }}
	err := runSend([]string{"--to", "renamed", "hi"}, nil, &out, getenv, reg, sendLogFor(reg), tr, "", time.Now)
	if err != nil || sent.UUID != "u-self" {
		t.Fatalf("send by current name: sent %+v, err %v", sent, err)
	}
}
