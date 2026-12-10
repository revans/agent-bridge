// Command agent-bridge keeps one list of the LLM sessions open on this machine,
// across harnesses, so one session can find another to message.
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"text/tabwriter"
	"time"
)

//go:embed banner.txt
var banner string

const usage = `usage: agent-bridge COMMAND

  register   --harness NAME   read a SessionStart hook's JSON on stdin and add the session
  unregister --harness NAME   read a SessionEnd hook's JSON on stdin and remove the session
  list       [--all] [--json] show open sessions (--all adds dead ones)
  send       --to TARGET [--file F | MESSAGE...]   message an open session (stdin if no message)
             TARGET is a uuid, a uuid prefix (6+ characters) or a session name
  prune                       remove dead sessions
  harnesses                   show the tools it knows
  help                        show this
  version                     show which build this is
  update     [--bin-dir DIR]  download the latest release and install it (needs Go)
  install    [--apply] [--bin-dir DIR] [--config NAME=PATH]   add hooks, notes and the skill for each tool
  uninstall  [--apply] [--config NAME=PATH]                   remove only what install added
             (install and uninstall are a dry run unless --apply is given)

The registry is $AGENT_BRIDGE_HOME/sessions.yaml (default ~/.local/share/agent-bridge).`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Getenv, os.Getppid()); err != nil {
		fmt.Fprintln(os.Stderr, "agent-bridge:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout io.Writer, getenv func(string) string, ppid int) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	reg, err := openRegistry(getenv)
	if err != nil {
		return err
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "--help", "-h":
		_, err := fmt.Fprintf(stdout, "%s\n%s\n", banner, usage)
		return err
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, "agent-bridge", buildVersion(debug.ReadBuildInfo()))
		return nil
	case "register", "unregister":
		return runHook(cmd, rest, stdin, getenv, ppid, reg)
	case "update":
		return runUpdate(rest, stdout, buildVersion(debug.ReadBuildInfo()), execCommand)
	case "list":
		return runList(rest, stdout, reg, getenv)
	case "prune":
		n, err := reg.Prune()
		fmt.Fprintf(stdout, "removed %d dead session(s)\n", n)
		return err
	case "send":
		return runSend(rest, stdin, stdout, getenv, reg, sendLogFor(reg), defaultTransports(getenv), callerHarness(getenv, ppid), time.Now)
	case "install", "uninstall":
		return runInstall(cmd, rest, stdout, getenv)
	case "harnesses":
		for _, h := range harnesses {
			fmt.Fprintln(stdout, h.Name)
		}
		return nil
	default:
		return fmt.Errorf("unknown command %q\n%s", cmd, usage)
	}
}

func openRegistry(getenv func(string) string) (*Registry, error) {
	dir := getenv("AGENT_BRIDGE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find home directory: %w", err)
		}
		dir = filepath.Join(home, ".local", "share", "agent-bridge")
	}
	return NewRegistry(filepath.Join(dir, "sessions.yaml")), nil
}

// configFlags collects repeated --config NAME=PATH values.
type configFlags map[string]string

func (c configFlags) String() string { return fmt.Sprint(map[string]string(c)) }

func (c configFlags) Set(v string) error {
	name, path, ok := strings.Cut(v, "=")
	if !ok || name == "" || path == "" {
		return fmt.Errorf("want NAME=PATH, got %q", v)
	}
	if _, err := LookupHarness(name); err != nil {
		return err
	}
	c[name] = path
	return nil
}

func runInstall(cmd string, args []string, stdout io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	apply := fs.Bool("apply", false, "write the changes (default is a dry run)")
	binDir := fs.String("bin-dir", "", "where to put the binary (default ~/.local/bin)")
	configs := configFlags{}
	fs.Var(configs, "config", "NAME=PATH: use this config file for a harness (repeatable)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("find home directory: %w", err)
	}
	if *binDir == "" {
		*binDir = filepath.Join(home, ".local", "bin")
	}
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find this binary: %w", err)
	}
	opts := InstallOptions{Apply: *apply, BinDir: *binDir, Home: home, Self: self, Configs: configs, Now: time.Now}
	if cmd == "uninstall" {
		return Uninstall(opts, stdout)
	}
	return Install(opts, stdout)
}

func runHook(cmd string, args []string, stdin io.Reader, getenv func(string) string, ppid int, reg *Registry) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	harness := fs.String("harness", "", "tool the hook belongs to")
	if err := fs.Parse(args); err != nil {
		return err
	}
	e, err := EntryFromHook(*harness, stdin, getenv, ppid)
	if err != nil {
		return err
	}
	if cmd == "register" {
		return reg.Register(e)
	}
	return reg.Unregister(e.Harness, e.UUID)
}

func runList(args []string, stdout io.Writer, reg *Registry, getenv func(string) string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	all := fs.Bool("all", false, "include dead sessions")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	entries, err := reg.List(*all)
	if err != nil {
		return err
	}
	entries = withCurrentNames(entries, getenv)
	if *asJSON {
		return json.NewEncoder(stdout).Encode(entries)
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "HARNESS\tNAME\tUUID\tPID\tSTATE\tCWD")
	for _, e := range entries {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%s\t%s\n", e.Harness, e.Name, e.UUID, e.PID, e.State(), e.CWD)
	}
	return tw.Flush()
}
