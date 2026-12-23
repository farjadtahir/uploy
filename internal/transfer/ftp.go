package transfer

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

const idle = 60 * time.Second

// FTPOptions configures an FTP or FTPS connection.
type FTPOptions struct {
	Host, User, Password string
	Port                 int
	TLS                  bool        // explicit FTPS (AUTH TLS)
	TLSConfig            *tls.Config // only tests replace the system roots
}

type ftpFS struct {
	text *textproto.Conn
	conn net.Conn
	ip   string
	tls  *tls.Config
}

// deadline fails a connection that stops moving data.
type deadline struct{ net.Conn }

func (d deadline) Read(b []byte) (int, error) {
	_ = d.SetReadDeadline(time.Now().Add(idle))
	return d.Conn.Read(b)
}

func (d deadline) Write(b []byte) (int, error) {
	_ = d.SetWriteDeadline(time.Now().Add(idle))
	return d.Conn.Write(b)
}

// DialFTP connects and logs in.
func DialFTP(ctx context.Context, o FTPOptions) (FS, error) {
	if o.Port == 0 {
		o.Port = 21
	}
	if strings.ContainsAny(o.User+o.Password, "\r\n\x00") {
		return nil, errors.New("the user name or password contains a line break")
	}
	raw, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(o.Host, strconv.Itoa(o.Port)))
	if err != nil {
		return nil, fmt.Errorf("could not connect: %w", err)
	}
	context.AfterFunc(ctx, func() { raw.Close() })
	ip, _, _ := net.SplitHostPort(raw.RemoteAddr().String())
	f := &ftpFS{conn: deadline{raw}, ip: ip}
	f.text = textproto.NewConn(f.conn)
	fail := func(err error) (FS, error) {
		raw.Close()
		return nil, err
	}
	if _, _, err := f.text.ReadResponse(220); err != nil {
		return fail(fmt.Errorf("the server did not greet like an FTP server: %w", err))
	}
	if o.TLS {
		if _, err := f.cmd(234, "AUTH TLS"); err != nil {
			return fail(fmt.Errorf("the server does not offer FTPS: %w", err))
		}
		cfg := &tls.Config{}
		if o.TLSConfig != nil {
			cfg = o.TLSConfig.Clone()
		}
		cfg.ServerName, cfg.MinVersion = o.Host, tls.VersionTLS12
		// Many servers require the data connection to resume the control session.
		cfg.ClientSessionCache = tls.NewLRUClientSessionCache(4)
		f.tls = cfg
		secure := tls.Client(f.conn, cfg)
		if err := secure.HandshakeContext(ctx); err != nil {
			return fail(fmt.Errorf("the server certificate was not accepted: %w", err))
		}
		f.conn, f.text = secure, textproto.NewConn(secure)
	}
	code, _, err := f.send("USER " + o.User)
	if err == nil && code == 331 {
		code, _, err = f.send("PASS " + o.Password)
	}
	if err != nil || code != 230 {
		return fail(errors.New("login failed: check the user name and password"))
	}
	if o.TLS {
		if _, err := f.cmd(200, "PBSZ 0"); err != nil {
			return fail(err)
		}
		if _, err := f.cmd(200, "PROT P"); err != nil {
			return fail(fmt.Errorf("the server will not encrypt file transfers: %w", err))
		}
	}
	if _, err := f.cmd(200, "TYPE I"); err != nil {
		return fail(err)
	}
	return f, nil
}

func (f *ftpFS) send(line string) (int, string, error) {
	if strings.ContainsAny(line, "\r\n\x00") {
		return 0, "", errors.New("a file name contains a line break")
	}
	if err := f.text.PrintfLine("%s", line); err != nil {
		return 0, "", err
	}
	return f.text.ReadResponse(0)
}

func (f *ftpFS) cmd(want int, line string) (string, error) {
	code, msg, err := f.send(line)
	if err != nil {
		return "", err
	}
	if code != want {
		return "", &textproto.Error{Code: code, Msg: msg}
	}
	return msg, nil
}

// data opens a passive connection to the same address as the control one.
func (f *ftpFS) data() (net.Conn, error) {
	var port int
	if msg, err := f.cmd(229, "EPSV"); err == nil {
		parts := strings.Split(msg, "|")
		if len(parts) > 3 {
			port, _ = strconv.Atoi(parts[3])
		}
	} else {
		msg, err := f.cmd(227, "PASV")
		if err != nil {
			return nil, err
		}
		n := strings.Split(strings.Trim(msg[strings.Index(msg, "(")+1:], ")."), ",")
		if len(n) == 6 {
			hi, _ := strconv.Atoi(n[4])
			lo, _ := strconv.Atoi(n[5])
			port = hi<<8 | lo
		}
	}
	if port <= 0 || port > 65535 {
		return nil, errors.New("the server did not offer a data port")
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort(f.ip, strconv.Itoa(port)), 15*time.Second)
	if err != nil {
		return nil, err
	}
	return deadline{c}, nil
}

