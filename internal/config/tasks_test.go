package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, File)
}

const base = "project: p\nrecipe: php\n"
const target = "targets:\n  t: {host: example.com, path: /var/www/p}\n"

func TestTasksAndImports(t *testing.T) {
	file := project(t, map[string]string{
		File: base + "import: [deploy/team.yaml]\ntasks:\n  clear: echo mine\nhooks:\n  after_activate: [\"@clear\", \"@warm\"]\n" +
			"targets:\n  t:\n    host: example.com\n    path: /var/www/p\n    hooks:\n      before_activate: [\"@warm\"]\n",
		"deploy/team.yaml": "tasks:\n  clear: echo theirs\n  warm: [echo one, echo two]\nhooks:\n  before_deploy: [\"echo team\"]\n  after_activate: [echo replaced]\nshared: [uploads]\nexclude: [docs]\n",
	})
	c, err := Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"echo mine", "echo one", "echo two"}; !slices.Equal(c.Hooks.AfterActivate, want) {
		t.Errorf("after_activate is %q", c.Hooks.AfterActivate)
	}
	if !slices.Equal(c.Hooks.BeforeDeploy, []string{"echo team"}) || !slices.Equal(c.Shared, []string{"uploads"}) {
		t.Errorf("the imported hook or shared list is missing: %q %q", c.Hooks.BeforeDeploy, c.Shared)
	}
	if !slices.Contains(c.Exclude, "docs") || !slices.Contains(c.Exclude, "/deploy/team.yaml") {
		t.Errorf("exclude is %q", c.Exclude)
	}
	if got := c.HooksFor(c.Targets["t"]).BeforeActivate; !slices.Equal(got, []string{"echo one", "echo two"}) {
		t.Errorf("the target's hook is %q", got)
	}

	// Saving, as uploy target add does, keeps the file as it was written.
	c.Targets["u"] = &Target{Host: "example.org", Path: "/var/www/u"}
	if err := c.Save(file); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(file)
	saved := string(data)
	for _, want := range []string{"'@warm'", "import:", "example.org"} {
		if !strings.Contains(strings.ReplaceAll(saved, `"`, "'"), want) {
			t.Errorf("%s is missing:\n%s", want, saved)
		}
	}
	for _, unwanted := range []string{"echo one", "echo team", "uploads", "docs"} {
		if strings.Contains(saved, unwanted) {
			t.Errorf("%s was copied into the file:\n%s", unwanted, saved)
		}
	}
	if _, err := Load(file); err != nil {
		t.Fatalf("the saved file does not load: %v", err)
	}
}

func TestBadTasksAndImports(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"unknown task":       {File: base + "hooks:\n  after_activate: [\"@nope\"]\n" + target},
		"task calls task":    {File: base + "tasks:\n  a: \"@b\"\n  b: echo\n" + target},
		"empty task":         {File: base + "tasks:\n  a: []\n" + target},
		"outside":            {File: base + "import: [../x.yaml]\n" + target},
		"absolute":           {File: base + "import: [/etc/hostname]\n" + target},
		"missing":            {File: base + "import: [x.yaml]\n" + target},
		"sets targets":       {File: base + "import: [x.yaml]\n" + target, "x.yaml": "targets: {}\n"},
		"sets webhooks":      {File: base + "import: [x.yaml]\n" + target, "x.yaml": "notify: [{url: https://example.com}]\n"},
		"imports more":       {File: base + "import: [x.yaml]\n" + target, "x.yaml": "import: [y.yaml]\n"},
		"server hook on ftp": {File: base + "import: [x.yaml]\ntargets:\n  t: {method: ftps, host: example.com, user: u, path: /www}\n", "x.yaml": "hooks:\n  after_activate: [ls]\n"},
	} {
		if _, err := Load(project(t, files)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// A link must not lead out of the project either.
	file := project(t, map[string]string{File: base + "import: [x.yaml]\n" + target})
	outside := filepath.Join(t.TempDir(), "o.yaml")
	_ = os.WriteFile(outside, []byte("exclude: [a]\n"), 0o644)
	if os.Symlink(outside, filepath.Join(filepath.Dir(file), "x.yaml")) == nil {
		if _, err := Load(file); err == nil {
			t.Error("a link out of the project was followed")
		}
	}
}
