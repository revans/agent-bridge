package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Transports delivers a message, keyed by a harness's Transport name. Passing it in
// keeps runSend testable and keeps each harness's delivery route out of the CLI code.
type Transports map[string]func(to Entry, text string) error

// defaultTransports are the real delivery routes.
func defaultTransports(getenv func(string) string) Transports {
	binary := func(env, name string) string {
		if path := getenv(env); path != "" {
			return path
		}
		return name
	}
	codexBin, grokBin := binary("AGENT_BRIDGE_CODEX", "codex"), binary("AGENT_BRIDGE_GROK", "grok")
	return Transports{
		"unix-socket": sendSocket,
		"codex-queue": func(to Entry, text string) error { return sendCodexQueue(codexBin, to, text) },
		"grok-leader": func(to Entry, text string) error {
			h, err := LookupHarness("grok")
			if err != nil {
				return err
			}
			return sendGrokLeader(grokBin, toolHome(h, getenv), grokTimeout, to, text)
		},
	}
}

func runSend(args []string, stdin io.Reader, stdout io.Writer, getenv func(string) string, reg *Registry, log *SendLog, tr Transports, caller string, now func() time.Time) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	to := fs.String("to", "", "target: uuid, uuid prefix (6+ chars) or name")
	file := fs.String("file", "", "read the message from this file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	body, err := messageBody(fs.Args(), *file, stdin)
	if err != nil {
		return err
	}
	entries, err := reg.List(true)
	if err != nil {
		return err
	}
	entries = withCurrentNames(entries, getenv)
	target, err := ResolveTarget(entries, *to)
	if err != nil {
		return err
	}
	from := senderFromEnv(entries, getenv, caller)
	if from != nil && from.UUID == target.UUID {
		return errors.New("refusing to send a message to this same session")
	}
	return deliver(from, target, body, stdout, log, tr, now())
}

func deliver(from *Entry, target Entry, body string, stdout io.Writer, log *SendLog, tr Transports, now time.Time) error {
	h, err := LookupHarness(target.Harness)
	if err != nil {
		return err
	}
	send, ok := tr[h.Transport]
	if !ok {
		return fmt.Errorf("no way to deliver to %s sessions (transport %q)", h.Name, h.Transport)
	}
	fromID := ""
	if from != nil {
		fromID = from.UUID
	}
	if err := log.Check(fromID, target.UUID, now); err != nil {
		return err
	}
	if err := send(target, Envelope(from, target, body)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "sent to %s %s\n", target.Harness, target.UUID)
	if err := log.Record(fromID, target.UUID, now); err != nil {
		fmt.Fprintf(stdout, "warning: the send was delivered but could not be logged, so the rate limit did not count it: %v\n", err)
	}
	return nil
}

// messageBody is the file, else the joined arguments, else stdin.
func messageBody(args []string, file string, stdin io.Reader) (string, error) {
	var body string
	switch {
	case file != "":
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read message file: %w", err)
		}
		body = string(raw)
	case len(args) > 0:
		body = strings.Join(args, " ")
	default:
		raw, err := io.ReadAll(stdin)
		if err != nil {
			return "", fmt.Errorf("read message from stdin: %w", err)
		}
		body = string(raw)
	}
	body = strings.TrimRight(body, "\n")
	if strings.TrimSpace(body) == "" {
		return "", errors.New("no message given (pass it as arguments, with --file, or on stdin)")
	}
	return body, nil
}

// senderFromEnv finds the registry entry for the session running this command, using
// the session id its tool exports to commands it runs. A tool started from inside
// another inherits that one's id too, so caller, the nearest tool, wins. It returns
// nil when unknown.
func senderFromEnv(entries []Entry, getenv func(string) string, caller string) *Entry {
	var found *Entry
	for _, h := range harnesses {
		if h.SessionEnv == "" || getenv(h.SessionEnv) == "" {
			continue
		}
		if found == nil || h.Name == caller {
			found = &Entry{Harness: h.Name, UUID: getenv(h.SessionEnv)}
		}
	}
	if found == nil {
		return nil
	}
	for i := range entries {
		if entries[i].sameSession(found.Harness, found.UUID) {
			return &entries[i]
		}
	}
	return found
}

// callerHarness names the tool whose process is the nearest ancestor of pid, or "".
func callerHarness(getenv func(string) string, pid int) string {
	for hops := 0; hops < maxAncestorHops && pid > 1; hops++ {
		for _, h := range harnesses {
			if exeBase(pid) == h.ProcessName || h.PIDEnv != "" && getenv(h.PIDEnv) == strconv.Itoa(pid) {
				return h.Name
			}
		}
		pid = parentPID(pid)
	}
	return ""
}

func sendLogFor(reg *Registry) *SendLog {
	return NewSendLog(filepath.Join(filepath.Dir(reg.path), "sends.jsonl"))
}
