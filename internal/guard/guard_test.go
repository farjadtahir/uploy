package guard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRedact(t *testing.T) {
	for _, in := range []string{
		"DB_PASSWORD=hunter2xyz", `'password' => 'hunter2xyz'`, `{"api_key":"hunter2xyz"}`,
		"https://user:hunter2xyz@repo.example.com/x", "Authorization: Bearer hunter2xyz",
		"mysql --password=hunter2xyz", "-----BEGIN RSA PRIVATE KEY-----\nhunter2xyz\n-----END RSA PRIVATE KEY-----",
	} {
		if out := Redact(in); strings.Contains(out, "hunter2xyz") {
			t.Errorf("Redact(%q) = %q", in, out)
		}
	}
	if s := "php artisan migrate --force"; Redact(s) != s {
		t.Error("ordinary text changed")
	}
}

func TestTrustAndApprovalAreNarrow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	cfg := filepath.Join(home, "uploy.yaml")
	os.WriteFile(cfg, []byte("a"), 0o644)
	if Trusted(cfg) {
		t.Fatal("trusted before anyone said so")
	}
	if err := Trust(cfg); err != nil || !Trusted(cfg) {
		t.Fatal("not trusted", err)
	}
	os.WriteFile(cfg, []byte("b"), 0o644)
	if Trusted(cfg) {
		t.Fatal("still trusted after a change")
	}
	r := Request{ID: "0123456789ab", Kind: "deploy", Target: "staging", Config: cfg, Created: time.Now()}
	if err := Ask(r); err != nil {
		t.Fatal(err)
	}
	if _, ok := Take(cfg, r.ID); ok {
		t.Fatal("a request alone counted as approval")
	}
	if err := Approve(r, "feedfacecafe"); err != nil {
		t.Fatal(err)
	}
	if _, ok := Take(cfg+"other", r.ID); ok {
		t.Fatal("used for another project")
	}
	if a, ok := Take(cfg, r.ID); !ok || a.Plan != "feedfacecafe" {
		t.Fatal("approval lost")
	}
	if _, ok := Take(cfg, r.ID); ok {
		t.Fatal("used twice")
	}
}
