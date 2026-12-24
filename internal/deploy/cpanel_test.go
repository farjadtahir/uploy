package deploy

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/project"
	"github.com/farjadtahir/uploy/internal/transfer"
)

// fakeCPanel answers the calls UpLoy makes, following cPanel's documentation.
// It is a stand-in: passing here does not prove that a real server agrees.
type fakeCPanel struct {
	root          string
	noOverwrite   bool // rename refuses to replace a file
	ignoreCharset bool // binary content comes back re-encoded
	failLists     bool // folders cannot be listed
}

func (f *fakeCPanel) at(p string) string { return filepath.Join(f.root, filepath.FromSlash(p)) }

func (f *fakeCPanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "cpanel me:good-token" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	uapi := func(data any, err error) {
		reply := map[string]any{"status": 1, "data": data}
		if err != nil {
			reply = map[string]any{"status": 0, "errors": []string{err.Error()}}
		}
		_ = json.NewEncoder(w).Encode(reply)
	}
	q := r.URL.Query()
	switch r.URL.Path {
	case "/execute/Fileman/list_files":
		entries, err := os.ReadDir(f.at(q.Get("dir")))
		if f.failLists && strings.Contains(q.Get("dir"), ".uploy") {
			uapi(nil, io.ErrUnexpectedEOF)
			return
		}
		rows := []map[string]any{}
		for _, e := range entries {
			info, _ := e.Info()
			kind := "file"
			if e.IsDir() {
				kind = "dir"
			}
			if q.Get("show_hidden") == "1" || !strings.HasPrefix(e.Name(), ".") {
				rows = append(rows, map[string]any{"file": e.Name(), "type": kind, "size": strconv.FormatInt(info.Size(), 10)})
			}
		}
		uapi(rows, err)
	case "/execute/Fileman/upload_files":
		file, head, err := r.FormFile("file-1")
		if err == nil {
			var data []byte
			data, _ = io.ReadAll(file)
			err = os.WriteFile(f.at(q.Get("dir")+"/"+head.Filename), data, 0o644)
		}
		uapi(map[string]any{"succeeded": 1, "failed": 0}, err)
	case "/execute/Fileman/get_file_content":
		data, err := os.ReadFile(f.at(q.Get("dir") + "/" + q.Get("file")))
		content := string(data)
		if q.Get("from_charset") == "ISO-8859-1" && !f.ignoreCharset {
			runes := make([]rune, len(data))
			for i, b := range data {
				runes[i] = rune(b)
			}
			content = string(runes)
		}
		uapi(map[string]any{"content": content}, err)
	case "/json-api/cpanel":
		_ = r.ParseForm()
		var err error
		switch r.Form.Get("cpanel_jsonapi_func") {
		case "mkdir":
			err = os.Mkdir(f.at(r.Form.Get("path")+"/"+r.Form.Get("name")), 0o755)
		case "fileop":
			from, to := f.at(r.Form.Get("sourcefiles")), f.at(r.Form.Get("destfiles"))
			switch r.Form.Get("op") {
			case "unlink":
				err = os.Remove(from)
			case "rename":
				if _, serr := os.Stat(to); serr == nil && f.noOverwrite {
					err = os.ErrExist
				} else {
					err = os.Rename(from, to)
				}
			}
		}
		result := map[string]any{"result": 1}
		if err != nil {
			result = map[string]any{"result": 0, "err": err.Error()}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"cpanelresult": map[string]any{
			"data": []any{result}, "event": map[string]any{"result": 1}}})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func cpanelSite(t *testing.T, f *fakeCPanel, token string) (*Session, string, func() (transfer.FS, error)) {
	f.root = t.TempDir()
	if err := os.MkdirAll(f.at("/home/me/public_html"), 0o755); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(f)
	t.Cleanup(server.Close)
	host, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	c := &config.Config{Project: "p", Recipe: "static", Targets: map[string]*config.Target{
		"live": {Method: "cpanel", Host: host, Port: n, User: "me", Path: "/home/me/public_html"},
	}}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	session, err := NewSession(c, "live")
	if err != nil {
		t.Fatal(err)
	}
	dial := func() (transfer.FS, error) {
		return transfer.DialCPanel(context.Background(), transfer.CPanelOptions{
			Host: host, Port: n, User: "me", Token: token, Client: server.Client()})
	}
	session.dial = func(context.Context) (transfer.FS, error) { return dial() }
	return session, f.at("/home/me/public_html"), dial
}

func TestCPanelDeployAndRollback(t *testing.T) {
	for _, noOverwrite := range []bool{false, true} {
		t.Run("noOverwrite="+strconv.FormatBool(noOverwrite), func(t *testing.T) {
			s, live, _ := cpanelSite(t, &fakeCPanel{noOverwrite: noOverwrite}, "good-token")
			local := t.TempDir()
			write := func(name, content string) {
				p := filepath.Join(local, name)
				_ = os.MkdirAll(filepath.Dir(p), 0o755)
				if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			read := func(name string) string {
				b, _ := os.ReadFile(filepath.Join(live, name))
				return string(b)
			}
			deploy := func() string {
				ctx := context.Background()
				files, err := Scan(s.Effective(), local)
				if err != nil {
					t.Fatal(err)
				}
				state, err := s.State(ctx)
				if err != nil {
					t.Fatal(err)
				}
				p := s.NewPlan(local, files, state)
				unlock, err := s.Lock(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer unlock()
				id, err := s.Apply(ctx, p, quiet{})
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			binary := "\x89PNG\r\n\x1a\n\x00\xff\xfe"
			write("index.html", "one")
			write("img/logo.png", binary)
			write(".htaccess", "Options -Indexes\n")
			first := deploy()
			write("index.html", "two two")
			write("img/logo.png", binary+"changed")
			write("new.html", "new")
			deploy()
			if read("index.html") != "two two" || read("new.html") != "new" || read(".htaccess") == "" {
				t.Fatal("the second deploy did not arrive")
			}
			ctx := context.Background()
			unlock, err := s.Lock(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer unlock()
			if _, err := s.Lock(ctx); err == nil {
				t.Fatal("two deploys could run at once")
			}
			if err := s.Rollback(ctx, first); err != nil {
				t.Fatal(err)
			}
			if read("index.html") != "one" || read("img/logo.png") != binary || read("new.html") != "" {
				t.Fatalf("rollback left %q %q %q", read("index.html"), read("img/logo.png"), read("new.html"))
			}
		})
	}
}

// A server that behaves differently must be found before the site is touched.
func TestCPanelSelfTestStopsTheDeploy(t *testing.T) {
	for name, f := range map[string]*fakeCPanel{
		"re-encodes files": {ignoreCharset: true},
		"cannot list":      {failLists: true},
	} {
		t.Run(name, func(t *testing.T) {
			s, live, _ := cpanelSite(t, f, "good-token")
			_, err := s.Lock(context.Background())
			if err == nil || !strings.Contains(err.Error(), "self test") {
				t.Fatalf("got %v", err)
			}
			entries, _ := os.ReadDir(live)
			for _, e := range entries {
				if e.Name() != ".uploy" {
					t.Fatalf("the site was touched: %s", e.Name())
				}
			}
		})
	}
}

func TestCPanelRefusals(t *testing.T) {
	_, _, dial := cpanelSite(t, &fakeCPanel{}, "wrong-token")
	if _, err := dial(); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("got %v", err)
	}
	s, _, _ := cpanelSite(t, &fakeCPanel{}, "good-token")
	if err := s.CheckNames(project.Manifest{"a,b.txt": {}}); err == nil {
		t.Fatal("a comma would name two files")
	}
}
