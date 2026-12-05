package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Codex rewrites config.toml after it trusts a hook: it turns whatever form we wrote
// into its own `[hooks]` table plus `[hooks.state]` tables. A comment above an inline
// `hooks = {...}` came back as a broken table header, so the installer writes the
// table form Codex itself writes, with no comments, and recognizes its entries by the
// command text, not by a marker.
var (
	codexCommand    = regexp.MustCompile(`command\s*=\s*"([^"]*)"`)
	codexHooksKey   = regexp.MustCompile(`^\s*hooks\s*=`)
	codexHooksTable = regexp.MustCompile(`^\s*\[\[?\s*hooks\s*(\.|\])`)
	codexStateTable = regexp.MustCompile(`^\s*\[\s*hooks\s*\.\s*state\b`)
	codexHooksHead  = regexp.MustCompile(`^\s*\[\s*hooks\s*\]\s*$`)
)

// codexInstall adds a `[hooks]` table above the first table in config.toml. It does
// not parse TOML: a top-level value that continues over several lines with a line
// starting with "[" would fool the "first table" search.
func codexInstall(text, bin string) (string, bool, error) {
	lines := splitLines(text)
	start, end := ourLine(lines, "SessionStart", "register"), ourLine(lines, "SessionEnd", "unregister")
	switch {
	case start >= 0 && end >= 0:
		return text, false, nil
	case start >= 0 || end >= 0:
		return "", false, fmt.Errorf("config.toml has only one of the two agent-bridge hooks; run agent-bridge uninstall --apply, then install again")
	}
	if err := refuseForeignHooks(lines, bin); err != nil {
		return "", false, err
	}
	at := firstTable(lines)
	block := []string{"[hooks]", codexEventLine("SessionStart", bin, "register"), codexEventLine("SessionEnd", bin, "unregister")}
	if at < len(lines) {
		block = append(block, "")
	}
	out := append(append(append([]string{}, lines[:at]...), block...), lines[at:]...)
	return strings.Join(out, "\n") + "\n", true, nil
}

// codexUninstall removes this tool's two hook lines, and the [hooks] header when
// nothing else is left under it. Codex's [hooks.state] tables are not ours to remove.
func codexUninstall(text string) (string, bool, error) {
	lines := splitLines(text)
	start, end := ourLine(lines, "SessionStart", "register"), ourLine(lines, "SessionEnd", "unregister")
	if start < 0 && end < 0 {
		return text, false, nil
	}
	drop := map[int]bool{}
	for _, i := range []int{start, end} {
		if i >= 0 {
			drop[i] = true
		}
	}
	if head := sectionHead(lines, minNonNeg(start, end)); head >= 0 && codexHooksHead.MatchString(lines[head]) && sectionEmptyAfter(lines, head, drop) {
		drop[head] = true
		for j := maxKey(drop) + 1; j < len(lines) && strings.TrimSpace(lines[j]) == ""; j++ {
			drop[j] = true
			break
		}
	}
	var kept []string
	for i, l := range lines {
		if !drop[i] {
			kept = append(kept, l)
		}
	}
	if len(kept) == 0 {
		return "", true, nil
	}
	return strings.Join(kept, "\n") + "\n", true, nil
}

// refuseForeignHooks stops when config.toml already configures hooks we did not write.
// Codex's own [hooks.state] trust tables are fine.
func refuseForeignHooks(lines []string, bin string) error {
	for _, l := range lines {
		if codexStateTable.MatchString(l) {
			continue
		}
		if codexHooksKey.MatchString(l) || codexHooksTable.MatchString(l) {
			return fmt.Errorf("config.toml already configures hooks; add these under [hooks] by hand:\n%s\n%s",
				codexEventLine("SessionStart", bin, "register"), codexEventLine("SessionEnd", bin, "unregister"))
		}
	}
	return nil
}

// ourLine is the index of the `event = [...]` line that runs this tool's verb, or -1.
func ourLine(lines []string, event, verb string) int {
	prefix := regexp.MustCompile(`^\s*` + event + `\s*=`)
	for i, l := range lines {
		if !prefix.MatchString(l) {
			continue
		}
		for _, m := range codexCommand.FindAllStringSubmatch(l, -1) {
			if isOurs(m[1], verb, "codex") {
				return i
			}
		}
	}
	return -1
}

func codexEventLine(event, bin, verb string) string {
	return fmt.Sprintf(`%s = [{ hooks = [{ type = "command", command = "%s" }] }]`, event, hookCommand(bin, verb, "codex"))
}

func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func firstTable(lines []string) int {
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			return i
		}
	}
	return len(lines)
}

// sectionHead is the nearest line at or above i that starts a table, or -1.
func sectionHead(lines []string, i int) int {
	for ; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "[") {
			return i
		}
	}
	return -1
}

// sectionEmptyAfter reports whether the table that starts at head holds nothing but
// blank lines once the dropped lines are gone.
func sectionEmptyAfter(lines []string, head int, drop map[int]bool) bool {
	for j := head + 1; j < len(lines); j++ {
		if strings.HasPrefix(strings.TrimSpace(lines[j]), "[") {
			return true
		}
		if !drop[j] && strings.TrimSpace(lines[j]) != "" {
			return false
		}
	}
	return true
}

func minNonNeg(a, b int) int {
	switch {
	case a < 0:
		return b
	case b < 0:
		return a
	case a < b:
		return a
	}
	return b
}

func maxKey(m map[int]bool) int {
	max := -1
	for k := range m {
		if k > max {
			max = k
		}
	}
	return max
}
