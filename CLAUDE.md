# agent-bridge

One list of the LLM sessions open on this machine, across harnesses (Claude Code, Codex, Grok next), so one session can find another and message it. This repo holds the registry tool. The sending side uses each tool's own route: Claude Code's inbox socket (newline-delimited JSON, `{"type":"user","message":{"role":"user","content":"..."}}`) and `codex queue --thread UUID --message TEXT`.

## Coding standards (Go)
- A failing test first, then the code. Table-driven tests where cases share a shape.
- `bin/check` is the one definition of "passes": `gofmt -l .` prints nothing, `go vet ./...`, `go test ./...` (`CHECK_RACE=1` adds `-race`). Run it before saying done.
- Standard library first. One third-party module: `gopkg.in/yaml.v3`. Ask before adding another.
- Small functions with one job. Return errors and wrap them with context (`fmt.Errorf("read registry: %w", err)`). No panics for expected failures.
- No global mutable state. `harnesses` is a read-only table; functions take what they need (`getenv`, `ppid`, readers), so tests need no real environment.
- Hooks must be fast and must never hang a session: no network, no prompts, a bounded lock.
- Secrets: the registry never stores a messaging token. It is not needed on Linux.
- Files hold mode 0600, directories 0700.

## Adding a harness (grok)
A harness is described, not coded. Add one `Harness` entry to `harnesses` in `harness.go`, then a row of facts you have **observed** (run a throwaway hook that dumps stdin, env and `$PPID`, as `agent-bridge` did for Claude and Codex), not read from docs:
- the stdin JSON field for the session name, if any;
- the env var holding the tool's pid, if any, else the executable name to find among ancestors;
- the env var holding an inbox socket path, if any.
`TestEveryHarnessIsComplete` and `TestHarnessNamesAreUnique` guard the table. Add a hook test with the real payload.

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
