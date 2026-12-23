package deploy

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/project"
	"github.com/farjadtahir/uploy/internal/transfer"
)

// folder stands in for a server, so the deploy rules can be tested anywhere.
type folder struct {
	root string
	fail map[string]bool // renames onto these paths fail
}

func (f folder) at(p string) string { return filepath.Join(f.root, filepath.FromSlash(p)) }

func missing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return transfer.ErrNotExist
	}
	return err
}

func (f folder) Put(p string, r io.Reader) error {
	out, err := os.Create(f.at(p))
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, r)
	return err
}

func (f folder) Get(p string, w io.Writer) error {
	in, err := os.Open(f.at(p))
	if err != nil {
		return missing(err)
	}
	defer in.Close()
	_, err = io.Copy(w, in)
	return err
}

func (f folder) Rename(from, to string) error {
	if f.fail[to] {
		return errors.New("the connection dropped")
	}
	return missing(os.Rename(f.at(from), f.at(to)))
}

func (f folder) Remove(p string) error { return missing(os.Remove(f.at(p))) }
func (f folder) Rmdir(p string) error  { return os.Remove(f.at(p)) }
func (f folder) Mkdir(p string) error  { return os.Mkdir(f.at(p), 0o755) }
func (f folder) Close() error          { return nil }

func (f folder) Size(p string) (int64, error) {
	i, err := os.Stat(f.at(p))
	if err != nil {
		return 0, missing(err)
	}
	return i.Size(), nil
}

type quiet struct{}

func (quiet) Begin(string)          {}
func (quiet) Progress(int64, int64) {}
func (quiet) End(string)            {}
func (quiet) Fail()                 {}

type site struct {
	t       *testing.T
	local   string
	server  folder
	session *Session
}

func newSite(t *testing.T) *site {
	c := &config.Config{Project: "p", Recipe: "static", Targets: map[string]*config.Target{
		"live": {Method: "sftp", Host: "example.com", Path: "/site"},
	}}
	s := &site{t: t, local: t.TempDir(), server: folder{root: t.TempDir(), fail: map[string]bool{}}}
	os.Mkdir(filepath.Join(s.server.root, "site"), 0o755)
	session, err := NewSession(c, "live")
	if err != nil {
		t.Fatal(err)
	}
	session.dial = func(context.Context) (transfer.FS, error) { return s.server, nil }
	s.session = session
	return s
}

func (s *site) write(name, body string) {
	if err := os.WriteFile(filepath.Join(s.local, name), []byte(body), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

// read returns a file on the server, or "" when it is not there.
func (s *site) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(s.server.root, "site", name))
	return string(data)
}

func (s *site) deploy() (string, error) {
	ctx := context.Background()
	local, err := Scan(s.session.Effective(), s.local)
	if err != nil {
		s.t.Fatal(err)
	}
	state, err := s.session.State(ctx)
	if err != nil {
		s.t.Fatal(err)
	}
	unlock, err := s.session.Lock(ctx)
	if err != nil {
		return "", err
	}
	defer unlock()
	return s.session.Apply(ctx, s.session.NewPlan(s.local, local, state), quiet{})
}

func (s *site) mustDeploy() string {
	id, err := s.deploy()
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *site) expect(name, want string) {
	s.t.Helper()
	if got := s.read(name); got != want {
		s.t.Errorf("%s is %q, want %q", name, got, want)
	}
}

func TestFileDeployAndRollback(t *testing.T) {
	s := newSite(t)
	s.write("a", "1")
	s.write("gone", "old")
	first := s.mustDeploy()
	s.write("a", "2")
	s.write("b", "new")
	os.Remove(filepath.Join(s.local, "gone"))
	s.mustDeploy()
	s.expect("a", "2")
	s.expect("b", "new")
	s.expect("gone", "")
	if err := s.session.Rollback(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	s.expect("a", "1")
	s.expect("b", "")
	s.expect("gone", "old")
}

func TestStoppedDeployCanBeRepaired(t *testing.T) {
	s := newSite(t)
	s.write("a", "1")
	s.write("z", "1")
	live := s.mustDeploy()
	s.write("a", "2")
	s.write("z", "2")
	s.server.fail["/site/z"] = true
	if _, err := s.deploy(); err == nil {
		t.Fatal("the deploy should have stopped")
	}
	s.expect("a", "2") // half way
	s.server.fail["/site/z"] = false
	state, err := s.session.State(context.Background())
	if err != nil || !state.Partial || state.Current != live {
		t.Fatalf("state %+v, %v", state, err)
	}
	if err := s.session.Rollback(context.Background(), live); err != nil {
		t.Fatal(err)
	}
	s.expect("a", "1")
	s.expect("z", "1")
	s.mustDeploy()
	s.expect("a", "2")
	s.expect("z", "2")
}

func TestLockBlocksASecondDeploy(t *testing.T) {
	s := newSite(t)
	s.write("a", "1")
	s.mustDeploy()
	unlock, err := s.session.Lock(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	var locked *LockedError
	if _, err := s.deploy(); !errors.As(err, &locked) {
		t.Fatalf("got %v", err)
	}
}

func TestRiskyNamesAreRefusedOverFTP(t *testing.T) {
	for method, refused := range map[string]bool{"ftp": true, "ftps": true, "sftp": false} {
		s := &Session{Target: &config.Target{Method: method}}
		for _, name := range []string{`a\b.txt`, "trail.txt ", "folder /a.txt"} {
			err := s.CheckNames(project.Manifest{name: {}})
			if (err != nil) != refused {
				t.Errorf("%s %q: %v", method, name, err)
			}
		}
		if err := s.CheckNames(project.Manifest{" lead.txt": {}, "a b.txt": {}}); err != nil {
			t.Error(err)
		}
	}
}
