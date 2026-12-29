package project

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

// Export writes the current commit of the project to a new temporary folder.
// Uncommitted, untracked and ignored files are not in it. The caller removes
// the folder.
func Export(ctx context.Context, dir string) (folder, commit string, err error) {
	git := func(args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	}
	out, err := git("rev-parse", "--verify", "HEAD").Output()
	if err != nil {
		return "", "", errors.New("source: git needs git and a project with at least one commit")
	}
	full := strings.TrimSpace(string(out))
	short, err := git("rev-parse", "--short", full).Output()
	if err != nil {
		return "", "", fmt.Errorf("git could not read commit %s: %w", full, err)
	}
	// An export leaves submodules empty without saying so. The list is of this
	// folder only, wherever in the repository it is.
	tree, err := git("ls-tree", "-r", "-z", full).Output()
	if err != nil {
		return "", "", fmt.Errorf("git could not list commit %s: %w", full, err)
	}
	for _, entry := range strings.Split(string(tree), "\x00") {
		if info, name, _ := strings.Cut(entry, "\t"); strings.HasPrefix(info, "160000 ") {
			return "", "", fmt.Errorf("source: git cannot include git submodules, and this project has one at %q. Remove source: git to deploy the folder instead", name)
		}
	}
	folder, err = os.MkdirTemp("", "uploy-source-")
	if err != nil {
		return "", "", err
	}
	// Build tools can be confused by a folder that is reached through a link.
	if real, err := filepath.EvalSymlinks(folder); err == nil {
		folder = real
	}
	if err := export(git("archive", "--format=tar", full), folder); err != nil {
		os.RemoveAll(folder)
		return "", "", fmt.Errorf("could not export commit %s: %w", full, err)
	}
	return folder, strings.TrimSpace(string(short)), nil
}

func export(archive *exec.Cmd, folder string) error {
	var stderr bytes.Buffer
	archive.Stderr = &stderr
	stream, err := archive.StdoutPipe()
	if err != nil {
		return err
	}
	if err := archive.Start(); err != nil {
		return err
	}
	unpacked := unpack(stream, folder)
	if unpacked != nil {
		_ = archive.Process.Kill()
	} else {
		_, _ = io.Copy(io.Discard, stream) // the padding after the last file
	}
	// When git fails the archive is cut short, so its own message comes first.
	if err := archive.Wait(); err != nil && stderr.Len() > 0 {
		return errors.New(strings.TrimSpace(stderr.String()))
	} else if unpacked != nil {
		return unpacked
	} else {
		return err
	}
}

func unpack(r io.Reader, folder string) error {
	root, err := os.OpenRoot(folder) // nothing can be written outside it
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue // holds the commit, not a file
		}
		name := path.Clean(h.Name)
		if err := root.MkdirAll(path.Dir(name), 0o755); err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(name, 0o755)
		case tar.TypeSymlink:
			err = root.Symlink(h.Linkname, name)
		case tar.TypeReg:
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			var f *os.File
			if f, err = root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode); err == nil {
				_, err = io.Copy(f, tr)
				err = errors.Join(err, f.Close())
			}
		}
		if err != nil {
			return err
		}
	}
}
