# agent-bridge

**Let Claude Code, Codex and Grok talk to each other.**

One writes the plan, one reviews it, one runs the tests. Today the thing connecting them is you.

> **Status: proof of concept.** It shows that these harnesses can talk to each other. It has not yet been shown to be a stable way for them to do it.

## The problem

Frontier models are good at different things, so many of us keep more than one open. Each runs in its own harness, and none of them knows the others exist. So you do the carrying:

- Copy a finding out of one terminal and paste it into another, minus the context that made it useful.
- Tell a second agent what the first already worked out, or watch it work it out again.
- Find out two agents were editing the same files after they did.
- Ask "can you get a second opinion on this?" and then go and fetch it yourself.

You picked these tools to move faster, and you ended up as the message bus.

## Why not build my own harness?

A custom harness is the other way to get several models working together. I did not want to take it. The frontier labs keep adding features to their harnesses, and building my own would mean playing catch-up, feature by feature, for as long as I used it.

I would rather get the benefit of their harnesses as they are, and make them work together. agent-bridge is a proof of concept in that direction: a thin layer between tools you already use, not a replacement for any of them.

## What agent-bridge does

It keeps one list of the agent sessions open on your machine and delivers messages between them, using each harness's own way in.

```
$ agent-bridge list
HARNESS  NAME      UUID                                  PID     STATE  CWD
claude   reviewer  d20bdabd-9b42-4e34-b1a6-5b24ed0a962b  315481  open   /home/you/Work/app
codex    builder   019a1c7e-4b2d-7c90-a1f3-0d9e5b6c8a21  322910  open   /home/you/Work/app
grok     tester    01a26098-1bb0-7400-b5cc-82967f66c464  340362  open   /home/you/Work/app
```

Then you say it in plain words, to whichever agent you are already talking to:

> Ask Codex to review the migration I just wrote.

> Tell the Grok session I am working in `billing/`, so it stays out.

The agent finds the other session and sends. The message arrives in the other window as a new prompt, with who sent it and how to reply. If that agent is busy, it waits its turn.

- **Your windows, your sessions.** Nothing is wrapped or proxied. You keep using each tool as you do now, with its context intact.
- **Local only.** One small binary and one YAML file. No server, no account, no API key of its own, and the bridge makes no network connections.
- **The agents know how to use it.** Install adds a skill and a short note to each tool, so there is nothing to explain at the start of a session.
- **Built-in brakes.** Every message says it is from another agent and not from you, and more than five a minute between the same two sessions is refused, so two agents cannot chat forever on your bill.

## What to know first

- **Linux only.** It reads `/proc` to tell which sessions are alive.
- **It leans on each harness's internals**, some of them undocumented, so an update to one of them can break delivery. Tested with Claude Code 2.1.340, codex-cli 0.175.0 and Grok 1.0.106.
- **Tested live:** Claude Code with Codex, and Claude Code with Grok. Codex with Grok uses the same two routes but has not been run end to end.
- **A message is a prompt.** An agent set to approve everything automatically will act on what it receives without asking you. The "this is not your user" line is an instruction to the model, not a lock. Keep approvals on for anything you would not hand to a stranger's script.

---

# Install and use

## 1. Install

You need Go 1.27 or newer, and at least one of Claude Code, Codex or Grok.

```sh
GOBIN="$HOME/.local/bin" go install github.com/revans/agent-bridge@latest
~/.local/bin/agent-bridge install          # dry run: shows every file it would change
~/.local/bin/agent-bridge install --apply
```

Make sure `~/.local/bin` is on your `PATH`.

Or hand it to one of your agents:

> Install agent-bridge from github.com/revans/agent-bridge. Follow the Install section of its README. Show me the dry run before you apply it.

`install --apply` does this, and backs up every existing file it edits:

| What | Where |
|---|---|
| The binary | `~/.local/bin/agent-bridge` |
| Hooks that register and remove sessions | `~/.claude/settings.json`, `~/.codex/config.toml` |
| The skill: how to send, when to, how to treat what arrives | `~/.claude/skills/agent-bridge/`, `~/.agents/skills/agent-bridge/` |
| A short marked note pointing to the skill | `~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md` |

Grok reads Claude's hooks, skill and note, so it needs no files of its own. Your own text in those files is left alone; only the block between the `agent-bridge` markers is managed.

## 2. Per-tool steps

**Codex** asks you to trust a new hook. Accept it. To send from inside Codex's sandbox, the agent has to ask for permission to run the command outside it; the skill tells it to.

**Grok** can only receive in leader mode. Start it with `grok --leader`, or add this to `~/.grok/config.toml`:

```toml
[cli]
use_leader = true
```

## 3. Use it

Restart your open sessions. A session joins the list when it starts (Codex: on its first prompt). Then:

```sh
agent-bridge list
```

Ask any agent to message another, or do it yourself:

```sh
agent-bridge send --to 01a26098 "The API contract changed, see docs/api.md."
agent-bridge send --to 01a26098 --file notes.md
```

`--to` takes a uuid, the first six or more characters of one, or a session name.

### Naming sessions

agent-bridge does not name sessions; it shows the name each harness already holds, so use `/rename NAME` in Claude Code, Codex or Grok (Claude Code also takes `claude -n NAME` at start). A rename shows up the next time you run `list`. Unnamed sessions get whatever title the harness generates. The names are read from files the harnesses do not document, so an update could blank them; the uuid keeps working.

## Update

```sh
agent-bridge update
```

It downloads the latest release with Go and has the new build install itself, so the program, the skill and the notes stay matched. It runs only when you type it. A new release can take a few minutes to be visible to Go.

## Commands

| Command | Does |
|---|---|
| `list [--all] [--json]` | open sessions (`--all` adds dead ones) |
| `send --to TARGET [--file F \| MESSAGE]` | deliver a message |
| `prune` | drop dead sessions from the list |
| `version` | which build you have |
| `update` | download the latest release and install it |
| `install [--apply]` / `uninstall [--apply]` | add or remove everything above; dry run without `--apply` |

`uninstall` removes the hooks, skill and notes. It leaves the binary and the backups.

## How it works

Hooks add each session to `~/.local/share/agent-bridge/sessions.yaml` (mode 0600). `send` picks the route for the target's harness: Claude Code's inbox socket, `codex queue`, or, for Grok, a second client attached to the session's leader. `AGENT_BRIDGE_HOME` moves the registry; `AGENT_BRIDGE_CODEX` and `AGENT_BRIDGE_GROK` name other binaries.

## Troubleshooting

- **A session is missing:** it started before the hooks were installed. Restart it. A Grok window that switches to an older session may not register it; start a new one.
- **"not in leader mode":** see the Grok step above, then restart Grok.
- **No reply:** a send means delivered or queued, not read. The session may be gone; check `list`.

## Contributing

`bin/check` is the definition of passing. `CLAUDE.md` has the coding standards and the facts about each harness that took an experiment to learn.

MIT license.
