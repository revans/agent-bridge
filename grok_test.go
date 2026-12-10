package main

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The payload grok 1.0.106 gave a SessionStart hook (observed 2026-12-10), trimmed.
const grokStart = `{"hookEventName":"session_start","sessionId":"grok-1","cwd":"/work","source":"new","hook_event_name":"SessionStart","session_id":"grok-1"}`

// fakeProcess starts a copy of bash called "grok" with args in its command line,
// so a test has a real ancestor to find.
func fakeProcess(t *testing.T, args ...string) int {
	t.Helper()
	bash, err := os.ReadFile("/usr/bin/bash")
	if err != nil {
		t.Skip("no /usr/bin/bash")
	}
	bin := filepath.Join(t.TempDir(), "grok")
	must(t, os.WriteFile(bin, bash, 0o700))
	cmd := exec.Command(bin, append([]string{"-c", "read x", "grok"}, args...)...)
	in, err := cmd.StdinPipe()
	must(t, err)
	must(t, cmd.Start())
	t.Cleanup(func() { in.Close(); cmd.Wait() })
	return cmd.Process.Pid
}

// Grok runs the hooks in ~/.claude/settings.json, so the claude command must file
// a grok session as grok. CLAUDE_* is inherited when grok is started from Claude.
func TestHooksRunByGrokAreFiledAsGrok(t *testing.T) {
	window := fakeProcess(t, "--trust")
	leader := fakeProcess(t, "agent", "leader", "--no-exit-on-disconnect")
	inherited := map[string]string{"CLAUDE_PID": "4242", "CLAUDE_CODE_MESSAGING_SOCKET": "/tmp/claude.sock"}
	cases := []struct {
		name    string
		ppid    int
		env     map[string]string
		harness string
		socket  string
		pid     int
	}{
		{"window", window, map[string]string{"GROK_HOOK_EVENT": "session_start", "GROK_SESSION_ID": "grok-1", "GROK_LEADER_SOCKET": "/tmp/inherited.sock"}, "grok", "", window},
		{"leader with its socket", leader, map[string]string{"GROK_HOOK_EVENT": "session_start", "GROK_SESSION_ID": "grok-1", "GROK_LEADER_SOCKET": "/tmp/l.sock"}, "grok", "/tmp/l.sock", leader},
		{"leader on the default socket", leader, map[string]string{"GROK_HOOK_EVENT": "session_start", "GROK_SESSION_ID": "grok-1", "GROK_HOME": "/g"}, "grok", "/g/leader.sock", leader},
		{"claude inside a grok shell", window, map[string]string{"GROK_SESSION_ID": "another", "CLAUDE_PID": "4242", "CLAUDE_CODE_MESSAGING_SOCKET": "/tmp/claude.sock"}, "claude", "/tmp/claude.sock", 4242},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := map[string]string{}
			for _, m := range []map[string]string{inherited, c.env} {
				for k, v := range m {
					env[k] = v
				}
			}
			e, err := EntryFromHook("claude", strings.NewReader(grokStart), func(k string) string { return env[k] }, c.ppid)
			must(t, err)
			if e.Harness != c.harness || e.Socket != c.socket || e.PID != c.pid {
				t.Fatalf("got harness=%q socket=%q pid=%d", e.Harness, e.Socket, e.PID)
			}
		})
	}
}

// grokRig is a fake grok CLI, a listening leader socket and a window list.
type grokRig struct {
	bin, home, log string
	to             Entry
}

func newGrokRig(t *testing.T, promptReply string) grokRig {
	t.Helper()
	dir := t.TempDir()
	r := grokRig{bin: filepath.Join(dir, "fake-grok"), home: dir, log: filepath.Join(dir, "calls.log")}
	sock := filepath.Join(dir, "l.sock")
	l, err := net.Listen("unix", sock)
	must(t, err)
	t.Cleanup(func() { l.Close() })
	reply := filepath.Join(dir, "reply")
	must(t, os.WriteFile(reply, []byte(promptReply), 0o600))
	script := `#!/bin/sh
echo "ARGS $*" >> ` + r.log + `
while read -r line; do
  echo "$line" >> ` + r.log + `
  case "$line" in
    *'"method":"initialize"'*) echo '{"jsonrpc":"2.0","id":1,"result":{}}' ;;
    *'"method":"session/load"'*) echo '{"jsonrpc":"2.0","method":"_x.ai/queue/changed","params":{"sessionId":"grok-1","entries":[{"text":"hello"}]}}'; echo '{"jsonrpc":"2.0","id":2,"result":{}}' ;;
    *'"method":"session/prompt"'*) cat ` + reply + ` ;;
  esac
done
`
	must(t, os.WriteFile(r.bin, []byte(script), 0o700))
	r.to = Entry{Harness: "grok", UUID: "grok-1", Socket: sock, CWD: "/work"}
	r.window(t, "grok-1", os.Getpid())
	return r
}

