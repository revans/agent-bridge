package main

import (
	"bytes"
	_ "embed"
	"errors"
	"path/filepath"
	"strings"
)

// The notes tell a tool the bridge exists; the skill tells it how to use it.
// Install writes both, so a session learns them without the user pasting anything.

//go:embed skills/agent-bridge/SKILL.md
var skillText []byte

//go:embed skills/notes.md
var notesText string

const (
	notesStart = "<!-- agent-bridge:start (managed by `agent-bridge install`) -->"
	notesEnd   = "<!-- agent-bridge:end -->"
)

// notesBlock is the marked text for one tool's global notes file.
func notesBlock(skillPath string) string {
	return notesStart + "\n" + strings.ReplaceAll(notesText, "{{SKILL}}", "`"+skillPath+"`") + notesEnd + "\n"
}

// findBlock returns where our marked block sits in s, or found=false. A start
// marker without an end is an error: guessing the end could delete the user's text.
func findBlock(s string) (start, end int, found bool, err error) {
	start = strings.Index(s, notesStart)
	if start < 0 {
		return 0, 0, false, nil
	}
	n := strings.Index(s[start:], notesEnd)
	if n < 0 {
		return 0, 0, false, errors.New("has the agent-bridge start marker but no end marker; fix or remove it by hand")
	}
	end = start + n + len(notesEnd)
	if end < len(s) && s[end] == '\n' {
		end++
	}
	return start, end, true, nil
}

func addNotes(raw []byte, block string) ([]byte, bool, error) {
	s := string(raw)
	start, end, found, err := findBlock(s)
	if err != nil {
		return nil, false, err
	}
	var out string
	switch {
	case found:
		out = s[:start] + block + s[end:]
	case s == "":
		out = block
	default:
		out = strings.TrimRight(s, "\n") + "\n\n" + block
	}
	return []byte(out), out != s, nil
}

func removeNotes(raw []byte) ([]byte, bool, error) {
	s := string(raw)
	start, end, found, err := findBlock(s)
	if err != nil || !found {
		return raw, false, err
	}
	before, after := s[:start], s[end:]
	if after == "" && before != "" {
		before = strings.TrimRight(before, "\n") + "\n"
	}
	return []byte(before + after), true, nil
}

// planDocs plans the notes and skill files of every harness that has its own.
// With remove set it plans taking them out again.
func planDocs(o InstallOptions, remove bool) ([]configChange, error) {
	var out []configChange
	for _, h := range harnesses {
		if h.NotesFile == "" {
			continue
		}
		skillPath := filepath.Join(o.Home, h.SkillsDir, binaryName, "SKILL.md")
		skill, err := readConfig(h.Name, skillPath)
		if err != nil {
			return nil, err
		}
		notes, err := readConfig(h.Name, filepath.Join(o.Home, h.NotesFile))
		if err != nil {
			return nil, err
		}
		if remove {
			skill.changed, skill.delete = skill.existed, true
			notes.after, notes.changed, err = removeNotes(notes.before)
			notes.delete = len(notes.after) == 0
		} else {
			skill.after, skill.changed = skillText, !bytes.Equal(skill.before, skillText)
			notes.after, notes.changed, err = addNotes(notes.before, notesBlock(skillPath))
		}
		if err != nil {
			return nil, errors.New(notes.path + " " + err.Error())
		}
		out = append(out, skill, notes)
	}
	return out, nil
}
