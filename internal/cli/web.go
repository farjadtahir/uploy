package cli

// A local, view only dashboard. It listens on this computer alone, every data
// request needs the key printed in the terminal, and no request can change a
// server or a file.

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/guard"
)

//go:embed web/index.html web/app.js web/app.css
var webFiles embed.FS

type dashboard struct {
	a     *app
	token string
	hosts []string // the only Host headers accepted
	mu    sync.Mutex
}

func (a *app) uiCmd() error {
	if _, err := a.load(); err != nil {
		return err
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(a.o.port))
	if err != nil {
		return err
	}
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	d := &dashboard{a: a, token: hex.EncodeToString(secret), hosts: []string{"127.0.0.1:" + port, "localhost:" + port}}
	// The key sits after #, which a browser never sends to a server or a log.
	address := "http://127.0.0.1:" + port + "/#" + d.token

	u := a.ui
	u.Header("dashboard", "view only")
	u.Println("  " + u.Accent(address))
	u.Println()
	u.Println("  " + u.Dim("Open this address on this computer. Press Ctrl+C to stop."))
	u.Println()
	if !a.o.noOpen && u.TTY {
		openBrowser(address)
	}
	// From here the terminal UI is silent and nothing may ask a question.
	u.Quiet, u.TTY, u.Out = true, false, io.Discard
	a.o.noBuild = true

	server := &http.Server{Handler: d.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-a.ctx.Done()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	if err := server.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func openBrowser(address string) {
	name, args := "xdg-open", []string{address}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", address}
	}
	if cmd := exec.Command(name, args...); cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}

func (d *dashboard) handler() http.Handler {
	mux := http.NewServeMux()
	static := func(route, file, kind string) {
		mux.HandleFunc("GET "+route, func(w http.ResponseWriter, _ *http.Request) {
			data, _ := webFiles.ReadFile("web/" + file)
			w.Header().Set("Content-Type", kind+"; charset=utf-8")
			_, _ = w.Write(data)
		})
	}
	static("/{$}", "index.html", "text/html")
	static("/app.js", "app.js", "text/javascript")
	static("/app.css", "app.css", "text/css")

	data := func(route string, run func(target string) (any, error)) {
		mux.HandleFunc("GET /api/"+route, func(w http.ResponseWriter, r *http.Request) {
			given := []byte(r.Header.Get("Authorization"))
			if subtle.ConstantTimeCompare(given, []byte("Bearer "+d.token)) != 1 {
				http.Error(w, "open the address shown in the terminal", http.StatusUnauthorized)
				return
			}
			d.mu.Lock()
			defer d.mu.Unlock()
			v, err := run(r.URL.Query().Get("target"))
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				message, next := explain(err, d.a)
				w.WriteHeader(http.StatusBadGateway)
				v = map[string]string{"error": guard.Redact(message), "next": next}
			}
			_ = json.NewEncoder(w).Encode(v)
		})
	}
	data("project", d.project)
	data("releases", d.releases)
	data("plan", d.plan)
	data("log", d.log)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A web page elsewhere could point its own name at this computer.
		if !slices.Contains(d.hosts, r.Host) {
			http.Error(w, "unknown host", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func (d *dashboard) project(string) (any, error) {
	c, err := d.a.load()
	if err != nil {
		return nil, err
	}
	targets := []map[string]any{}
	for _, name := range c.TargetNames() {
		t := c.Targets[name]
		method := t.Method
		if method == "" {
			method = "ssh"
		}
		targets = append(targets, map[string]any{"name": name, "method": method, "server": t.Label(),
			"path": t.Path, "protected": t.NeedsTypedApproval()})
	}
	return map[string]any{"project": c.Project, "recipe": c.Recipe, "version": Version,
		"builds": slices.ContainsFunc(c.TargetNames(), func(n string) bool { return len(c.HooksFor(c.Targets[n]).Build) > 0 }), "targets": targets}, nil
}

// open reads the config again each time, so the page follows edits.
func (d *dashboard) open(target string) (*config.Config, *deploy.Session, error) {
	c, err := d.a.load()
	if err != nil {
		return nil, nil, err
	}
	d.a.args = []string{target}
	s, err := d.a.newSession(c, target)
	if err != nil {
		return nil, nil, err
	}
	return c, s, s.Authenticate()
}

func (d *dashboard) releases(target string) (any, error) {
	_, s, err := d.open(target)
	if err != nil {
		return nil, err
	}
	st, err := s.State(d.a.ctx)
	if err != nil {
		return nil, err
	}
	return map[string]any{"releases": append([]deploy.Release{}, st.Releases...)}, nil
}

func (d *dashboard) plan(target string) (any, error) {
	c, s, err := d.open(target)
	if err != nil {
		return nil, err
	}
	p, err := d.a.makePlan(c, s)
	p.Discard() // only its description is shown
	return p, err
}

func (d *dashboard) log(string) (any, error) {
	entries, err := guard.Entries(30)
	if err != nil {
		return nil, err
	}
	slices.Reverse(entries)
	return map[string]any{"entries": append([]guard.Entry{}, entries...)}, nil
}
