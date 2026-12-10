package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// A session's name belongs to its tool, which can change it at any time, so the
// bridge reads it when asked instead of keeping its own. The files read here are
// the tools' own and undocumented: one that is missing or has another shape leaves
// the name from the hook, and the session is still reachable by uuid.
var nameStores = map[string]func(home string, e Entry) string{
	"claude-sessions": claudeSessionName,
	"codex-index":     codexThreadName,
	"grok-summary":    grokTitle,
}

// withCurrentNames returns entries with each name set to the one its tool holds now.
func withCurrentNames(entries []Entry, getenv func(string) string) []Entry {
	out := make([]Entry, len(entries))
	for i, e := range entries {
		out[i] = e
		h, err := LookupHarness(e.Harness)
		if err != nil {
			continue
		}
		if read, ok := nameStores[h.NameStore]; ok {
			if name := oneLine(read(toolHome(h, getenv), e)); name != "" {
				out[i].Name = name
			}
		}
	}
	return out
}

// oneLine keeps a name, which a user or a model chose, from breaking the table or
// the message header.
func oneLine(name string) string {
	return strings.Join(strings.FieldsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}

func claudeSessionName(home string, e Entry) string {
	var s struct {
		SessionID string `json:"sessionId"`
		Name      string `json:"name"`
	}
	if !readJSON(filepath.Join(home, "sessions", strconv.Itoa(e.PID)+".json"), &s) || s.SessionID != e.UUID {
		return ""
	}
	return s.Name
}

// codexThreadName takes the last line for the thread, in case a rename appends.
func codexThreadName(home string, e Entry) string {
	raw, err := os.ReadFile(filepath.Join(home, "session_index.jsonl"))
	if err != nil {
		return ""
	}
	name := ""
	for _, line := range strings.Split(string(raw), "\n") {
		var s struct {
			ID   string `json:"id"`
			Name string `json:"thread_name"`
		}
		if json.Unmarshal([]byte(line), &s) == nil && s.ID == e.UUID {
			name = s.Name
		}
	}
	return name
}

// grokTitle looks in every working-directory folder for the session's summary.
func grokTitle(home string, e Entry) string {
	dirs, err := os.ReadDir(filepath.Join(home, "sessions"))
	if err != nil || e.UUID != filepath.Base(e.UUID) {
		return ""
	}
	for _, d := range dirs {
		var s struct {
			Title string `json:"generated_title"`
		}
		if readJSON(filepath.Join(home, "sessions", d.Name(), e.UUID, "summary.json"), &s) {
			return s.Title
		}
	}
	return ""
}

func readJSON(path string, into any) bool {
	raw, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(raw, into) == nil
}