func (r grokRig) window(t *testing.T, session string, pid int) {
	t.Helper()
	raw, err := json.Marshal([]map[string]any{{"session_id": session, "pid": pid, "pid_start": pidStart(pid)}})
	must(t, err)
	must(t, os.WriteFile(filepath.Join(r.home, "active_sessions.json"), raw, 0o600))
}

func (r grokRig) send() error {
	return sendGrokLeader(r.bin, r.home, 2*time.Second, r.to, "hello")
}

func TestGrokSendWaitsForTheLeaderToTakeThePrompt(t *testing.T) {
	cases := map[string]string{
		"queued":   `{"method":"_x.ai/queue/changed","params":{"sessionId":"grok-1","entries":[{"text":"hello"}]}}` + "\n",
		"started":  `{"method":"_x.ai/queue/changed","params":{"sessionId":"grok-1","entries":[],"runningText":"hello"}}` + "\n",
		"echoed":   `{"method":"session/update","params":{"sessionId":"grok-1","update":{"sessionUpdate":"user_message_chunk","content":{"type":"text","text":"hello"}}}}` + "\n",
		"finished": `{"jsonrpc":"2.0","id":3,"result":{"stopReason":"end_turn"}}` + "\n",
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			r := newGrokRig(t, reply)
			must(t, r.send())
			raw, err := os.ReadFile(r.log)
			must(t, err)
			for _, want := range []string{"agent --leader --leader-socket " + r.to.Socket + " stdio", `"sessionId":"grok-1"`, `"cwd":"/work"`, `"text":"hello"`} {
				if !strings.Contains(string(raw), want) {
					t.Fatalf("grok was not given %q:\n%s", want, raw)
				}
			}
		})
	}
}

func TestGrokSendFails(t *testing.T) {
	ok := `{"id":3,"result":{}}` + "\n"
	cases := []struct {
		name, reply, want string
		break_            func(t *testing.T, r *grokRig)
	}{
		{"not in leader mode", ok, "leader mode", func(t *testing.T, r *grokRig) { r.to.Socket = "" }},
		{"leader gone", ok, "connect", func(t *testing.T, r *grokRig) { r.to.Socket += ".gone" }},
		{"no window has it", ok, "no grok window", func(t *testing.T, r *grokRig) { r.window(t, "other", os.Getpid()) }},
		{"window is dead", ok, "no grok window", func(t *testing.T, r *grokRig) { r.window(t, "grok-1", 1<<22+1) }},
		{"prompt refused", `{"id":3,"error":{"message":"busy elsewhere"}}` + "\n", "busy elsewhere", nil},
		{"no answer", "", "did not confirm", nil},
		{"another session's queue", `{"method":"_x.ai/queue/changed","params":{"sessionId":"x","entries":[{"text":"hello"}]}}` + "\n", "did not confirm", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newGrokRig(t, c.reply)
			if c.break_ != nil {
				c.break_(t, &r)
			}
			if err := r.send(); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want an error containing %q, got %v", c.want, err)
			}
		})
	}
}

// With two tools' session ids in the environment, the sender is the tool that
// is actually running the command: the nearest one.
func TestSenderIsTheNearestToolWhenEnvHasTwo(t *testing.T) {
	env := map[string]string{"CLAUDE_CODE_SESSION_ID": "outer-claude", "GROK_SESSION_ID": "inner-grok"}
	from := senderFromEnv(nil, func(k string) string { return env[k] }, "grok")
	if from == nil || from.Harness != "grok" || from.UUID != "inner-grok" {
		t.Fatalf("got %+v", from)
	}
	window := fakeProcess(t)
	if got := callerHarness(func(string) string { return "" }, window); got != "grok" {
		t.Fatalf("callerHarness = %q", got)
	}
}