func (f *ftpFS) transfer(line string, move func(net.Conn) error) error {
	c, err := f.data()
	if err != nil {
		return err
	}
	defer func() { c.Close() }()
	code, msg, err := f.send(line)
	if err != nil {
		return err
	}
	if code == 550 {
		return ErrNotExist
	}
	if code != 125 && code != 150 {
		return fmt.Errorf("%s: %d %s", line, code, msg)
	}
	if f.tls != nil {
		secure := tls.Client(c, f.tls)
		if err := secure.Handshake(); err != nil {
			return err
		}
		c = secure
	}
	moveErr := move(c)
	if secure, ok := c.(*tls.Conn); ok && strings.HasPrefix(line, "STOR ") && moveErr == nil {
		finishUpload(secure)
	}
	closeErr := c.Close()
	// The final reply says whether the server kept the file.
	if _, _, err := f.text.ReadResponse(2); err != nil {
		return err
	}
	if moveErr != nil {
		return moveErr
	}
	if _, secure := c.(*tls.Conn); secure {
		return nil // the server's reply above already confirmed the transfer
	}
	return closeErr
}

// finishUpload says that nothing more is coming and waits for the server to
// close. Closing at once, with anything from the server still unread, resets the
// connection and can throw away the end of the file.
func finishUpload(c *tls.Conn) {
	_ = c.CloseWrite()
	raw := c.NetConn()
	if d, ok := raw.(deadline); ok {
		raw = d.Conn
	}
	if tcp, ok := raw.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
		_ = tcp.SetReadDeadline(time.Now().Add(idle))
		_, _ = io.Copy(io.Discard, tcp)
	}
}

func (f *ftpFS) Put(p string, r io.Reader) error {
	var sent int64
	err := f.transfer("STOR "+p, func(c net.Conn) error {
		n, err := io.Copy(c, r)
		sent = n
		return err
	})
	if err != nil {
		return err
	}
	// Never trust the success reply alone. SIZE is optional in the FTP
	// standard, so a server without it cannot be checked this way.
	kept, err := f.Size(p)
	var e *textproto.Error
	if errors.As(err, &e) && (e.Code == 500 || e.Code == 502 || e.Code == 504) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not check the upload of %s: %w", p, err)
	}
	if kept != sent {
		return fmt.Errorf("upload of %s is incomplete: the server kept %d of %d bytes", p, kept, sent)
	}
	return nil
}

func (f *ftpFS) Get(p string, w io.Writer) error {
	return f.transfer("RETR "+p, func(c net.Conn) error {
		_, err := io.Copy(w, c)
		return err
	})
}

func (f *ftpFS) Rename(from, to string) error {
	code, msg, err := f.send("RNFR " + from)
	if err != nil {
		return err
	}
	if code == 550 {
		return ErrNotExist
	}
	if code != 350 {
		return fmt.Errorf("rename %s: %d %s", from, code, msg)
	}
	if _, err = f.cmd(250, "RNTO "+to); err == nil {
		return nil
	}
	// Some servers will not rename onto an existing file.
	if f.Remove(to) != nil {
		return fmt.Errorf("rename to %s: %w", to, err)
	}
	if _, err := f.cmd(350, "RNFR "+from); err != nil {
		return err
	}
	_, err = f.cmd(250, "RNTO "+to)
	return err
}

func (f *ftpFS) Remove(p string) error {
	_, err := f.cmd(250, "DELE "+p)
	var e *textproto.Error
	if errors.As(err, &e) && e.Code == 550 {
		return ErrNotExist
	}
	return err
}

// Rmdir removes an empty folder.
func (f *ftpFS) Rmdir(p string) error {
	_, err := f.cmd(250, "RMD "+p)
	return err
}

// Mkdir fails if the folder already exists, which the deploy lock relies on.
func (f *ftpFS) Mkdir(p string) error {
	_, err := f.cmd(257, "MKD "+p)
	return err
}

func (f *ftpFS) Size(p string) (int64, error) {
	msg, err := f.cmd(213, "SIZE "+p)
	var e *textproto.Error
	if errors.As(err, &e) && e.Code == 550 {
		return 0, ErrNotExist
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(msg), 10, 64)
}

func (f *ftpFS) Close() error {
	_, _, _ = f.send("QUIT")
	return f.conn.Close()
}
