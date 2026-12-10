# agent-bridge

One list of the LLM sessions open on this machine, across harnesses (Claude Code, Codex, Grok), so one session can find another and message it. This repo holds the registry tool. The sending side uses each tool's own route: Claude Code's inbox socket (newline-delimited JSON, `{"type":"user","message":{"role":"user","content":"..."}}`), `codex queue --thread UUID --message TEXT`, and for Grok an ACP client of the session's leader.

## Coding standards (Go)
- A failing test first, then the code. Table-driven tests where cases share a shape.
- `bin/check` is the one definition of "passes": `gofmt -l .` prints nothing, `go vet ./...`, `go test ./...` (`CHECK_RACE=1` adds `-race`). Run it before saying done.
- Standard library first. One third-party module: `gopkg.in/yaml.v3`. Ask before adding another.
- Small functions with one job. Return errors and wrap them with context (`fmt.Errorf("read registry: %w", err)`). No panics for expected failures.
- No global mutable state. `harnesses` is a read-only table; functions take what they need (`getenv`, `ppid`, readers), so tests need no real environment.
- Hooks must be fast and must never hang a session: no network, no prompts, a bounded lock.
- Secrets: the registry never stores a messaging token. It is not needed on Linux.
- Files hold mode 0600, directories 0700.

## Adding a harness
A harness is described, not coded. Add one `Harness` entry to `harnesses` in `harness.go`, then a row of facts you have **observed** (run a throwaway hook that dumps stdin, env and `$PPID`, as `agent-bridge` did for Claude and Codex), not read from docs:
- the stdin JSON field for the session name, if any;
- the env var holding the tool's pid, if any, else the executable name to find among ancestors;
- the env var holding an inbox socket path, if any.
`TestEveryHarnessIsComplete` and `TestHarnessNamesAreUnique` guard the table. Add a hook test with the real payload.

## Facts that cost an experiment (2026-12-10, grok 1.0.106)
- Grok runs `~/.claude/settings.json` hooks. A Grok hook has `GROK_HOOK_EVENT` and `GROK_SESSION_ID` (equal to stdin `session_id`); commands it runs have `GROK_SESSION_ID`. A Grok started from inside Claude also inherits `CLAUDE_*`.
- A window not in leader mode cannot be reached. In leader mode the hook's parent is the `grok agent leader` process, not the window, and the hook has `GROK_LEADER_SOCKET`.
- A second client (`grok agent --leader --leader-socket S stdio`: `initialize`, `session/load`, `session/prompt`) reaches the live window. The leader acknowledges with `_x.ai/queue/changed`; a busy session queues the prompt and the sender may disconnect. MCP servers and always-approve mode were unchanged by attaching.
- The leader outlives its windows. `~/.grok/active_sessions.json` lists the sessions windows have open; a send is refused for any other.
- Seen once, not explained: a window that switched to an existing session did not register it.

## Facts that cost an experiment (2026-12-04)
- In a Codex hook, `CODEX_SESSION_ID` and `CODEX_THREAD_ID` are the **parent** session's ids. The hook's own session is `session_id` on stdin. Identity comes from stdin only.
- In a Claude hook, `$PPID` can be a helper (`claude bg-spare`), so use `CLAUDE_PID`. Claude's socket is `/run/user/UID/cc-socks/<pid>.sock`, and `CLAUDE_CODE_MESSAGING_SOCKET` holds the path.
- `SessionEnd` does not run when a terminal is killed, so every entry carries `pid` and `pid_start`; a reused pid has a different start time and counts as dead.
- Codex's pid was `$PPID` under `codex exec`. Not yet checked in an interactive Codex session: `findAncestor` is the fallback.
- **Codex rewrites its own config.** After a hook is trusted (and on `codex mcp add` and similar) Codex re-serializes `config.toml`. On 2026-12-04 a comment above an inline `hooks = {...}` came back as `[# ... ` / `hooks ]` and Codex could not start. The installer therefore writes the table form Codex itself writes (`[hooks]` with `SessionStart`/`SessionEnd` lines), no comments, and recognizes its entries by the command text. `[hooks.state]` tables are Codex's trust records: leave them alone. A static "valid TOML right after my write" check is not enough; run the real tool over the result (`CODEX_HOME=DIR codex mcp add x -- true` on a temp copy).
- **Codex sessions live in an app-server daemon.** A Codex hook's `$PPID` is the long-running `codex app-server` daemon, not the TUI, so a Codex entry's pid is shared and stays "alive" after the Codex session is killed. `SessionEnd` is what removes it. Codex fires `SessionStart` on the first prompt, not on open. Sessions started before the hooks existed are not registered.
- `codex queue` delivered into a live Codex session without `--resume`. A Claude message is one JSON line on the inbox socket; write it with `conn.Write` directly (a `bufio.Writer` that is never flushed sent nothing, and the socket test caught it).
- **Codex runs commands in a sandbox with its own PID namespace.** From there every host pid looks gone, so a pid check made `list` empty and Codex reported "no open sessions" (2026-12-04, reproduced with `codex sandbox -- agent-bridge list`). Entries record `pid_ns`; an entry from another namespace is `unverified`, never `dead`, and `prune` keeps it. Run `codex sandbox -- COMMAND` to test as the sandbox does.
- **The default Codex sandbox cannot send:** the unix-socket connect fails with `operation not permitted` (also with `sandbox_workspace_write.network_access=true`; the right setting, if any, is not found) and the registry directory is read-only. Sending from Codex needs the command run outside the sandbox. A delivered send that cannot write `sends.jsonl` still exits 0 with a warning.

## Where each tool keeps a session's name (observed 2026-12-10 after a rename in each)
- Claude Code: `~/.claude/sessions/<pid>.json`, `name` (and `nameSource`, `tmux`); changes on `/rename`.
- Codex: `~/.codex/session_index.jsonl`, `thread_name` by `id`; written on `/rename` before the first prompt.
- Grok: `~/.grok/sessions/<cwd>/<uuid>/summary.json`, `generated_title`; `title_is_manual` after `/rename`.
The bridge reads these when asked (`names.go`) and never writes them.

## What install teaches the tools
`skills/agent-bridge/SKILL.md` and `skills/notes.md` are embedded in the binary. A harness with its own global notes names them with `NotesFile` and `SkillsDir`. A change in behavior an agent should know about goes in the skill; keep the note to what a session must know before it reads the skill.
