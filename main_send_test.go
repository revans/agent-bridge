package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type sendFixture struct {
	reg   *Registry
	log   *SendLog
	calls []string
	tr    Transports
}

func newSendFixture(t *testing.T) *sendFixture {
	t.Helper()
	dir := t.TempDir()
	f := &sendFixture{reg: NewRegistry(filepath.Join(dir, "sessions.yaml")), log: NewSendLog(filepath.Join(dir, "sends.jsonl"))}
	f.tr = Transports{
		"unix-socket": func(to Entry, text string) error { f.calls = append(f.calls, "socket:"+to.UUID+":"+text); return nil },
		"codex-queue": func(to Entry, text string) error { f.calls = append(f.calls, "queue:"+to.UUID+":"+text); return nil },
	}
	must(t, f.reg.Register(liveEntry("claude", "claude-uuid-1", "peer")))
	must(t, f.reg.Register(liveEntry("codex", "codex-uuid-22", "")))
	return f
}

func (f *sendFixture) send(t *testing.T, stdin string, env map[string]string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runSend(args, strings.NewReader(stdin), &out, func(k string) string { return env[k] }, f.reg, f.log, f.tr, "",
		func() time.Time { return time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC) })
	return out.String(), err
}

func TestSendRoutesByTargetHarness(t *testing.T) {
	f := newSendFixture(t)
	if _, err := f.send(t, "", nil, "--to", "peer", "hello", "world"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.send(t, "", nil, "--to", "codex-uuid-22", "to codex"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 || !strings.HasPrefix(f.calls[0], "socket:claude-uuid-1:") || !strings.HasPrefix(f.calls[1], "queue:codex-uuid-22:") {
		t.Fatalf("wrong routing: %v", f.calls)
	}
	if !strings.HasSuffix(f.calls[0], "hello world") {
		t.Fatalf("args should join with a space: %q", f.calls[0])
	}
}

func TestSendReadsTheBodyFromStdinAndFile(t *testing.T) {
	f := newSendFixture(t)
	if _, err := f.send(t, "from stdin\nline 2", nil, "--to", "peer"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "m.txt")
	os.WriteFile(p, []byte("from file"), 0o600)
	if _, err := f.send(t, "", nil, "--to", "peer", "--file", p); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(f.calls[0], "from stdin\nline 2") || !strings.HasSuffix(f.calls[1], "from file") {
		t.Fatalf("calls: %v", f.calls)
	}
}

func TestSendNamesTheSenderFromItsOwnSessionEnv(t *testing.T) {
	f := newSendFixture(t)
	env := map[string]string{"CODEX_THREAD_ID": "codex-uuid-22"}
	if _, err := f.send(t, "", env, "--to", "peer", "hi"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.calls[0], "Message from codex session") || !strings.Contains(f.calls[0], "agent-bridge send --to codex-uuid-22") {
		t.Fatalf("envelope should name the sender:\n%s", f.calls[0])
	}
}

func TestSendRefusesBadInput(t *testing.T) {
	f := newSendFixture(t)
	env := map[string]string{"CODEX_THREAD_ID": "codex-uuid-22"}
	cases := []struct {
		name string
		env  map[string]string
		args []string
	}{
		{"no target", nil, []string{"hi"}},
		{"unknown target", nil, []string{"--to", "nobody", "hi"}},
		{"empty message", nil, []string{"--to", "peer"}},
		{"to itself", env, []string{"--to", "codex-uuid-22", "hi"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := f.send(t, "", c.env, c.args...); err == nil {
				t.Fatal("want an error")
			}
		})
	}
	if len(f.calls) != 0 {
		t.Fatalf("nothing may be sent on bad input: %v", f.calls)
	}
}

func TestSendStopsARunawayExchange(t *testing.T) {
	f := newSendFixture(t)
	env := map[string]string{"CODEX_THREAD_ID": "codex-uuid-22"}
	for i := 0; i < maxSendsPerMinute; i++ {
		if _, err := f.send(t, "", env, "--to", "peer", "ping"); err != nil {
			t.Fatalf("send %d: %v", i, err)
		}
	}
	if _, err := f.send(t, "", env, "--to", "peer", "ping"); err == nil {
		t.Fatal("the sixth send in a minute must be refused")
	}
	if len(f.calls) != maxSendsPerMinute {
		t.Fatalf("want %d delivered, got %d", maxSendsPerMinute, len(f.calls))
	}
}

// A send that was delivered must not report failure because the log could not be
// written (a sandbox mounts the registry directory read-only).
func TestDeliveredMessageStaysSuccessfulWhenTheLogCannotBeWritten(t *testing.T) {
	f := newSendFixture(t)
	f.log = NewSendLog(filepath.Join(t.TempDir(), "no-such-dir", "sends.jsonl"))
	out, err := f.send(t, "", nil, "--to", "peer", "hello")
	if err != nil {
		t.Fatalf("a delivered message must exit 0, got %v", err)
	}
	if len(f.calls) != 1 || !strings.Contains(out, "sent to claude") || !strings.Contains(out, "warning") {
		t.Fatalf("want one delivery and a warning in the output: calls=%v out=%q", f.calls, out)
	}
}
