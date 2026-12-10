package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"time"
)

// EntryFromHook builds a registry entry from a hook's stdin, its environment and
// the hook's parent pid. The session id always comes from stdin.
func EntryFromHook(harness string, stdin io.Reader, getenv func(string) string, ppid int) (Entry, error) {
	h, err := LookupHarness(harness)
	if err != nil {
		return Entry{}, err
	}
	var in map[string]any
	if err := json.NewDecoder(stdin).Decode(&in); err != nil {
		return Entry{}, fmt.Errorf("read hook input: %w", err)
	}
	id := stringField(in, "session_id")
	if id == "" {
		return Entry{}, fmt.Errorf("hook input has no session_id")
	}
	h = runningHarness(h, id, getenv)
	pid := resolvePID(h, getenv, ppid)
	e := Entry{
		Harness:  h.Name,
		UUID:     id,
		CWD:      stringField(in, "cwd"),
		PID:      pid,
		PIDStart: pidStart(pid),
		PIDNS:    nsOf(pid),
		Started:  time.Now().UTC().Format(time.RFC3339),
	}
	if h.NameField != "" {
		e.Name = stringField(in, h.NameField)
	}
	e.Socket = inboxSocket(h, pid, getenv)
	return e, nil
}

// runningHarness is the tool actually running the hook. It differs from the one
// the command names when a tool runs another's hook config.
func runningHarness(named Harness, session string, getenv func(string) string) Harness {
	for _, h := range harnesses {
		if h.HookEnv != "" && getenv(h.HookEnv) != "" && getenv(h.SessionEnv) == session {
			return h
		}
	}
	return named
}

// inboxSocket is where a message to the session goes, or "" when it has no inbox.
func inboxSocket(h Harness, pid int, getenv func(string) string) string {
	socket := ""
	if h.SocketEnv != "" {
		socket = getenv(h.SocketEnv)
	}
	if len(h.LeaderArgs) == 0 {
		return socket
	}
	if !isLeader(pid, h.LeaderArgs) {
		return ""
	}
	if socket == "" {
		socket = filepath.Join(toolHome(h, getenv), h.LeaderSocket)
	}
	return socket
}

// resolvePID picks the tool's process id: the env var the tool exports, else the
// nearest ancestor with the tool's executable name, else the hook's parent.
func resolvePID(h Harness, getenv func(string) string, ppid int) int {
	if h.PIDEnv != "" {
		if n, err := strconv.Atoi(getenv(h.PIDEnv)); err == nil && n > 0 {
			return n
		}
	}
	if h.ProcessName != "" {
		if n := findAncestor(ppid, h.ProcessName); n > 0 {
			return n
		}
	}
	return ppid
}

func stringField(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}
