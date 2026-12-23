package transfer

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeFTPS is just enough of an FTPS server to receive files. It reads slowly,
// as a real network does, so data is still in flight when the client finishes.
type fakeFTPS struct {
	mu    sync.Mutex
	files map[string][]byte
	cfg   *tls.Config
	lose  bool // keep only half of every file
}

func startFTPS(t *testing.T) (*fakeFTPS, FTPOptions) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	s := &fakeFTPS{files: map[string][]byte{}, cfg: &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s, FTPOptions{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port,
		User: "u", Password: "p", TLS: true, TLSConfig: &tls.Config{RootCAs: pool}}
}

func (s *fakeFTPS) serve(c net.Conn) {
	defer func() { c.Close() }()
	text := textproto.NewConn(c)
	say := func(line string) { text.PrintfLine("%s", line) }
	say("220 ready")
	var data net.Listener
	for {
		line, err := text.ReadLine()
		if err != nil {
			return
		}
		verb, arg, _ := strings.Cut(line, " ")
		switch verb {
		case "AUTH":
			say("234 go")
			c = tls.Server(c, s.cfg)
			text = textproto.NewConn(c)
		case "USER":
			say("331 password")
		case "PASS":
			say("230 in")
		case "PBSZ", "PROT", "TYPE":
			say("200 ok")
		case "EPSV":
			data, _ = net.Listen("tcp", "127.0.0.1:0")
			say("229 ok (|||" + strconv.Itoa(data.Addr().(*net.TCPAddr).Port) + "|)")
		case "STOR":
			raw, _ := data.Accept()
			say("150 send")
			d := tls.Server(raw, s.cfg)
			// OpenSSL servers send a session ticket after the handshake, which
			// an uploading client never reads. These bytes stand in for it.
			d.Handshake()
			d.Write([]byte("unread"))
			var got bytes.Buffer
			buf := make([]byte, 32<<10)
			for {
				n, err := d.Read(buf)
				got.Write(buf[:n])
				if err != nil {
					break
				}
				time.Sleep(time.Millisecond)
			}
			d.Close()
			data.Close()
			kept := got.Bytes()
			if s.lose {
				kept = kept[:len(kept)/2]
			}
			s.mu.Lock()
			s.files[arg] = kept
			s.mu.Unlock()
			say("226 done")
		case "SIZE":
			s.mu.Lock()
			f, ok := s.files[arg]
			s.mu.Unlock()
			if ok {
				say("213 " + strconv.Itoa(len(f)))
			} else {
				say("550 missing")
			}
		default:
			say("221 bye")
			return
		}
	}
}

func upload(t *testing.T, lose bool) (*fakeFTPS, []byte, error) {
	s, options := startFTPS(t)
	s.lose = lose
	fs, err := DialFTP(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { fs.Close() })
	body := bytes.Repeat([]byte("0123456789abcdef"), 1<<17) // 2 MB
	return s, body, fs.Put("/file", io.MultiReader(bytes.NewReader(body)))
}

func TestFTPSUploadArrivesWhole(t *testing.T) {
	for i := 0; i < 3; i++ {
		s, body, err := upload(t, false)
		if err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		got := len(s.files["/file"])
		s.mu.Unlock()
		if got != len(body) {
			t.Fatalf("the server kept %d of %d bytes", got, len(body))
		}
	}
}

func TestShortUploadIsAnError(t *testing.T) {
	if _, _, err := upload(t, true); err == nil {
		t.Fatal("a file cut short was reported as uploaded")
	}
}
