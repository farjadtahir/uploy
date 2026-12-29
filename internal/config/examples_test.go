package config

import (
	"path/filepath"
	"testing"
)

func TestExamplesAreValid(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.yaml")
	if len(files) == 0 {
		t.Fatal("no examples found")
	}
	for _, f := range files {
		c, err := Load(f)
		if err != nil {
			t.Error(err)
			continue
		}
		for _, name := range c.TargetNames() {
			if _, err := c.Resolve(name); err != nil {
				t.Errorf("%s: %v", f, err)
			}
		}
	}
}

func TestEveryRecipeHasAnExample(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.yaml")
	shown := map[string]bool{}
	for _, f := range files {
		if c, err := Load(f); err == nil {
			shown[c.Recipe] = true
		}
	}
	for _, recipe := range []string{"laravel", "symfony", "codeigniter", "drupal", "cakephp", "yii2", "craftcms", "wordpress", "php", "node", "static"} {
		if !shown[recipe] {
			t.Errorf("no example for %s", recipe)
		}
	}
}

func TestStatePathCannotBeTheRoot(t *testing.T) {
	for _, bad := range []string{"/", "//", "/a/.."} {
		c := &Config{Project: "p", Recipe: "static", Targets: map[string]*Target{
			"t": {Method: "ftps", Host: "example.com", User: "u", Path: "/public_html", StatePath: bad},
		}}
		if _, err := c.Resolve("t"); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
