package deploy

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/farjadtahir/uploy/internal/transfer"
)

// probe tries, with throwaway files, every behaviour a deploy depends on. A
// server that acts differently is found before the site is touched.
func (s *Session) probe(fs transfer.FS) error {
	dir := s.stateDir("selftest")
	a, b, hidden := dir+"/a", dir+"/b", dir+"/.hidden"
	moved := s.stateDir("staging", "selftest")
	every := make([]byte, 0, 1024)
	for i := range 256 {
		every = append(every, byte(i))
	}
	every = append(every, "\r\n\n é ü ✓ <?php ?>\x00"...)
	rmdir := func() error { return s.rmdir(fs, dir) }
	clean := func() {
		for _, p := range []string{a, b, hidden, moved} {
			_ = fs.Remove(p)
		}
		_ = rmdir()
	}
	clean()
	defer clean()

	same := func(p string, want []byte) error {
		var got bytes.Buffer
		if err := fs.Get(p, &got); err != nil {
			return err
		}
		if !bytes.Equal(got.Bytes(), want) {
			return errors.New("a file read back differently from what was sent")
		}
		if n, err := fs.Size(p); err != nil || n != int64(len(want)) {
			return fmt.Errorf("the size of a file is reported wrongly (%d, %v)", n, err)
		}
		return nil
	}
	gone := func(p string) error {
		if _, err := fs.Size(p); !errors.Is(err, transfer.ErrNotExist) {
			return fmt.Errorf("a file that should be gone is still reported (%v)", err)
		}
		return nil
	}
	steps := []struct {
		what string
		run  func() error
	}{
		{"make a folder", func() error { return fs.Mkdir(dir) }},
		{"refuse to make a folder twice", func() error {
			if fs.Mkdir(dir) == nil {
				return errors.New("it did not refuse, so two people could deploy at once")
			}
			return nil
		}},
		{"upload a binary file", func() error { return fs.Put(a, bytes.NewReader(every)) }},
		{"read it back unchanged", func() error { return same(a, every) }},
		{"replace a file by uploading", func() error {
			if err := fs.Put(a, bytes.NewReader(every[:100])); err != nil {
				return err
			}
			return same(a, every[:100])
		}},
		{"replace a file by renaming", func() error {
			if err := fs.Put(b, bytes.NewReader(every)); err != nil {
				return err
			}
			if err := fs.Rename(b, a); err != nil {
				return err
			}
			if err := gone(b); err != nil {
				return err
			}
			return same(a, every)
		}},
		{"move a file between folders", func() error {
			if err := fs.Rename(a, moved); err != nil {
				return err
			}
			if err := gone(a); err != nil {
				return err
			}
			return same(moved, every)
		}},
		{"list hidden files", func() error {
			if err := fs.Put(hidden, bytes.NewReader(every)); err != nil {
				return err
			}
			return same(hidden, every)
		}},
		{"delete files and folders", func() error {
			for _, p := range []string{hidden, moved} {
				if err := fs.Remove(p); err != nil {
					return err
				}
				if err := gone(p); err != nil {
					return err
				}
			}
			if err := rmdir(); err != nil {
				return err
			}
			return fs.Mkdir(dir)
		}},
	}
	for _, step := range steps {
		if err := step.run(); err != nil {
			return fmt.Errorf("this server did not pass the self test, so nothing was changed. It could not %s: %w", step.what, err)
		}
	}
	return nil
}
