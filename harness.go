package main

import "fmt"

// Harness describes one LLM tool whose sessions the bridge tracks. It is data
// only: adding a tool (grok, next) is one entry in harnesses plus a test, with no
// new branches in the code that reads hook input.
type Harness struct {
	Name         string // the --harness value and the registry key, e.g. "claude"
	NameField    string // stdin JSON field holding the session's name; "" when the tool has none
	PIDEnv       string // env var the hook sees holding the tool's process id; "" when none
	ProcessName  string // executable name to look for among the hook's ancestors
	SocketEnv    string // env var holding the session's inbox socket path; "" when none
	ConfigFile   string // the tool's hook config file, "~" for home; "" when the installer does not manage it
	ConfigFormat string // how to edit ConfigFile: "claude-json" or "codex-toml"
	SessionEnv   string // env var a command run BY the session sees holding its own uuid; "" when none
	Transport    string // how to deliver a message to a session: "unix-socket" or "codex-queue"
}

// harnesses is the one list of supported tools. It is read-only after start.
var harnesses = []Harness{
	{Name: "claude", NameField: "session_title", PIDEnv: "CLAUDE_PID", ProcessName: "claude", SocketEnv: "CLAUDE_CODE_MESSAGING_SOCKET", ConfigFile: "~/.claude/settings.json", ConfigFormat: "claude-json", SessionEnv: "CLAUDE_CODE_SESSION_ID", Transport: "unix-socket"},
	// Codex puts CODEX_SESSION_ID and CODEX_THREAD_ID in a hook's env, but they hold
	// the PARENT session's id (seen in a probe), so identity comes from stdin only.
	{Name: "codex", ProcessName: "codex", ConfigFile: "~/.codex/config.toml", ConfigFormat: "codex-toml", SessionEnv: "CODEX_THREAD_ID", Transport: "codex-queue"},
}

// LookupHarness returns the harness called name, or an error naming the known ones.
func LookupHarness(name string) (Harness, error) {
	for _, h := range harnesses {
		if h.Name == name {
			return h, nil
		}
	}
	return Harness{}, fmt.Errorf("unknown harness %q (known: %s)", name, harnessNames())
}

func harnessNames() string {
	names := ""
	for i, h := range harnesses {
		if i > 0 {
			names += ", "
		}
		names += h.Name
	}
	return names
}
