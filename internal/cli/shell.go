package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/guard"
	"github.com/farjadtahir/uploy/internal/remote"
	"github.com/farjadtahir/uploy/internal/ui"
)

// enter goes to the live release, or to the target folder before the first deploy.
func enter(path string) string {
	return "cd " + remote.Quote(path+"/current") + " 2>/dev/null || cd " + remote.Quote(path) + " || exit 1\n"
}

// shellServers opens the target for a command that needs a shell, and picks the
// servers named by --host, or all of them.
func (a *app) shellServers(command string) (*deploy.Session, []*deploy.Session, error) {
	_, s, err := a.session(command)
	if err != nil {
		return nil, nil, err
	}
	if s.Target.FilesOnly() {
		return nil, nil, fail("Only targets that use ssh have a shell.", "%s uses %s, which cannot run commands", s.Name, s.Target.Method)
	}
	all := s.Servers()
	if a.o.host == "" {
		return s, all, nil
	}
	var names []string
	for _, n := range all {
		if n.Target.Host == a.o.host || n.Target.Address() == a.o.host {
			return s, []*deploy.Session{n}, nil
		}
		names = append(names, n.Target.Address())
	}
	return nil, nil, fail("Servers of this target: "+strings.Join(names, ", "), "%s has no server called %q", s.Name, a.o.host)
}

// protect asks before touching a protected target. Others need no question,
// because the person has just typed what they want.
func (a *app) protect(s *deploy.Session, action string) error {
	if !s.Target.NeedsTypedApproval() {
		return nil
	}
	return a.approve(s, action, "")
}

func (a *app) sshCmd() error {
	s, servers, err := a.shellServers("ssh")
	if err != nil {
		return err
	}
	if err := a.protect(s, "open a shell"); err != nil {
		return err
	}
	n := servers[0]
	if len(servers) > 1 {
		a.ui.Info(a.ui.Dim("Connecting to " + n.Target.Address() + "; pick another with --host"))
	}
	a.record("ssh", s.Name, n.Target.Address(), "opened")
	cmd := exec.CommandContext(a.ctx, "ssh", append(n.Server.ShellArgs(), "sh -c "+remote.Quote(enter(n.Target.Path)+`exec "${SHELL:-sh}" -l`))...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() != 255 {
			return nil // the shell's own last status is not a failure of UpLoy
		}
		return fail("Check the connection with: uploy check "+s.Name, "could not open a shell on %s", n.Target.Address())
	}
	return nil
}

// commandLine turns the words after the target into one shell command. A single
// word is taken as written, so that pipes and && work when quoted.
func commandLine(words []string) string {
	if len(words) == 1 {
		return words[0]
	}
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = remote.Quote(w)
	}
	return strings.Join(quoted, " ")
}

func (a *app) runCmd() error {
	if len(a.args) < 2 {
		return fail(`For example: uploy run staging -- php artisan about`, "say which target and which command")
	}
	line := commandLine(a.args[1:])
	a.args = a.args[:1]
	s, servers, err := a.shellServers("run")
	if err != nil {
		return err
	}
	u := a.ui
	if a.o.dryRun {
		for _, n := range servers {
			u.Info(u.Dim("Would run on "+n.Target.Address()+": ") + ui.Clean(line))
		}
		return nil
	}
	if err := a.protect(s, "run the command"); err != nil {
		return err
	}
	failed := 0
	for _, n := range servers {
		if len(servers) > 1 {
			fmt.Fprintln(os.Stderr, "── "+n.Target.Address())
		}
		cmd := exec.CommandContext(a.ctx, "ssh", append(n.Server.Args(), "sh -c "+remote.Quote(enter(n.Target.Path)+line))...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		result := "ok"
		if err := cmd.Run(); err != nil {
			failed++
			result = "failed: " + err.Error()
		}
		a.record("run", s.Name, guard.Redact(n.Target.Address()+": "+line), result)
	}
	if failed > 0 {
		return fail("", "the command failed on %s", ui.Plural(failed, "server"))
	}
	return nil
}
