package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecretsStayLocal(t *testing.T) {
	for _, p := range []string{".env", "config/.env.production", "keys/site.pem", "id_rsa", "auth.json"} {
		if !Secret(p) {
			t.Errorf("%s should be held back", p)
		}
	}
	for _, p := range []string{".env.example", "vendor/composer/ca-bundle/res/cacert.pem", "app/Key.php"} {
		if Secret(p) {
			t.Errorf("%s should be uploaded", p)
		}
	}
}

func TestScanAndCompare(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("app/a.php", "1")
	write("app/b.php", "1")
	write(".env", "secret")
	write("storage/log", "x")
	ex := NewExcluder("laravel", nil, nil)
	before, err := Scan(dir, ex)
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Files) != 2 {
		t.Fatalf("got %v", before.Files)
	}
	write("app/a.php", "2")
	write("app/c.php", "1")
	os.Remove(filepath.Join(dir, "app/b.php"))
	after, err := Scan(dir, ex)
	if err != nil {
		t.Fatal(err)
	}
	d := Compare(before.Files, after.Files)
	if len(d.Added) != 1 || len(d.Changed) != 1 || len(d.Removed) != 1 {
		t.Fatalf("got %+v", d)
	}
}
