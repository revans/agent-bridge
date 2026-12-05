package main

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func liveEntry(harness, uuid, name string) Entry {
	return Entry{Harness: harness, UUID: uuid, Name: name, PID: os.Getpid(), PIDStart: pidStart(os.Getpid())}
}

func TestResolveTargetByUUIDPrefixAndName(t *testing.T) {
	entries := []Entry{
		liveEntry("claude", "aaaa1111-0000", "api-worker"),
		liveEntry("codex", "bbbb2222-0000", ""),
	}
	cases := []struct{ query, want string }{
		{"aaaa1111-0000", "aaaa1111-0000"},
		{"bbbb22", "bbbb2222-0000"},
		{"API-Worker", "aaaa1111-0000"},
	}
	for _, c := range cases {
		got, err := ResolveTarget(entries, c.query)
		if err != nil || got.UUID != c.want {
			t.Errorf("%q: got %+v, %v", c.query, got, err)
		}
	}
}

func TestResolveTargetErrors(t *testing.T) {
	entries := []Entry{
		liveEntry("claude", "abcdef01-1", "twin"),
		liveEntry("claude", "abcdef02-2", "twin"),
		{Harness: "codex", UUID: "dead0000-3", PID: 2147483000, PIDStart: 1},
	}
	for _, q := range []string{"nobody", "abcd", "twin", "dead0000-3", ""} {
		if _, err := ResolveTarget(entries, q); err == nil {
			t.Errorf("%q: want an error", q)
		}
	}
}

func TestResolveTargetAmbiguityNamesTheCandidates(t *testing.T) {
	entries := []Entry{liveEntry("claude", "abcdef01-1", "twin"), liveEntry("codex", "abcdef02-2", "twin")}
	_, err := ResolveTarget(entries, "twin")
	if err == nil || !strings.Contains(err.Error(), "abcdef01-1") || !strings.Contains(err.Error(), "abcdef02-2") {
		t.Fatalf("want an error listing both, got %v", err)
	}
}

func TestEnvelopeCarriesSenderReplyPathAndTheBody(t *testing.T) {
	from := liveEntry("codex", "from-uuid-1", "")
	to := liveEntry("claude", "to-uuid-2", "peer")
	got := Envelope(&from, to, "hello there")
	for _, want := range []string{"codex", "from-uuid-1", "agent-bridge send --to from-uuid-1", "not from your user", "hello there"} {
		if !strings.Contains(got, want) {
			t.Errorf("envelope missing %q:\n%s", want, got)
		}
	}
	if !strings.HasSuffix(got, "hello there") {
		t.Errorf("the body must come last and unchanged:\n%s", got)
	}
}

func TestEnvelopeWithoutAKnownSenderStillWorks(t *testing.T) {
	got := Envelope(nil, liveEntry("claude", "t", "x"), "body")
	if !strings.Contains(got, "unregistered") || !strings.HasSuffix(got, "body") {
		t.Fatalf("got:\n%s", got)
	}
}

func TestSendSocketWritesOneUserMessageLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			got <- "accept: " + err.Error()
			return
		}
		defer c.Close()
		line, _ := bufio.NewReader(c).ReadString('\n')
		got <- line
	}()
	if err := sendSocket(Entry{Socket: path}, "line one\nline two"); err != nil {
		t.Fatal(err)
	}
	var m struct {
		Type    string `json:"type"`
		Message struct {
			Role, Content string
		} `json:"message"`
	}
	select {
	case line := <-got:
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not json: %q", line)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nothing arrived")
	}
	if m.Type != "user" || m.Message.Role != "user" || m.Message.Content != "line one\nline two" {
		t.Fatalf("wrong message: %+v", m)
	}
}

func TestSendSocketFailsWithoutASocket(t *testing.T) {
	if err := sendSocket(Entry{}, "x"); err == nil {
		t.Fatal("want an error for an entry with no socket")
	}
	if err := sendSocket(Entry{Socket: filepath.Join(t.TempDir(), "nope.sock")}, "x"); err == nil {
		t.Fatal("want an error for a socket nobody listens on")
	}
}

func TestSendCodexQueueRunsCodexWithThreadAndMessage(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	fake := filepath.Join(dir, "codex")
	script := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + out + "\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := sendCodexQueue(fake, Entry{UUID: "thread-1"}, "hi\nthere"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(out)
	if got := string(raw); got != "queue\n--thread\nthread-1\n--message\nhi\nthere\n" {
		t.Fatalf("wrong argv: %q", got)
	}
}

func TestSendCodexQueueReportsAFailure(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "codex")
	os.WriteFile(fake, []byte("#!/bin/sh\necho boom >&2\nexit 3\n"), 0o755)
	err := sendCodexQueue(fake, Entry{UUID: "t"}, "x")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("want the tool's stderr in the error, got %v", err)
	}
}

func TestSendLimitStopsARunawayPair(t *testing.T) {
	log := NewSendLog(filepath.Join(t.TempDir(), "sends.jsonl"))
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for i := 0; i < maxSendsPerMinute; i++ {
		if err := log.Check("a", "b", now); err != nil {
			t.Fatalf("send %d should be allowed: %v", i, err)
		}
		log.Record("a", "b", now)
	}
	if err := log.Check("a", "b", now.Add(10*time.Second)); err == nil {
		t.Fatal("the next send inside the minute must be refused")
	}
	if err := log.Check("b", "a", now); err != nil {
		t.Fatalf("the other direction has its own count: %v", err)
	}
	if err := log.Check("a", "b", now.Add(2*time.Minute)); err != nil {
		t.Fatalf("after the window sends are allowed again: %v", err)
	}
}
