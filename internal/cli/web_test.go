package cli

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/farjadtahir/uploy/internal/ui"
)

func TestDashboardIsLocalAndGuarded(t *testing.T) {
	file := filepath.Join(t.TempDir(), "uploy.yaml")
	body := "project: p\nrecipe: static\ntargets:\n  staging:\n    host: example.com\n    path: /var/www/p\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{a: &app{ctx: context.Background(), ui: ui.New(true), o: options{config: file}},
		token: "secret", hosts: []string{"127.0.0.1:1"}}
	for _, c := range []struct {
		method, path, host, auth string
		want                     int
	}{
		{"GET", "/", "127.0.0.1:1", "", http.StatusOK},
		{"GET", "/app.js", "127.0.0.1:1", "", http.StatusOK},
		{"GET", "/api/project", "127.0.0.1:1", "Bearer secret", http.StatusOK},
		{"GET", "/api/project", "127.0.0.1:1", "", http.StatusUnauthorized},
		{"GET", "/api/project", "127.0.0.1:1", "Bearer wrong", http.StatusUnauthorized},
		{"GET", "/api/project", "evil.example:1", "Bearer secret", http.StatusForbidden},
		{"POST", "/api/project", "127.0.0.1:1", "Bearer secret", http.StatusMethodNotAllowed},
		{"GET", "/uploy.yaml", "127.0.0.1:1", "Bearer secret", http.StatusNotFound},
	} {
		r := httptest.NewRequest(c.method, "http://"+c.host+c.path, nil)
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		w := httptest.NewRecorder()
		d.handler().ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%s %s (%s %q) answered %d, want %d", c.method, c.path, c.host, c.auth, w.Code, c.want)
		}
	}
}
