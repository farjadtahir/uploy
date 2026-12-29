package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/ui"
)

func TestUpgrade(t *testing.T) {
	inside := "uploy"
	if runtime.GOOS == "windows" {
		inside = "uploy.exe"
	}
	var archive bytes.Buffer
	z := gzip.NewWriter(&archive)
	w := tar.NewWriter(z)
	w.WriteHeader(&tar.Header{Name: inside, Mode: 0o755, Size: 3, Typeflag: tar.TypeReg})
	w.Write([]byte("new"))
	w.Close()
	z.Close()
	name := fmt.Sprintf("uploy_9.9.9_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)
	sum := fmt.Sprintf("%x  %s\n", sha256.Sum256(archive.Bytes()), name)
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			http.Redirect(rw, r, "/tag/v9.9.9", http.StatusFound)
		case "/download/v9.9.9/SHA256SUMS":
			io.WriteString(rw, sum)
		case "/download/v9.9.9/" + name:
			rw.Write(archive.Bytes())
		default:
			http.NotFound(rw, r)
		}
	}))
	defer server.Close()

	exe := filepath.Join(t.TempDir(), inside)
	oldReleases, oldRunning := releases, running
	releases, running = server.URL, func() (string, error) { return exe, nil }
	defer func() { releases, running = oldReleases, oldRunning }()

	run := func(args ...string) int {
		o, words, err := parse(args)
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		a := &app{ctx: context.Background(), ui: &ui.UI{Out: &out}, o: o, args: words}
		err = a.upgradeCmd()
		t.Log(out.String(), err)
		if err != nil {
			return 1
		}
		return 0
	}
	has := func(want string) {
		t.Helper()
		if got, err := os.ReadFile(exe); err != nil || string(got) != want {
			t.Fatalf("program is %q (%v), want %q", got, err, want)
		}
	}
	os.WriteFile(exe, []byte("old"), 0o755)

	if run() == 0 {
		t.Fatal("upgraded without a person or --yes")
	}
	has("old")
	if run("--yes", "--dry-run") != 0 {
		t.Fatal("dry run failed")
	}
	has("old")
	if run("--yes", "--to", "8.0.0") == 0 || run("--yes", "--to", "../x") == 0 {
		t.Fatal("accepted a release that is not there")
	}
	has("old")
	good := sum
	sum = strings.Repeat("0", 64) + "  " + name + "\n"
	if run("--yes") == 0 {
		t.Fatal("accepted a wrong checksum")
	}
	has("old")
	sum = good
	if run("--yes") != 0 {
		t.Fatal("upgrade failed")
	}
	has("new")
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".uploy-*"))
	if len(left) != 0 {
		t.Fatal("left files behind", left)
	}
	if !newer("1.2.10", "1.2.9") || newer("0.12.0", "0.13.0") || newer("0.13.0-dev", "0.13.0") {
		t.Fatal("versions compare wrongly")
	}
}
