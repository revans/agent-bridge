package main

import "fmt"

// Harness describes one LLM tool whose sessions the bridge tracks. It is data
// only: adding a tool is one entry in harnesses plus a test, unless it needs a new
// Transport.
type Harness struct {
	Name         string // the --harness value and the registry key, e.g. "claude"
	NameField    string // stdin JSON field holding the session's name; "" when the tool has none
	PIDEnv       string // env var the hook sees holding the tool's process id; "" when none
	ProcessName  string // executable name to look for among the hook's ancestors
	SocketEnv    string // env var holding the session's inbox socket path; "" when none
	ConfigFile   string // the tool's hook config file, "~" for home; "" when the installer does not manage it
	ConfigFormat string // how to edit ConfigFile: "claude-json" or "codex-toml"
	SessionEnv   string // env var a command run BY the session sees holding its own uuid; "" when none
	Transport    string // how to deliver a message to a session: "unix-socket", "codex-queue" or "grok-leader"

	// Where the tool keeps a session's name: a key of nameStores.
	NameStore string

	// Where install teaches the tool about the bridge, relative to the user's home.
	// "" when it reads another tool's files, as Grok reads Claude's.
	NotesFile string // its global instructions file
	SkillsDir string // its user skills directory

	// For a tool that also runs other tools' hook commands.
	HookEnv string // env var set only for this tool's hooks; with SessionEnv it claims the session

	// For a tool whose sessions are reachable only through a shared leader process.
	LeaderArgs   []string // consecutive args that mark a process as the leader
	LeaderSocket string   // the leader's default socket file name, in the tool's home
	HomeEnv      string   // env var overriding the tool's home directory
	HomeDir      string   // the tool's home directory under the user's, when HomeEnv is unset
}

// harnesses is the one list of supported tools. It is read-only after start.
var harnesses = []Harness{
	{Name: "claude", NameField: "session_title", PIDEnv: "CLAUDE_PID", ProcessName: "claude", SocketEnv: "CLAUDE_CODE_MESSAGING_SOCKET", ConfigFile: "~/.claude/settings.json", ConfigFormat: "claude-json", SessionEnv: "CLAUDE_CODE_SESSION_ID", Transport: "unix-socket",
		NotesFile: ".claude/CLAUDE.md", SkillsDir: ".claude/skills",
		NameStore: "claude-sessions", HomeEnv: "CLAUDE_CONFIG_DIR", HomeDir: ".claude"},
	// Codex puts CODEX_SESSION_ID and CODEX_THREAD_ID in a hook's env, but they hold
	// the PARENT session's id (seen in a probe), so identity comes from stdin only.
	{Name: "codex", ProcessName: "codex", ConfigFile: "~/.codex/config.toml", ConfigFormat: "codex-toml", SessionEnv: "CODEX_THREAD_ID", Transport: "codex-queue",
		NotesFile: ".codex/AGENTS.md", SkillsDir: ".agents/skills",
		NameStore: "codex-index", HomeEnv: "CODEX_HOME", HomeDir: ".codex"},
	// Grok runs the hooks in ~/.claude/settings.json, so it needs none of its own.
	// SocketEnv is the leader's socket, and counts only under a leader process.
	{Name: "grok", ProcessName: "grok", SocketEnv: "GROK_LEADER_SOCKET", SessionEnv: "GROK_SESSION_ID", Transport: "grok-leader",
		HookEnv: "GROK_HOOK_EVENT", LeaderArgs: []string{"agent", "leader"}, LeaderSocket: "leader.sock", HomeEnv: "GROK_HOME", HomeDir: ".grok",
		NameStore: "grok-summary"},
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
