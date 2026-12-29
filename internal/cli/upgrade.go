package cli

// uploy upgrade replaces this program with a released one.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/ui"
)

// releases is where published versions are downloaded from.
var releases = "https://github.com/farjadtahir/uploy/releases"

// running is the path of the program to replace.
var running = os.Executable

var versionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

const maxDownload = 100 << 20

func (a *app) upgradeCmd() error {
	if len(a.args) > 0 {
		return fail("Use: uploy upgrade [--to <version>]", "upgrade does not understand %q", ui.Clean(a.args[0]))
	}
	u := a.ui
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()

	want := strings.TrimPrefix(a.o.to, "v")
	if want == "" {
		latest, err := latestVersion(ctx)
		if err != nil {
			return fail("Check your connection, or name a version: uploy upgrade --to <version>", "could not find the newest version\n%v", err)
		}
		want = latest
	}
	if !versionPattern.MatchString(want) {
		return fail("A version looks like 1.2.3", "%q is not a version", ui.Clean(want))
	}
	current := strings.TrimPrefix(Version, "v")
	u.Header("upgrade", "")
	u.KeyValues([][2]string{{"Installed", current}, {"Available", u.Accent(want)}})
	u.Println()
	// Going back is only done when a person names the version.
	if current == want || (a.o.to == "" && newer(current, want)) {
		u.Success("You already have the newest version.")
		u.Println()
		return nil
	}
	exe, err := running()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return fail("Download it from "+releases, "could not tell where this program is\n%v", err)
	}
	if a.o.dryRun {
		u.Hint("Dry run: " + ui.Clean(exe) + " would be replaced.")
		u.Println()
		return nil
	}
	if !a.o.yes {
		if !u.Interactive() || a.o.json || a.o.quiet {
			return fail("Add --yes to upgrade without a question.", "nothing was changed")
		}
		ok, err := u.Confirm("Replace "+ui.Clean(exe)+"?", true)
		if err != nil {
			return err
		}
		if !ok {
			return ui.ErrCancelled
		}
	}

	name := fmt.Sprintf("uploy_%s_%s_%s.tar.gz", want, runtime.GOOS, runtime.GOARCH)
	base := releases + "/download/v" + want + "/"
	step := u.Step("Downloading " + name)
	sums, err := download(ctx, base+"SHA256SUMS")
	if err != nil {
		step.Fail()
		return fail("See the versions at "+releases, "there is no release %s\n%v", want, err)
	}
	archive, err := download(ctx, base+name)
	if err != nil {
		step.Fail()
		return fail("See the files at "+releases, "could not download %s\n%v", name, err)
	}
	step.Done(ui.Bytes(int64(len(archive))))

	step = u.Step("Checking it")
	got := sha256.Sum256(archive)
	if listed := checksum(sums, name); listed != hex.EncodeToString(got[:]) {
		step.Fail()
		return fail("Nothing was changed. Try again, or report this.", "the download does not match its checksum")
	}
	program, err := unpack(archive)
	if err != nil {
		step.Fail()
		return fail("Nothing was changed.", "%v", err)
	}
	step.Done("checksum matches")

	if err := replace(exe, program); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			next := "Run it as: sudo uploy upgrade"
			if runtime.GOOS == "windows" {
				next = "Run it from a terminal opened as administrator."
			}
			return fail(next, "you may not write to %s", ui.Clean(filepath.Dir(exe)))
		}
		return fail("Nothing was changed.", "could not replace %s\n%v", ui.Clean(exe), err)
	}
	u.Println()
	u.Success("UpLoy " + want + " is installed.")
	u.Println()
	return nil
}

// latestVersion reads where the "latest release" page leads.
func latestVersion(ctx context.Context) (string, error) {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releases+"/latest", nil)
	if err != nil {
		return "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	to := res.Header.Get("Location")
	version := strings.TrimPrefix(path.Base(to), "v")
	if to == "" || !versionPattern.MatchString(version) {
		return "", fmt.Errorf("%s answered %s", releases+"/latest", res.Status)
	}
	return version, nil
}

func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", url, res.Status)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxDownload+1))
	if err == nil && len(data) > maxDownload {
		err = errors.New("the download is far larger than a release")
	}
	return data, err
}

// checksum finds the line for one file in SHA256SUMS.
func checksum(sums []byte, name string) string {
	for _, line := range strings.Split(string(sums), "\n") {
		if f := strings.Fields(line); len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// unpack returns the program inside a release archive and nothing else.
func unpack(archive []byte) ([]byte, error) {
	want := "uploy"
	if runtime.GOOS == "windows" {
		want = "uploy.exe"
	}
	zip, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	files := tar.NewReader(zip)
	for {
		h, err := files.Next()
		if err == io.EOF {
			return nil, errors.New("the download has no " + want + " in it")
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && path.Clean(h.Name) == want {
			if h.Size <= 0 || h.Size > maxDownload {
				return nil, errors.New("the program in the download has a strange size: " + strconv.FormatInt(h.Size, 10))
			}
			return io.ReadAll(files)
		}
	}
}

// replace swaps the program in one step, so that it is never half written.
func replace(exe string, program []byte) error {
	next, err := os.CreateTemp(filepath.Dir(exe), ".uploy-*")
	if err != nil {
		return err
	}
	defer os.Remove(next.Name())
	_, err = next.Write(program)
	if closeErr := next.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(next.Name(), 0o755)
	}
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		// A running program cannot be overwritten there, but it can be renamed.
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		if err := os.Rename(next.Name(), exe); err != nil {
			os.Rename(old, exe)
			return err
		}
		return nil
	}
	return os.Rename(next.Name(), exe)
}

// newer reports whether version a is higher than b. An unreleased build such as
// 0.1.0-dev is compared by its numbers.
func newer(a, b string) bool {
	x, y := strings.Split(strings.SplitN(a, "-", 2)[0], "."), strings.Split(strings.SplitN(b, "-", 2)[0], ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}
