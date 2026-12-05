package main

import (
	"bytes"
	"strings"
	"testing"
)

const bin = "/home/u/.local/bin/agent-bridge"

const sampleSettings = `{
  "model": "x",
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "echo start && echo <ok>"
          }
        ]
      }
    ],
    "Stop": []
  },
  "theme": "dark"
}
`

func TestClaudeInstallAppendsAndKeepsOtherHooks(t *testing.T) {
	out, changed, err := claudeInstall([]byte(sampleSettings), bin)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	s := string(out)
	for _, want := range []string{"echo start && echo <ok>", bin + " register --harness claude", bin + " unregister --harness claude", `"theme": "dark"`, `"Stop": []`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Index(s, `"model"`) > strings.Index(s, `"hooks"`) || strings.Index(s, `"hooks"`) > strings.Index(s, `"theme"`) {
		t.Errorf("top-level key order changed:\n%s", s)
	}
}

func TestClaudeInstallIsIdempotent(t *testing.T) {
	once, _, _ := claudeInstall([]byte(sampleSettings), bin)
	twice, changed, err := claudeInstall(once, bin)
	if err != nil || changed || !bytes.Equal(once, twice) {
		t.Fatalf("second install must change nothing: changed=%v err=%v", changed, err)
	}
}

func TestClaudeUninstallRestoresTheOriginalBytes(t *testing.T) {
	installed, _, _ := claudeInstall([]byte(sampleSettings), bin)
	back, changed, err := claudeUninstall(installed)
	if err != nil || !changed || string(back) != sampleSettings {
		t.Fatalf("changed=%v err=%v\n%s", changed, err, back)
	}
}

func TestClaudeUninstallWithNothingInstalledChangesNothing(t *testing.T) {
	out, changed, err := claudeUninstall([]byte(sampleSettings))
	if err != nil || changed || string(out) != sampleSettings {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
}

func TestClaudeInstallIntoEmptyFileAndNoHooksKey(t *testing.T) {
	for _, in := range []string{"", "{}", `{"model":"x"}`} {
		out, changed, err := claudeInstall([]byte(in), bin)
		if err != nil || !changed || !strings.Contains(string(out), "register --harness claude") {
			t.Errorf("input %q: changed=%v err=%v out=%s", in, changed, err, out)
		}
	}
}

func TestClaudeInstallRejectsBrokenJSON(t *testing.T) {
	if _, _, err := claudeInstall([]byte(`{"hooks": [`), bin); err == nil {
		t.Fatal("want an error")
	}
}

func TestClaudeUninstallKeepsAForeignHookInTheSameGroup(t *testing.T) {
	in := `{"hooks":{"SessionEnd":[{"hooks":[{"type":"command","command":"keep-me"},{"type":"command","command":"` + bin + ` unregister --harness claude"}]}]}}`
	out, changed, err := claudeUninstall([]byte(in))
	if err != nil || !changed || !strings.Contains(string(out), "keep-me") || strings.Contains(string(out), "agent-bridge") {
		t.Fatalf("changed=%v err=%v\n%s", changed, err, out)
	}
}
