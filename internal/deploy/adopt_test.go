//go:build linux

package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/project"
)

// otherTool lays out a site as Deployer leaves it. link is what
// current points to.
func (f *farm) otherTool(host, release, link string) {
	f.t.Helper()
	dir := filepath.Join(f.root, host, "releases", release)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	for _, name := range []string{"index.html", "gone.html"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("theirs"), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
	if err := os.Symlink(link, filepath.Join(f.root, host, "current")); err != nil {
		f.t.Fatal(err)
	}
}

func TestTakingOverAnotherToolsSite(t *testing.T) {
	f := newFarm(t)
	s := f.session("a")
	f.otherTool("a", "144", "releases/144")
	ctx := context.Background()

	_, err := s.State(ctx)
	var other *ForeignError
	if !errors.As(err, &other) || other.Release != "144" {
		t.Fatalf("taken over without being asked: %v", err)
	}
	s.Adopt = true
	p, err := f.deploy(s, "ours")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Adopting || p.Previous != "144" || f.live("a") != "ours" {
		t.Fatalf("adopting %v, previous %q, live %q", p.Adopting, p.Previous, f.live("a"))
	}
	if _, err := os.Stat(filepath.Join(f.root, "a", "current", "gone.html")); err == nil {
		t.Error("a file that is not in the project was carried over")
	}

	// From here on it is an ordinary site, and the old release can come back.
	s.Adopt = false
	if _, err := s.Undo(ctx, p); err != nil {
		t.Fatal(err)
	}
	if f.live("a") != "theirs" {
		t.Fatalf("after the rollback the site is %q", f.live("a"))
	}
	state, err := s.State(ctx)
	if err != nil {
		t.Fatalf("a release UpLoy rolled back to is not foreign any more: %v", err)
	}
	if r, ok := state.Find("144"); !ok || !r.Adopted || !r.Current {
		t.Fatalf("not listed: %+v", state.Releases)
	}

	// Old releases of UpLoy are tidied, those of the other tool are not.
	s.Config.KeepReleases = 2
	for _, body := range []string{"1", "2", "3", "4"} {
		if p, err = f.deploy(s, body); err != nil {
			t.Fatal(err)
		}
	}
	if p.Adopting {
		t.Error("still adopting after the first deploy")
	}
	if _, err := os.Stat(filepath.Join(f.root, "a", "releases", "144", "index.html")); err != nil {
		t.Error("the other tool's release was deleted")
	}
	if all, _ := os.ReadDir(filepath.Join(f.root, "a", "releases")); len(all) != 3 {
		t.Errorf("%d releases are left, want 144 and two of ours", len(all))
	}
}

func TestOnlyAReleaseInsideTheSiteCanBeTakenOver(t *testing.T) {
	for link, ok := range map[string]bool{
		"/srv/site/releases/7": true, "releases/7": true,
		"/srv/other/releases/7": false, "../b/releases/7": false, "releases/8": false, "releases": false,
	} {
		f := newFarm(t)
		s := f.session("a")
		s.Adopt = true
		// The fake server lives in a folder, so its full path differs.
		f.otherTool("a", "7", strings.Replace(link, "/srv/site", filepath.Join(f.root, "a"), 1))
		if _, err := s.State(context.Background()); (err == nil) != ok {
			t.Errorf("current -> %s: %v", link, err)
		}
	}
}

func TestNodePackagesFollowTheLockFile(t *testing.T) {
	f := newFarm(t)
	s := f.session("a")
	s.Config.NodeModules, s.Config.KeepReleases = true, 2
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	for name, body := range map[string]string{
		"node": "echo v24.0.0",
		"npm": "echo \"$@\" >> " + log + "\nif grep -q broken package-lock.json; then mkdir node_modules; echo 'no such package' >&2; exit 1; fi\n" +
			"mkdir node_modules && cp package-lock.json node_modules/version",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	lock := func(body string) {
		for _, name := range []string{"package.json", "package-lock.json"} {
			if err := os.WriteFile(filepath.Join(f.source, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	installs := func() int {
		data, _ := os.ReadFile(log)
		return strings.Count(string(data), "ci --omit=dev")
	}
	live := func() string {
		data, _ := os.ReadFile(filepath.Join(f.root, "a", "current", "node_modules", "version"))
		return string(data)
	}
	deploy := func(body string) *Plan {
		t.Helper()
		p, err := f.deploy(s, body)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	lock("one")
	deploy("a")
	deploy("b")
	if installs() != 1 || live() != "one" {
		t.Fatalf("%d installs for one lock file, live %q", installs(), live())
	}
	lock("two")
	p := deploy("c")
	if installs() != 2 || live() != "two" {
		t.Fatalf("%d installs, live %q", installs(), live())
	}
	if _, err := s.Undo(context.Background(), p); err != nil || live() != "one" {
		t.Fatalf("a rollback has packages %q: %v", live(), err)
	}

	// A failed install stops before the switch, and is tried again.
	lock("broken")
	if _, err := f.deploy(s, "d"); err == nil || !strings.Contains(err.Error(), "no such package") {
		t.Fatalf("got %v", err)
	}
	if f.live("a") != "b" || live() != "one" {
		t.Fatalf("the live site changed: %q with packages %q", f.live("a"), live())
	}

	lock("three")
	for _, body := range []string{"e", "f", "g"} {
		deploy(body)
	}
	if left, _ := os.ReadDir(filepath.Join(f.root, "a", ".uploy", "node")); len(left) != 1 {
		t.Errorf("%d package folders are left, want only the one in use", len(left))
	}
}

func TestNodePackagesNeedALockFile(t *testing.T) {
	if needNodeFiles(project.Manifest{"package.json": {}}) == nil {
		t.Error("a missing lock file was accepted")
	}
}
