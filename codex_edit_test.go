package main

import (
	"strings"
	"testing"
)

const sampleCodex = `model = "m"
personality = "pragmatic"
[projects."/home/u/a"]
trust_level = "trusted"

[notice]
x = 1
`

// codexRewritten is the shape Codex leaves after it trusts the hooks: its own [hooks]
// table, blank lines around it and a [hooks.state] table per hook.
const codexRewritten = `model = "m"
personality = "pragmatic"

[hooks]
SessionStart = [{ hooks = [{ type = "command", command = "/home/u/.local/bin/agent-bridge register --harness codex" }] }]
SessionEnd = [{ hooks = [{ type = "command", command = "/home/u/.local/bin/agent-bridge unregister --harness codex" }] }]

[hooks.state]

[hooks.state."/home/u/.codex/config.toml:session_start:0:0"]
trusted_hash = "sha256:aaa"

[hooks.state."/home/u/.codex/config.toml:session_end:0:0"]
trusted_hash = "sha256:bbb"

[projects."/home/u/a"]
trust_level = "trusted"
`

func TestCodexInstallWritesTheTableFormAboveTheFirstTable(t *testing.T) {
	out, changed, err := codexInstall(sampleCodex, bin)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	hooks, table := strings.Index(out, "[hooks]\n"), strings.Index(out, "[projects")
	if hooks < 0 || hooks > table {
		t.Fatalf("[hooks] must sit above the first table:\n%s", out)
	}
	for _, want := range []string{"SessionStart = [", "SessionEnd = [", bin + " register --harness codex", bin + " unregister --harness codex"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
}

// Codex rewrote a comment placed above its hooks into a broken table header, so the
// installer writes none.
func TestCodexInstallWritesNoComments(t *testing.T) {
	out, _, _ := codexInstall(sampleCodex, bin)
	if strings.Contains(out, "#") {
		t.Fatalf("the installer must not add comments:\n%s", out)
	}
}

func TestCodexInstallIsIdempotent(t *testing.T) {
	once, _, _ := codexInstall(sampleCodex, bin)
	twice, changed, err := codexInstall(once, bin)
	if err != nil || changed || once != twice {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
}

func TestCodexInstallRecognizesWhatCodexRewrote(t *testing.T) {
	out, changed, err := codexInstall(codexRewritten, bin)
	if err != nil || changed || out != codexRewritten {
		t.Fatalf("a rewritten file with our hooks must be left alone: changed=%v err=%v", changed, err)
	}
}

func TestCodexUninstallRestoresTheOriginalText(t *testing.T) {
	installed, _, _ := codexInstall(sampleCodex, bin)
	back, changed, err := codexUninstall(installed)
	if err != nil || !changed || back != sampleCodex {
		t.Fatalf("changed=%v err=%v\n%s", changed, err, back)
	}
}

func TestCodexUninstallFromARewrittenFileKeepsEverythingElse(t *testing.T) {
	out, changed, err := codexUninstall(codexRewritten)
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if strings.Contains(out, "agent-bridge") || strings.Contains(out, "[hooks]\n") {
		t.Fatalf("our hooks and the empty [hooks] header must go:\n%s", out)
	}
	for _, keep := range []string{`model = "m"`, "[hooks.state]", "sha256:aaa", "sha256:bbb", `[projects."/home/u/a"]`} {
		if !strings.Contains(out, keep) {
			t.Errorf("uninstall dropped %q:\n%s", keep, out)
		}
	}
}

func TestCodexUninstallWithNothingInstalledChangesNothing(t *testing.T) {
	out, changed, err := codexUninstall(sampleCodex)
	if err != nil || changed || out != sampleCodex {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
}

func TestCodexUninstallKeepsAUsersOwnKeysInTheHooksTable(t *testing.T) {
	in := "[hooks]\nSessionStart = [{ hooks = [{ type = \"command\", command = \"" + bin + " register --harness codex\" }] }]\nSessionEnd = [{ hooks = [{ type = \"command\", command = \"" + bin + " unregister --harness codex\" }] }]\nStop = []\n"
	out, changed, err := codexUninstall(in)
	if err != nil || !changed || !strings.Contains(out, "[hooks]") || !strings.Contains(out, "Stop = []") || strings.Contains(out, "agent-bridge") {
		t.Fatalf("changed=%v err=%v\n%s", changed, err, out)
	}
}

func TestCodexInstallAllowsAnExistingHooksStateTable(t *testing.T) {
	in := "model = \"m\"\n\n[hooks.state.\"x\"]\ntrusted_hash = \"sha256:z\"\n"
	out, changed, err := codexInstall(in, bin)
	if err != nil || !changed || !strings.Contains(out, "[hooks]\n") || !strings.Contains(out, "sha256:z") {
		t.Fatalf("changed=%v err=%v\n%s", changed, err, out)
	}
}

func TestCodexInstallRefusesForeignHooks(t *testing.T) {
	cases := []string{
		"hooks = {}\n[a]\n",
		"  hooks = { x = 1 }\n",
		"[hooks]\nSessionStart = []\n",
		"[[hooks.SessionStart]]\n",
		"[hooks.SessionStart]\n",
	}
	for _, in := range cases {
		if _, _, err := codexInstall(in, bin); err == nil {
			t.Errorf("want a refusal for %q", in)
		}
	}
}

func TestCodexInstallRefusesAHalfInstalledFile(t *testing.T) {
	in := "[hooks]\nSessionStart = [{ hooks = [{ type = \"command\", command = \"" + bin + " register --harness codex\" }] }]\n"
	if _, _, err := codexInstall(in, bin); err == nil {
		t.Fatal("only one of our two hooks is present: want an error, not a guess")
	}
}

func TestCodexInstallWithNoTablesAppendsAtTheEnd(t *testing.T) {
	out, changed, err := codexInstall("model = \"m\"\n", bin)
	if err != nil || !changed || !strings.HasSuffix(out, "\n") || strings.HasSuffix(out, "\n\n") || !strings.Contains(out, "[hooks]\n") {
		t.Fatalf("changed=%v err=%v\n%q", changed, err, out)
	}
	back, _, _ := codexUninstall(out)
	if back != "model = \"m\"\n" {
		t.Fatalf("uninstall should restore the file, got %q", back)
	}
}

func TestCodexInstallOnAnEmptyFile(t *testing.T) {
	out, changed, err := codexInstall("", bin)
	if err != nil || !changed || !strings.HasPrefix(out, "[hooks]\n") {
		t.Fatalf("changed=%v err=%v\n%q", changed, err, out)
	}
}
