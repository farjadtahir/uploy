// Package remote runs commands on a server through the system OpenSSH client,
// so existing keys, agents, keychains, host aliases and known hosts all apply.
package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Server is an SSH destination.
type Server struct {
	Host, User, IdentityFile string
	Port                     int
}

// Quote makes s safe as a single POSIX shell word.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Args returns the ssh options and destination, for starting a subsystem.
func (s Server) Args() []string {
	// Host key checking is left at the user's OpenSSH settings and is never disabled.
	args := []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "-o", "ServerAliveInterval=15"}
	if dir := controlDir(); dir != "" {
		args = append(args, "-o", "ControlMaster=auto", "-o", "ControlPath="+dir+"/%C", "-o", "ControlPersist=30")
	}
	if s.Port != 0 {
		args = append(args, "-p", strconv.Itoa(s.Port))
	}
	if s.IdentityFile != "" {
		args = append(args, "-i", s.IdentityFile)
	}
	dest := s.Host
	if s.User != "" {
		dest = s.User + "@" + s.Host
	}
	return append(args, "--", dest)
}

// ShellArgs is Args for a person at a terminal, who may be asked for a key's
// passphrase.
func (s Server) ShellArgs() []string {
	args := []string{"-t"}
	all := s.Args()
	for i := 0; i < len(all); i++ {
		if all[i] == "-o" && i+1 < len(all) && all[i+1] == "BatchMode=yes" {
			i++
			continue
		}
		args = append(args, all[i])
	}
	return args
}

// controlDir is a private folder for the shared connection socket.
func controlDir() string {
	if runtime.GOOS == "windows" {
		return "" // OpenSSH for Windows cannot share a connection
	}
	dir := fmt.Sprintf("/tmp/uploy-ssh-%d", os.Getuid())
	if err := os.Mkdir(dir, 0o700); err != nil && !os.IsExist(err) {
		return ""
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 || !ownedByUs(info) {
		return ""
	}
	return dir
}

// Error is a failed remote command.
type Error struct {
	Code   int
	Stderr string
}

func (e *Error) Error() string {
	msg := strings.TrimSpace(e.Stderr)
	if msg == "" {
		msg = fmt.Sprintf("the command on the server exited with code %d", e.Code)
	}
	return msg
}

// Connection reports whether ssh itself failed, not the command.
func (e *Error) Connection() bool { return e.Code == 255 }

// Run executes a POSIX shell script on the server and returns its output.
func (s Server) Run(ctx context.Context, script string, stdin io.Reader) (string, error) {
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, "ssh", append(s.Args(), "sh -c "+Quote(script))...)
	cmd.Stdin = stdin
	cmd.Stdout = &limited{buf: &out, max: 64 << 20}
	cmd.Stderr = &limited{buf: &errb, max: 64 << 10}
	// A shared connection left open by ssh must not keep us waiting.
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if ctx.Err() != nil {
		return out.String(), ctx.Err()
	}
	if exit, ok := err.(*exec.ExitError); ok {
		msg := errb.String()
		if strings.TrimSpace(msg) == "" {
			msg = tail(out.String(), 15)
		}
		return out.String(), &Error{Code: exit.ExitCode(), Stderr: msg}
	}
	return out.String(), err
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}

type limited struct {
	buf *bytes.Buffer
	max int
}

func (l *limited) Write(p []byte) (int, error) {
	if room := l.max - l.buf.Len(); room > 0 {
		l.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}
