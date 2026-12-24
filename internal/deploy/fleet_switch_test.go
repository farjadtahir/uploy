//go:build linux

package deploy

// Two servers, stood in for by folders: a fake ssh runs each server's script
// here, with the shared path pointed at that server's folder.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/project"
)

type farm struct {
	t            *testing.T
	root, source string
}

func newFarm(t *testing.T) *farm {
	t.Helper()
	f := &farm{t: t, root: t.TempDir(), source: t.TempDir()}
	bin := t.TempDir()
	fake := "#!/bin/sh\nwhile [ \"$1\" != -- ]; do shift; done\n" +
		"exec sh -c \"$(printf '%s' \"$3\" | sed \"s#/srv/site#$FARM/$2#g\")\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FARM", f.root)
	return f
}

func (f *farm) session(hosts ...string) *Session {
	f.t.Helper()
	for _, h := range hosts {
		for _, d := range []string{"releases", "shared", ".uploy/manifests"} {
			if err := os.MkdirAll(filepath.Join(f.root, h, d), 0o755); err != nil {
				f.t.Fatal(err)
			}
		}
	}
	c := &config.Config{Project: "p", Recipe: "static", Targets: map[string]*config.Target{
		"prod": {Hosts: hosts, Path: "/srv/site"},
	}}
	s, err := NewSession(c, "prod")
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *farm) deploy(s *Session, body string) (*Plan, error) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.source, "index.html"), []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
	local, err := project.Scan(f.source, project.NewExcluder("static", nil, nil))
	if err != nil {
		f.t.Fatal(err)
	}
	state, err := s.State(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	p := s.NewPlan(f.source, local, state)
	_, err = s.Apply(context.Background(), p, quiet{})
	return p, err
}

func (f *farm) live(host string) string {
	data, _ := os.ReadFile(filepath.Join(f.root, host, "current", "index.html"))
	return string(data)
}

// breakHistory makes the step after the switch fail on one server.
func (f *farm) breakHistory(host string) {
	f.t.Helper()
	history := filepath.Join(f.root, host, ".uploy", "history")
	if err := os.RemoveAll(history); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Mkdir(history, 0o755); err != nil {
		f.t.Fatal(err)
	}
}

func TestFailureAfterTheSwitchIsSwitchedBackEverywhere(t *testing.T) {
	for _, broken := range []string{"a", "b"} {
		f := newFarm(t)
		s := f.session("a", "b")
		if _, err := f.deploy(s, "one"); err != nil {
			t.Fatal(err)
		}
		f.breakHistory(broken)
		_, err := f.deploy(s, "two")
		var failed *FailedError
		if !errors.As(err, &failed) {
			t.Fatalf("broken %s: %v", broken, err)
		}
		if failed.Live || !failed.Undone {
			t.Errorf("broken %s: live %v, undone %v", broken, failed.Live, failed.Undone)
		}
		if f.live("a") != "one" || f.live("b") != "one" {
			t.Errorf("broken %s: a is %q, b is %q", broken, f.live("a"), f.live("b"))
		}
	}
}

func TestFailureAfterTheSwitchOnOneServerSaysItIsLive(t *testing.T) {
	f := newFarm(t)
	s := f.session("a")
	if _, err := f.deploy(s, "one"); err != nil {
		t.Fatal(err)
	}
	f.breakHistory("a")
	_, err := f.deploy(s, "two")
	var failed *FailedError
	if !errors.As(err, &failed) || !failed.Live || f.live("a") != "two" {
		t.Fatalf("live %q, error %v", f.live("a"), err)
	}
	// The release was recorded first, so it can be listed and rolled back.
	state, err := s.State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if current, ok := state.Find(state.Current); !ok || current.Previous == "" {
		t.Fatalf("no record of the live release: %+v", state.Releases)
	}
}

func TestUndoNamesAServerWithNothingToGoBackTo(t *testing.T) {
	f := newFarm(t)
	if _, err := f.deploy(f.session("a"), "one"); err != nil {
		t.Fatal(err)
	}
	s := f.session("a", "b")
	p, err := f.deploy(s, "two")
	if err != nil {
		t.Fatal(err)
	}
	stayed, err := s.Undo(context.Background(), p)
	if err != nil || !slices.Equal(stayed, []string{"b"}) {
		t.Fatalf("stayed %v, error %v", stayed, err)
	}
	if f.live("a") != "one" || f.live("b") != "two" {
		t.Fatalf("a is %q, b is %q", f.live("a"), f.live("b"))
	}
}

func TestErrorsNameTheServer(t *testing.T) {
	f := newFarm(t)
	s := f.session("a", "b")
	if err := os.WriteFile(filepath.Join(f.root, "b", ".uploy", "lock"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := s.Lock(context.Background())
	var on *ServerError
	if !errors.As(err, &on) || on.Host != "b" || !strings.HasPrefix(err.Error(), "b: ") {
		t.Fatalf("%v", err)
	}
}
