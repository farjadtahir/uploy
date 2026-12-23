package transfer

// A small SFTP version 3 client that runs over the system ssh command, so keys,
// agents, host aliases and known hosts work as they do everywhere else.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

const (
	fxInit, fxVersion, fxOpen, fxClose, fxRead, fxWrite        = 1, 2, 3, 4, 5, 6
	fxRemove, fxMkdir, fxRmdir, fxStat, fxRename               = 13, 14, 15, 17, 18
	fxStatus, fxHandle, fxData, fxAttrs, fxExtended            = 101, 102, 103, 105, 200
	flagRead, flagWrite, flagCreate, flagTruncate       uint32 = 0x01, 0x02, 0x08, 0x10
	statusEOF, statusNoFile                                    = 1, 2
	chunk                                                      = 32 * 1024
)

type sftpFS struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    io.Reader
	stderr bytes.Buffer
	next   uint32
	posix  bool // the server supports rename-over-existing
}

// DialSFTP starts the sftp subsystem. args are the ssh arguments ending in the destination.
func DialSFTP(ctx context.Context, args []string) (FS, error) {
	// "-s" asks for a subsystem instead of a command.
	full := append(append([]string{"-s"}, args...), "sftp")
	f := &sftpFS{cmd: exec.CommandContext(ctx, "ssh", full...)}
	f.cmd.Stderr = &f.stderr
	var err error
	if f.in, err = f.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	if f.out, err = f.cmd.StdoutPipe(); err != nil {
		return nil, err
	}
	if err := f.cmd.Start(); err != nil {
		return nil, err
	}
	err = f.write(fxInit, binary.BigEndian.AppendUint32(nil, 3))
	var kind byte
	var body []byte
	if err == nil {
		kind, body, err = f.read()
	}
	if err != nil || kind != fxVersion || len(body) < 4 {
		f.in.Close()
		_ = f.cmd.Wait()
		msg := strings.TrimSpace(f.stderr.String())
		if msg == "" {
			msg = "the server did not start SFTP"
		}
		return nil, errors.New("could not connect: " + msg)
	}
	f.posix = bytes.Contains(body, []byte("posix-rename@openssh.com"))
	return f, nil
}

func str(b []byte, s string) []byte {
	return append(binary.BigEndian.AppendUint32(b, uint32(len(s))), s...)
}

func (f *sftpFS) write(kind byte, payload []byte) error {
	head := binary.BigEndian.AppendUint32(nil, uint32(len(payload)+1))
	_, err := f.in.Write(append(append(head, kind), payload...))
	return err
}

func (f *sftpFS) read() (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(f.out, head[:]); err != nil {
		return 0, nil, fmt.Errorf("the connection closed: %w", err)
	}
	n := binary.BigEndian.Uint32(head[:4])
	if n < 1 || n > 1<<20 {
		return 0, nil, errors.New("the server sent an invalid SFTP message")
	}
	body := make([]byte, n-1)
	_, err := io.ReadFull(f.out, body)
	return head[4], body, err
}

type status struct {
	code uint32
	text string
}

func (s *status) Error() string {
	if s.text == "" {
		return fmt.Sprintf("SFTP error %d", s.code)
	}
	return s.text
}

// call sends one request and returns the reply without its request id.
func (f *sftpFS) call(kind byte, payload []byte) (byte, []byte, error) {
	f.next++
	if err := f.write(kind, append(binary.BigEndian.AppendUint32(nil, f.next), payload...)); err != nil {
		return 0, nil, err
	}
	got, body, err := f.read()
	if err != nil {
		return 0, nil, err
	}
	if len(body) < 4 || binary.BigEndian.Uint32(body) != f.next {
		return 0, nil, errors.New("the server replied out of order")
	}
	body = body[4:]
	if got == fxStatus && len(body) >= 4 {
		s := &status{code: binary.BigEndian.Uint32(body)}
		if len(body) >= 8 {
			if n := int(binary.BigEndian.Uint32(body[4:])); n <= len(body)-8 {
				s.text = string(body[8 : 8+n])
			}
		}
		switch s.code {
		case 0:
			return got, nil, nil
		case statusNoFile:
			return got, nil, ErrNotExist
		}
		return got, nil, s
	}
	return got, body, nil
}

