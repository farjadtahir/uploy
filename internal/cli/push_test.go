package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/goccy/go-yaml"
)

func TestDeployOnPush(t *testing.T) {
	p := &pipeline{name: "staging", version: latestRelease, ssh: true}
	if strings.Contains(p.github(), "\n  push:") {
		t.Fatal("a push must not deploy unless asked for")
	}
	if err := p.deployOnPush(&config.Target{Branch: "main"}, "main"); err != nil {
		t.Fatal(err)
	}
	var w struct {
		On map[string]any `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(p.github()), &w); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.On["push"]; !ok {
		t.Fatalf("no push trigger: %v", w.On)
	}
	for name, c := range map[string]struct {
		p      pipeline
		t      config.Target
		branch string
	}{
		"protected":     {pipeline{protected: true}, config.Target{}, "main"},
		"other branch":  {pipeline{}, config.Target{Branch: "release"}, "main"},
		"pattern":       {pipeline{}, config.Target{}, "*"},
		"breaks a list": {pipeline{}, config.Target{}, "main]\n  x: [y"},
	} {
		if c.p.deployOnPush(&c.t, c.branch) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestActionRunsTheSameRelease(t *testing.T) {
	data, err := os.ReadFile("../../action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var a struct {
		Inputs map[string]struct {
			Default string `yaml:"default"`
		} `yaml:"inputs"`
		Runs struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"runs"`
	}
	if err := yaml.Unmarshal(data, &a); err != nil {
		t.Fatal(err)
	}
	if got := a.Inputs["version"].Default; got != latestRelease {
		t.Errorf("action.yml runs %s, not %s", got, latestRelease)
	}
	for _, s := range a.Runs.Steps {
		if strings.Contains(s.Run, "${{") {
			t.Error("an expression inside a script would run input text as a command")
		}
	}
}
