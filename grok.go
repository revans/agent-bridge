package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// grokTimeout covers starting the client, loading the session and the leader
// taking the prompt. It does not wait for the turn to finish.
const grokTimeout = 30 * time.Second

// isLeader is true when pid is a shared leader process ("grok agent leader ...").
// Only a session run by a leader can be reached from another process.
func isLeader(pid int, leaderArgs []string) bool {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || len(leaderArgs) == 0 {
		return false
	}
	return strings.Contains("\x00"+string(raw), "\x00"+strings.Join(leaderArgs, "\x00")+"\x00")
}

// toolHome is the tool's own directory: its env override, else HomeDir under home.
func toolHome(h Harness, getenv func(string) string) string {
	if dir := getenv(h.HomeEnv); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, h.HomeDir)
}

// grokWindowOpen is true when a running grok window has the session open. A leader
// outlives its windows, and a prompt loaded into a session nobody is looking at
// would run unseen.
func grokWindowOpen(home, session string) bool {
	raw, err := os.ReadFile(filepath.Join(home, "active_sessions.json"))
	if err != nil {
		return false
	}
	var windows []struct {
		SessionID string `json:"session_id"`
		PID       int    `json:"pid"`
		PIDStart  uint64 `json:"pid_start"`
	}
	if json.Unmarshal(raw, &windows) != nil {
		return false
	}
	for _, w := range windows {
		if w.SessionID == session && processAlive(w.PID) && pidStart(w.PID) == w.PIDStart {
			return true
		}
	}
	return false
}

// acpMessage is the part of an Agent Client Protocol message the sender reads.
type acpMessage struct {
	ID     any    `json:"id"`
	Method string `json:"method"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	Params struct {
		SessionID   string `json:"sessionId"`
		RunningText string `json:"runningText"`
		Entries     []struct {
			Text string `json:"text"`
		} `json:"entries"`
		Update struct {
			SessionUpdate string          `json:"sessionUpdate"`
			Content       json.RawMessage `json:"content"`
		} `json:"update"`
	} `json:"params"`
}

// answers is true when m is the response to request id, not a request of its own.
func (m acpMessage) answers(id int) bool { return m.Method == "" && m.ID == float64(id) }

// took is true when m shows the leader holds the prompt: it is queued, running,
// echoed as the user's message, or already answered.
func (m acpMessage) took(session, text string) bool {
	if m.answers(3) {
		return true
	}
	if m.Params.SessionID != session {
		return false
	}
	switch m.Method {
	case "_x.ai/queue/changed":
		for _, e := range m.Params.Entries {
			if e.Text == text {
				return true
			}
		}
		return m.Params.RunningText == text
	case "session/update":
		var c struct {
			Text string `json:"text"`
		}
		return m.Params.Update.SessionUpdate == "user_message_chunk" && json.Unmarshal(m.Params.Update.Content, &c) == nil && c.Text == text
	}
	return false
}

// sendGrokLeader attaches to the session's leader as a second client, prompts the
// session and leaves once the leader has the prompt. A busy session queues it.
func sendGrokLeader(grokBin, grokHome string, timeout time.Duration, to Entry, text string) error {
	if to.Socket == "" {
		return fmt.Errorf("grok session %s is not in leader mode, so it cannot be reached: start grok with --leader, or set use_leader = true under [cli] in its config.toml", to.UUID)
	}
	if !grokWindowOpen(grokHome, to.UUID) {
		return fmt.Errorf("no grok window has session %s open", to.UUID)
	}
	// Without a leader listening, the client would start one of its own.
	probe, err := net.DialTimeout("unix", to.Socket, socketTimeout)
	if err != nil {
		return fmt.Errorf("connect to grok leader %s: %w", to.Socket, err)
	}
	probe.Close()

	cmd := exec.Command(grokBin, "agent", "--leader", "--leader-socket", to.Socket, "stdio")
	in, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open grok stdin: %w", err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("open grok stdout: %w", err)
	}
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start grok client: %w", err)
	}
	expired := time.AfterFunc(timeout, func() { cmd.Process.Kill(); out.Close() })
	defer func() {
		expired.Stop()
		cmd.Process.Kill()
		cmd.Wait()
	}()
	return promptOverACP(in, bufio.NewReader(out), to, text)
}

func promptOverACP(in io.Writer, out *bufio.Reader, to Entry, text string) error {
	steps := []struct {
		method string
		params map[string]any
	}{
		{"initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{}}},
		{"session/load", map[string]any{"sessionId": to.UUID, "cwd": to.CWD, "mcpServers": []any{}}},
		{"session/prompt", map[string]any{"sessionId": to.UUID, "prompt": []any{map[string]string{"type": "text", "text": text}}}},
	}
	for i, step := range steps {
		id := i + 1
		line, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": step.method, "params": step.params})
		if err != nil {
			return fmt.Errorf("encode %s: %w", step.method, err)
		}
		if _, err := in.Write(append(line, '\n')); err != nil {
			return fmt.Errorf("write %s to grok: %w", step.method, err)
		}
		isPrompt := step.method == "session/prompt"
		for {
			m, err := readACP(out)
			if err != nil {
				return fmt.Errorf("grok did not confirm %s: %w", step.method, err)
			}
			if m.answers(id) && m.Error != nil {
				return fmt.Errorf("grok refused %s: %s", step.method, m.Error.Message)
			}
			// Messages from before the prompt, such as replayed history, prove nothing.
			if isPrompt && m.took(to.UUID, text) || !isPrompt && m.answers(id) {
				break
			}
		}
	}
	return nil
}

// readACP reads the next JSON message, skipping lines that are not one.
func readACP(r *bufio.Reader) (acpMessage, error) {
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return acpMessage{}, errors.New("the client closed or timed out")
		}
		var m acpMessage
		if json.Unmarshal(line, &m) == nil {
			return m, nil
		}
	}
}
