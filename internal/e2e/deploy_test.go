//go:build !windows

// Package e2e deploys through the real ssh client to a throwaway SSH server
// that listens on this computer only.
package e2e

import (
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

type server struct {
	root   string // everything the test writes
	binary string
	env    []string
}

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func run(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
}

// start runs sshd with its own keys. The user's ssh settings are not used.
func start(t *testing.T) *server {
	if testing.Short() {
		t.Skip("needs an SSH server")
	}
	sshd := "/usr/sbin/sshd"
	ssh, err := exec.LookPath("ssh")
	if _, missing := os.Stat(sshd); missing != nil || err != nil {
		t.Skip("OpenSSH client and server are needed")
	}
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	s := &server{root: t.TempDir()}
	at := func(name string) string { return filepath.Join(s.root, name) }

	run(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", at("host"))
	run(t, "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", at("client"))
	write(t, at("authorized_keys"), read(t, at("client.pub")), 0o600)

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()

	write(t, at("sshd_config"), strings.Join([]string{
		"Port " + port,
		"ListenAddress 127.0.0.1",
		"HostKey " + at("host"),
		"AuthorizedKeysFile " + at("authorized_keys"),
		"PidFile " + at("sshd.pid"),
		"StrictModes no",
		"PasswordAuthentication no",
		"UsePAM yes",
		"Subsystem sftp internal-sftp",
	}, "\n")+"\n", 0o600)
	write(t, at("known_hosts"), "[127.0.0.1]:"+port+" "+read(t, at("host.pub")), 0o600)
	write(t, at("ssh_config"), strings.Join([]string{
		"Host testbox",
		"HostName 127.0.0.1",
		"Port " + port,
		"User " + me.Username,
		"IdentityFile " + at("client"),
		"IdentitiesOnly yes",
		"UserKnownHostsFile " + at("known_hosts"),
		"StrictHostKeyChecking yes",
	}, "\n")+"\n", 0o600)
	write(t, at("bin/ssh"), "#!/bin/sh\nexec '"+ssh+"' -F '"+at("ssh_config")+"' \"$@\"\n", 0o755)

	log, err := os.Create(at("sshd.log"))
	if err != nil {
		t.Fatal(err)
	}
	daemon := exec.Command(sshd, "-D", "-e", "-f", at("sshd_config"))
	daemon.Stderr = log
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		daemon.Process.Kill()
		daemon.Wait()
		log.Close()
	})

	var out []byte
	for i := 0; i < 20; i++ {
		time.Sleep(250 * time.Millisecond)
		out, err = exec.Command(at("bin/ssh"), "-o", "BatchMode=yes", "testbox", "true").CombinedOutput()
		if err == nil {
			break
		}
	}
	if err != nil {
		t.Fatalf("cannot log in to the test server: %v\n%s\n%s", err, out, read(t, at("sshd.log")))
	}

	s.binary = at("uploy")
	run(t, "go", "build", "-o", s.binary, "../../cmd/uploy")
	s.env = append(os.Environ(),
		"PATH="+at("bin")+string(os.PathListSeparator)+os.Getenv("PATH"),
		"HOME="+at("home"), "XDG_CONFIG_HOME="+at("home/config"), "NO_COLOR=1")
	return s
}

