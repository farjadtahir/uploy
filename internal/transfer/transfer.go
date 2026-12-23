// Package transfer moves files on hosts where UpLoy cannot run commands.
package transfer

import (
	"errors"
	"io"
)

// ErrNotExist is returned when a remote file is missing.
var ErrNotExist = errors.New("file does not exist on the server")

// FS is the small set of file operations a host must offer.
type FS interface {
	Put(path string, r io.Reader) error
	Get(path string, w io.Writer) error
	// Rename replaces to if it already exists.
	Rename(from, to string) error
	Remove(path string) error
	Mkdir(path string) error
	Size(path string) (int64, error)
	Close() error
}
