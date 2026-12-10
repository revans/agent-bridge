package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f fixture) home(parts ...string) string {
	return filepath.Join(append([]string{f.dir, "home"}, parts...)...)
}

const myNotes = "# My rules\n\n- Be brief.\n"

func TestInstallTeachesEveryToolAboutTheBridge(t *testing.T) {
	f := newFixture(t)
	must(t, os.MkdirAll(f.home(".claude"), 0o755))
	must(t, os.WriteFile(f.home(".claude", "CLAUDE.md"), []byte(myNotes), 0o644))
	must(t, Install(f.opts(true), &bytes.Buffer{}))
	cases := []struct{ tool, notes, skill string }{
		{"claude and grok", f.home(".claude", "CLAUDE.md"), f.home(".claude", "skills", "agent-bridge", "SKILL.md")},
		{"codex", f.home(".codex", "AGENTS.md"), f.home(".agents", "skills", "agent-bridge", "SKILL.md")},
	}
	for _, c := range cases {
		t.Run(c.tool, func(t *testing.T) {
			notes := read(t, c.notes)
			for _, want := range []string{notesStart, notesEnd, c.skill, "not from your user"} {
				if !strings.Contains(notes, want) {
					t.Fatalf("notes miss %q:\n%s", want, notes)
				}
			}
			skill := read(t, c.skill)
			if !strings.HasPrefix(skill, "---\nname: agent-bridge\ndescription: ") {
				t.Fatalf("skill needs frontmatter:\n%.200s", skill)
			}
		})
	}
	if !strings.HasPrefix(read(t, f.home(".claude", "CLAUDE.md")), myNotes) {
		t.Fatal("the user's own notes must be kept, with ours after them")
	}
}

func TestDryRunWritesNoNotesOrSkill(t *testing.T) {
	f := newFixture(t)
	var out bytes.Buffer
	must(t, Install(f.opts(false), &out))
	if _, err := os.Stat(f.home()); err == nil {
		t.Fatal("dry run wrote under home")
	}
	for _, want := range []string{"CLAUDE.md", "AGENTS.md", "SKILL.md"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("a dry run should list %s:\n%s", want, out.String())
		}
	}
}

func TestReinstallRefreshesOnlyOurBlock(t *testing.T) {
	f := newFixture(t)
	notes := f.home(".claude", "CLAUDE.md")
	must(t, os.MkdirAll(f.home(".claude"), 0o755))
	must(t, os.WriteFile(notes, []byte("above\n\n"+notesStart+"\nold text\n"+notesEnd+"\n\nbelow\n"), 0o644))
	must(t, Install(f.opts(true), &bytes.Buffer{}))
	got := read(t, notes)
	if strings.Contains(got, "old text") || strings.Count(got, notesStart) != 1 || !strings.HasPrefix(got, "above\n") || !strings.HasSuffix(got, "\nbelow\n") {
		t.Fatalf("block not replaced in place:\n%s", got)
	}
}

func TestUninstallRemovesNotesAndSkill(t *testing.T) {
	f := newFixture(t)
	notes := f.home(".claude", "CLAUDE.md")
	must(t, os.MkdirAll(f.home(".claude"), 0o755))
	must(t, os.WriteFile(notes, []byte(myNotes), 0o644))
	must(t, Install(f.opts(true), &bytes.Buffer{}))
	must(t, Uninstall(f.opts(true), &bytes.Buffer{}))
	if got := read(t, notes); got != myNotes {
		t.Fatalf("notes not restored: %q", got)
	}
	// A file that held only our block goes away, and so does the skill.
	for _, gone := range []string{f.home(".codex", "AGENTS.md"), f.home(".claude", "skills", "agent-bridge"), f.home(".agents", "skills", "agent-bridge", "SKILL.md")} {
		if _, err := os.Stat(gone); err == nil {
			t.Fatalf("%s is still there", gone)
		}
	}
}

func TestAHalfDeletedBlockStopsTheInstall(t *testing.T) {
	f := newFixture(t)
	must(t, os.MkdirAll(f.home(".claude"), 0o755))
	must(t, os.WriteFile(f.home(".claude", "CLAUDE.md"), []byte(notesStart+"\nno end marker\n"), 0o644))
	if err := Install(f.opts(true), &bytes.Buffer{}); err == nil {
		t.Fatal("want an error rather than a guess about where our block ends")
	}
	if read(t, f.claude) != sampleSettings {
		t.Fatal("nothing may be written when any file fails")
	}
}