func (s *server) uploy(t *testing.T, project string, args ...string) string {
	t.Helper()
	cmd := exec.Command(s.binary, args...)
	cmd.Dir, cmd.Env = project, s.env
	// A shared ssh connection may stay open after uploy has finished.
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil && err != exec.ErrWaitDelay {
		t.Fatalf("uploy %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// deployAndRollBack deploys twice, then returns to the first release.
func deployAndRollBack(t *testing.T, method string, live func(root string) string) {
	s := start(t)
	project := filepath.Join(s.root, "project")
	site := filepath.Join(s.root, "site")
	if err := os.Mkdir(site, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(project, "uploy.yaml"),
		"project: e2e\nrecipe: static\ntargets:\n  staging:\n    method: "+method+
			"\n    host: testbox\n    path: "+site+"\n", 0o644)
	expect := func(name, want string) {
		t.Helper()
		if got := read(t, filepath.Join(live(site), name)); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}

	write(t, filepath.Join(project, "index.html"), "one", 0o644)
	write(t, filepath.Join(project, "old page.html"), "old", 0o644)
	write(t, filepath.Join(project, ".env"), "SECRET=1", 0o600)
	s.uploy(t, project, "check", "staging")
	s.uploy(t, project, "deploy", "staging", "--yes")
	expect("index.html", "one")
	expect("old page.html", "old")
	expect(".env", "")

	write(t, filepath.Join(project, "index.html"), "two", 0o644)
	os.Remove(filepath.Join(project, "old page.html"))
	s.uploy(t, project, "deploy", "staging", "--yes")
	expect("index.html", "two")
	expect("old page.html", "")

	s.uploy(t, project, "rollback", "staging", "--yes")
	expect("index.html", "one")
	expect("old page.html", "old")
}

func TestSFTP(t *testing.T) {
	deployAndRollBack(t, "sftp", func(site string) string { return site })
}

func TestSSH(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SSH deploys need a server with GNU mv")
	}
	deployAndRollBack(t, "ssh", func(site string) string { return filepath.Join(site, "current") })
}

// The database holds live data: neither a deploy nor a rollback may swap it,
// and a developer's local copy must never reach the server.
func TestSSHLaravelDatabase(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SSH deploys need a server with GNU mv")
	}
	s := start(t)
	project := filepath.Join(s.root, "project")
	site := filepath.Join(s.root, "site")
	write(t, filepath.Join(site, "shared", ".env"), "DB_CONNECTION=sqlite\n", 0o600)
	write(t, filepath.Join(project, "uploy.yaml"),
		"project: e2e\nrecipe: laravel\nrecipe_steps: false\ntargets:\n  staging:\n    method: ssh\n    host: testbox\n    path: "+site+"\n", 0o644)
	write(t, filepath.Join(project, "artisan"), "one", 0o644)
	write(t, filepath.Join(project, "database", "database.sqlite"), "local", 0o644)
	db := filepath.Join(site, "current", "database", "database.sqlite")
	expect := func(step, want string) {
		t.Helper()
		if got := read(t, db); got != want {
			t.Errorf("after %s the database is %q, want %q", step, got, want)
		}
	}

	s.uploy(t, project, "deploy", "staging", "--yes")
	expect("the first deploy", "")
	write(t, db, "live", 0o644)
	write(t, filepath.Join(project, "artisan"), "two", 0o644)
	s.uploy(t, project, "deploy", "staging", "--yes")
	expect("a second deploy", "live")
	write(t, db, "newer", 0o644)
	s.uploy(t, project, "rollback", "staging", "--yes")
	expect("a rollback", "newer")
}

// A site that Deployer made, taken over with a clean copy of the last commit.
func TestSSHTakeOverFromGit(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("SSH deploys need a server with GNU mv")
	}
	s := start(t)
	project, site := filepath.Join(s.root, "project"), filepath.Join(s.root, "site")
	write(t, filepath.Join(site, "releases", "144", "index.html"), "theirs", 0o644)
	if err := os.Symlink("releases/144", filepath.Join(site, "current")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(project, "uploy.yaml"), "project: e2e\nrecipe: static\nsource: git\nhooks:\n"+
		"  build: ['cp \"$UPLOY_PROJECT_DIR/ignored.txt\" built.txt']\ntargets:\n  staging:\n    host: testbox\n    path: "+site+"\n", 0o644)
	write(t, filepath.Join(project, ".gitignore"), "ignored.txt\n", 0o644)
	write(t, filepath.Join(project, "index.html"), "committed", 0o644)
	run(t, "git", "-C", project, "init", "-q")
	run(t, "git", "-C", project, "add", "-A")
	run(t, "git", "-C", project, "-c", "user.name=t", "-c", "user.email=t@t.test", "commit", "-q", "-m", "one")
	write(t, filepath.Join(project, "index.html"), "edited", 0o644)
	write(t, filepath.Join(project, "ignored.txt"), "from the build", 0o644)
	tmp := filepath.Join(s.root, "tmp")
	if err := os.Mkdir(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	s.env = append(s.env, "TMPDIR="+tmp)

	refused := exec.Command(s.binary, "deploy", "staging", "--yes")
	refused.Dir, refused.Env, refused.WaitDelay = project, s.env, 5*time.Second
	if out, err := refused.CombinedOutput(); err == nil || !strings.Contains(string(out), "--adopt") {
		t.Fatalf("%v\n%s", err, out)
	}
	s.uploy(t, project, "deploy", "staging", "--adopt", "--yes")
	for name, want := range map[string]string{"index.html": "committed", "built.txt": "from the build", "ignored.txt": ""} {
		if got := read(t, filepath.Join(site, "current", name)); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(tmp, "uploy-source-*")); len(left) != 0 {
		t.Errorf("temporary folders were left behind: %v", left)
	}
	s.uploy(t, project, "rollback", "staging", "--yes")
	if got := read(t, filepath.Join(site, "current", "index.html")); got != "theirs" {
		t.Errorf("after the rollback the site is %q", got)
	}
}
