package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

const claudeTimeoutSeconds = 5

// sessionHooks are the two Claude Code events the bridge listens to.
var sessionHooks = []struct{ event, verb string }{
	{"SessionStart", "register"},
	{"SessionEnd", "unregister"},
}

// hookCommand is the command line a hook runs. No quoting: the installer refuses a
// bin directory that would need it.
func hookCommand(bin, verb, harness string) string {
	return fmt.Sprintf("%s %s --harness %s", bin, verb, harness)
}

// isOurs reports whether a hook command is one this tool wrote, wherever the binary lives.
func isOurs(command, verb, harness string) bool {
	c := strings.TrimSpace(command)
	return strings.Contains(c, "agent-bridge") && strings.Contains(c, " "+verb+" ") && strings.HasSuffix(c, "--harness "+harness)
}

// claudeInstall adds the SessionStart and SessionEnd hooks to a settings.json,
// after the hooks already there. It returns the input untouched when both exist.
func claudeInstall(raw []byte, bin string) ([]byte, bool, error) {
	top, hooks, err := openClaudeSettings(raw)
	if err != nil {
		return nil, false, err
	}
	changed := false
	for _, h := range sessionHooks {
		groups, err := parseArray(hooks.vals[h.event])
		if err != nil {
			return nil, false, fmt.Errorf("hooks.%s: %w", h.event, err)
		}
		if groupsHaveOurs(groups, h.verb) {
			continue
		}
		hooks.set(h.event, joinArray(append(groups, newHookGroup(hookCommand(bin, h.verb, "claude")))))
		changed = true
	}
	if !changed {
		return raw, false, nil
	}
	top.set("hooks", hooks.compact())
	return top.pretty(), true, nil
}

// claudeUninstall removes only the hooks this tool wrote.
func claudeUninstall(raw []byte) ([]byte, bool, error) {
	top, hooks, err := openClaudeSettings(raw)
	if err != nil {
		return nil, false, err
	}
	changed := false
	for _, h := range sessionHooks {
		groups, err := parseArray(hooks.vals[h.event])
		if err != nil {
			return nil, false, fmt.Errorf("hooks.%s: %w", h.event, err)
		}
		kept, removed, err := dropOurs(groups, h.verb)
		if err != nil {
			return nil, false, fmt.Errorf("hooks.%s: %w", h.event, err)
		}
		if !removed {
			continue
		}
		changed = true
		if len(kept) == 0 {
			hooks.delete(h.event)
		} else {
			hooks.set(h.event, joinArray(kept))
		}
	}
	if !changed {
		return raw, false, nil
	}
	if hooks.empty() {
		top.delete("hooks")
	} else {
		top.set("hooks", hooks.compact())
	}
	return top.pretty(), true, nil
}

func openClaudeSettings(raw []byte) (top, hooks *object, err error) {
	if strings.TrimSpace(string(raw)) == "" {
		raw = []byte("{}")
	}
	if top, err = parseObject(raw); err != nil {
		return nil, nil, fmt.Errorf("settings.json: %w", err)
	}
	hooks = newObject()
	if existing, ok := top.get("hooks"); ok {
		if hooks, err = parseObject(existing); err != nil {
			return nil, nil, fmt.Errorf("settings.json hooks: %w", err)
		}
	}
	return top, hooks, nil
}

type hookGroup struct {
	Hooks []struct {
		Command string `json:"command"`
	} `json:"hooks"`
}

func groupsHaveOurs(groups []json.RawMessage, verb string) bool {
	for _, g := range groups {
		var parsed hookGroup
		if json.Unmarshal(g, &parsed) != nil {
			continue
		}
		for _, h := range parsed.Hooks {
			if isOurs(h.Command, verb, "claude") {
				return true
			}
		}
	}
	return false
}

func newHookGroup(command string) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"hooks": []any{
		map[string]any{"type": "command", "command": command, "timeout": claudeTimeoutSeconds},
	}})
	return orderGroup(b)
}

// orderGroup rewrites a group so "type" comes before "command" before "timeout".
func orderGroup(raw []byte) json.RawMessage {
	var g struct {
		Hooks []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
			Timeout int    `json:"timeout"`
		} `json:"hooks"`
	}
	json.Unmarshal(raw, &g)
	b, _ := json.Marshal(g)
	return b
}

// dropOurs removes this tool's hook commands from each group and drops groups left empty.
func dropOurs(groups []json.RawMessage, verb string) (kept []json.RawMessage, removed bool, err error) {
	for _, g := range groups {
		obj, perr := parseObject(g)
		if perr != nil {
			kept = append(kept, g)
			continue
		}
		entries, perr := parseArray(obj.vals["hooks"])
		if perr != nil {
			kept = append(kept, g)
			continue
		}
		left := entries[:0:0]
		for _, e := range entries {
			var c struct{ Command string }
			json.Unmarshal(e, &c)
			if isOurs(c.Command, verb, "claude") {
				removed = true
				continue
			}
			left = append(left, e)
		}
		switch {
		case len(left) == len(entries):
			kept = append(kept, g)
		case len(left) > 0:
			obj.set("hooks", joinArray(left))
			kept = append(kept, obj.compact())
		}
	}
	return kept, removed, nil
}
