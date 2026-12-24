package deploy

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
)

func TestOnlyThePublishFolderIsRead(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"src/secret.js": "source", "dist/index.html": "built", "dist/.env": "KEY=1"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := &config.Config{Recipe: "static", Publish: "dist"}
	res, err := Scan(c, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.Files["index.html"]; !ok || len(res.Files) != 1 || res.Root != filepath.Join(dir, "dist") {
		t.Errorf("read %v from %s", res.Files, res.Root)
	}
	c.Publish = "missing"
	if _, err := Scan(c, dir); err == nil {
		t.Error("a folder that was never built must stop the deploy")
	}
}

func TestPublishMustStayInsideTheProject(t *testing.T) {
	for _, p := range []string{"..", "../out", "/var/www", ".", "a/../.."} {
		c := &config.Config{Project: "p", Recipe: "static", Publish: p}
		if c.Validate() == nil {
			t.Errorf("publish %q was accepted", p)
		}
	}
}