func (f *sftpFS) open(p string, flags uint32) (string, error) {
	req := binary.BigEndian.AppendUint32(str(nil, p), flags)
	req = binary.BigEndian.AppendUint32(req, 0) // no attributes
	kind, body, err := f.call(fxOpen, req)
	if err != nil {
		return "", err
	}
	if kind != fxHandle || len(body) < 4 {
		return "", errors.New("the server did not open the file")
	}
	return string(body[4:]), nil
}

func (f *sftpFS) closeHandle(h string) error {
	_, _, err := f.call(fxClose, str(nil, h))
	return err
}

func (f *sftpFS) Put(p string, r io.Reader) error {
	h, err := f.open(p, flagWrite|flagCreate|flagTruncate)
	if err != nil {
		return err
	}
	buf := make([]byte, chunk)
	var off uint64
	for {
		n, rerr := r.Read(buf)
		if n > 0 {
			req := binary.BigEndian.AppendUint64(str(nil, h), off)
			if _, _, err := f.call(fxWrite, str(req, string(buf[:n]))); err != nil {
				_ = f.closeHandle(h)
				return err
			}
			off += uint64(n)
		}
		if rerr == io.EOF {
			return f.closeHandle(h)
		}
		if rerr != nil {
			_ = f.closeHandle(h)
			return rerr
		}
	}
}

func (f *sftpFS) Get(p string, w io.Writer) error {
	h, err := f.open(p, flagRead)
	if err != nil {
		return err
	}
	defer f.closeHandle(h)
	var off uint64
	for {
		req := binary.BigEndian.AppendUint64(str(nil, h), off)
		kind, body, err := f.call(fxRead, binary.BigEndian.AppendUint32(req, chunk))
		var s *status
		if errors.As(err, &s) && s.code == statusEOF {
			return nil
		}
		if err != nil {
			return err
		}
		if kind != fxData || len(body) < 4 {
			return errors.New("the server did not send file data")
		}
		if _, err := w.Write(body[4:]); err != nil {
			return err
		}
		off += uint64(len(body) - 4)
	}
}

func (f *sftpFS) Rename(from, to string) error {
	if f.posix {
		_, _, err := f.call(fxExtended, str(str(str(nil, "posix-rename@openssh.com"), from), to))
		return err
	}
	_, _, err := f.call(fxRename, str(str(nil, from), to))
	if err != nil && !errors.Is(err, ErrNotExist) && f.Remove(to) == nil {
		_, _, err = f.call(fxRename, str(str(nil, from), to))
	}
	return err
}

func (f *sftpFS) Remove(p string) error {
	_, _, err := f.call(fxRemove, str(nil, p))
	return err
}

// Rmdir removes an empty folder.
func (f *sftpFS) Rmdir(p string) error {
	_, _, err := f.call(fxRmdir, str(nil, p))
	return err
}

func (f *sftpFS) Mkdir(p string) error {
	_, _, err := f.call(fxMkdir, binary.BigEndian.AppendUint32(str(nil, p), 0))
	return err
}

func (f *sftpFS) Size(p string) (int64, error) {
	kind, body, err := f.call(fxStat, str(nil, p))
	if err != nil {
		return 0, err
	}
	if kind != fxAttrs || len(body) < 12 || binary.BigEndian.Uint32(body)&1 == 0 {
		return 0, errors.New("the server did not report a file size")
	}
	return int64(binary.BigEndian.Uint64(body[4:])), nil
}

func (f *sftpFS) Close() error {
	f.in.Close()
	return f.cmd.Wait()
}
