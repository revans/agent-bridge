package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	modulePath    = "github.com/revans/agent-bridge"
	updateTimeout = 5 * time.Minute
)

// commandRunner runs a program with env added to this one's, returning all it printed.
type commandRunner func(env []string, name string, args ...string) ([]byte, error)

func execCommand(env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), updateTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	return cmd.CombinedOutput()
}

// runUpdate downloads the latest release and has that build install itself, so the
// binary, the skill and the notes stay matched. It runs only when asked for.
func runUpdate(args []string, stdout io.Writer, current string, run commandRunner) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	binDir := fs.String("bin-dir", "", "where the binary is installed (default ~/.local/bin)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "agent-bridge-update-")
	if err != nil {
		return fmt.Errorf("create download directory: %w", err)
	}
	defer os.RemoveAll(tmp)

	step := func(what string, env []string, name string, args ...string) ([]byte, error) {
		out, err := run(env, name, args...)
		if err != nil {
			return nil, fmt.Errorf("%s: %w: %s", what, err, strings.TrimSpace(string(out)))
		}
		return out, nil
	}
	if _, err := step("download with go install", []string{"GOBIN=" + tmp}, "go", "install", modulePath+"@latest"); err != nil {
		return err
	}
	downloaded := filepath.Join(tmp, "agent-bridge")
	out, err := step("ask the download its version", nil, downloaded, "version")
	if err != nil {
		return err
	}
	latest := strings.TrimPrefix(strings.TrimSpace(string(out)), "agent-bridge ")

	install := []string{"install", "--apply"}
	if *binDir != "" {
		install = append(install, "--bin-dir", *binDir)
	}
	out, err = step("install the download", nil, downloaded, install...)
	if err != nil {
		return err
	}
	if _, err := stdout.Write(out); err != nil {
		return err
	}
	if latest == current {
		fmt.Fprintf(stdout, "already at %s\n", current)
	} else {
		fmt.Fprintf(stdout, "updated %s -> %s\n", current, latest)
	}
	return nil
}
