# agent-bridge

A registry of open LLM sessions on this machine. Hooks register a session when it starts and remove it when it ends.

    agent-bridge register   --harness claude|codex   # SessionStart hook, JSON on stdin
    agent-bridge unregister --harness claude|codex   # SessionEnd hook, JSON on stdin
    agent-bridge list [--all] [--json]
    agent-bridge prune
    agent-bridge harnesses

Registry: `$AGENT_BRIDGE_HOME/sessions.yaml` (default `~/.local/share/agent-bridge/`), mode 0600, one file, written under `flock` with an atomic rename.

Build: `go build -o agent-bridge .`  Check: `bin/check`. Standards and how to add a harness: `CLAUDE.md`.
## Installing (drafts, not applied)
1. `go build -o ~/.local/bin/agent-bridge .`
2. Claude: append the two objects in `examples/claude-hooks.json` to the existing `hooks.SessionStart` and `hooks.SessionEnd` arrays in `~/.claude/settings.json`.
3. Codex: add the `hooks = ...` line in `examples/codex-config.toml` above the first table in `~/.codex/config.toml`.

## Installer
`agent-bridge install` is a dry run: it prints what it would change in each tool's config and where the binary goes. `--apply` makes a timestamped backup of each changed file (`FILE.agent-bridge-bak-YYYYMMDD-HHMMSS`), writes the hooks and copies the binary to `~/.local/bin`. It adds to the existing Claude hooks and never replaces them, is idempotent, and stops before writing anything if one file cannot be edited (for example a Codex config that already sets `hooks`). `agent-bridge uninstall --apply` removes only what install added; after install and uninstall a copy of the real `settings.json` and `config.toml` came back byte-identical. Use `--config claude=PATH --config codex=PATH` to try it on copies. Codex rewrites its own `config.toml`, so the Codex hooks are written in the table form Codex itself writes (see `CLAUDE.md`). The files in `examples/` are reference only.

## Grok
Grok runs the hooks in `~/.claude/settings.json`, so it needs no install step: the claude hook command files a Grok session as `grok`. Grok can send like any other session. To **receive**, it must run in leader mode (`grok --leader`, or `use_leader = true` under `[cli]` in `~/.grok/config.toml`); a window started before that setting is listed but cannot be reached. A send attaches to the leader as a second client (`grok agent --leader stdio`), prompts the session and leaves; a busy session queues it. It refuses when no Grok window has the session open. `AGENT_BRIDGE_GROK` names another grok binary.

A Grok session in always-approve mode acts on a received message with nobody asked.

## Sending
`agent-bridge send --to TARGET MESSAGE...` (or `--file F`, or stdin) delivers a message to one open session: Claude Code sessions through their inbox socket, Codex sessions with `codex queue --thread UUID --message TEXT`, Grok sessions through their leader (above). TARGET is a uuid, a uuid prefix of 6 or more characters, or a name; an ambiguous target is refused with the candidates listed. Every message is wrapped with the sender, a reply command and a note that it is not from the user. More than 5 sends a minute from one session to another are refused (`sends.jsonl` next to the registry). Global notes for the tools live in `~/.claude/CLAUDE.md` (Grok reads it too) and `~/.codex/AGENTS.md`.
