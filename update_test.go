package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRunner stands in for `go` and the downloaded binary.
type fakeRunner struct {
	newVersion string
	fail       string // a call whose arguments contain this fails
	calls      []string
}

func (f *fakeRunner) run(env []string, name string, args ...string) ([]byte, error) {
	call := strings.Join(append(append(env, filepath.Base(name)), args...), " ")
	f.calls = append(f.calls, call)
	if f.fail != "" && strings.Contains(call, f.fail) {
		return []byte("boom"), errors.New("exit status 1")
	}
	if len(args) == 1 && args[0] == "version" {
		return []byte("agent-bridge " + f.newVersion + "\n"), nil
	}
	return []byte("installed things\n"), nil
}

func TestUpdateDownloadsThenLetsTheNewBinaryInstall(t *testing.T) {
	f := &fakeRunner{newVersion: "v0.2.0"}
	var out strings.Builder
	if err := runUpdate(nil, &out, "v0.1.0", f.run); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 3 {
		t.Fatalf("want download, version, install; got %q", f.calls)
	}
	if !strings.HasPrefix(f.calls[0], "GOBIN=") || !strings.HasSuffix(f.calls[0], " go install github.com/revans/agent-bridge@latest") {
		t.Errorf("download: %q", f.calls[0])
	}
	if f.calls[2] != "agent-bridge install --apply" {
		t.Errorf("install: %q", f.calls[2])
	}
	for _, want := range []string{"installed things", "updated v0.1.0 -> v0.2.0"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestUpdatePassesBinDirAndSaysWhenNothingIsNewer(t *testing.T) {
	f := &fakeRunner{newVersion: "v0.1.0"}
	var out strings.Builder
	if err := runUpdate([]string{"--bin-dir", "/opt/bin"}, &out, "v0.1.0", f.run); err != nil {
		t.Fatal(err)
	}
	if f.calls[2] != "agent-bridge install --apply --bin-dir /opt/bin" {
		t.Errorf("install: %q", f.calls[2])
	}
	if !strings.Contains(out.String(), "already at v0.1.0") {
		t.Errorf("output: %s", out.String())
	}
}

// A download that fails, or a build too old to say its version, must change nothing.
func TestUpdateStopsBeforeInstalling(t *testing.T) {
	for _, fail := range []string{"go install", "agent-bridge version"} {
		f := &fakeRunner{newVersion: "v0.2.0", fail: fail}
		err := runUpdate(nil, &strings.Builder{}, "v0.1.0", f.run)
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("%s: want its output in the error, got %v", fail, err)
		}
		for _, call := range f.calls {
			if strings.Contains(call, "--apply") {
				t.Errorf("%s: installed anyway: %q", fail, f.calls)
			}
		}
	}
}
