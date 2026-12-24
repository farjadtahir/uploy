package deploy

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/remote"
)

// Reporter receives progress while a plan is applied.
type Reporter interface {
	Begin(label string)
	Progress(done, total int64)
	End(detail string)
	Fail()
}

// Actor names who is deploying, for the history.
func Actor() string {
	name := "unknown"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	if host, err := os.Hostname(); err == nil {
		name += "@" + host
	}
	return name
}

func expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

const lockedCode = 73

// LockedError means another deploy holds the lock.
type LockedError struct{ Info string }

func (e *LockedError) Error() string {
	msg := "another deploy is running on this target"
	if e.Info != "" {
		msg += " (started by " + e.Info + ")"
	}
	return msg
}

// Lock stops two changes to one target at the same time.
func (s *Session) Lock(ctx context.Context) (unlock func(), err error) {
	if s.Target.FilesOnly() {
		return s.fileLock(ctx)
	}
	info := Actor() + " at " + time.Now().UTC().Format("2006-01-02 15:04 UTC")
	script := `mkdir -p ` + s.at(".uploy", "manifests") + ` ` + s.at("releases") + ` ` + s.at("shared") + ` || exit 1
if ! mkdir ` + s.at(".uploy", "lock") + ` 2>/dev/null; then cat ` + s.at(".uploy", "lock", "info") + ` 2>/dev/null; exit ` + strconv.Itoa(lockedCode) + `; fi
printf %s ` + remote.Quote(info) + ` > ` + s.at(".uploy", "lock", "info")
	out, err := s.Server.Run(ctx, script, nil)
	var re *remote.Error
	if errors.As(err, &re) && re.Code == lockedCode {
		return nil, &LockedError{Info: strings.TrimSpace(out)}
	}
	if err != nil {
		return nil, err
	}
	return func() {
		// A fresh context, so the lock is released even after Ctrl+C.
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = s.Unlock(c)
	}, nil
}

// Unlock removes the deploy lock.
func (s *Session) Unlock(ctx context.Context) error {
	if s.Target.FilesOnly() {
		return s.fileUnlock(ctx)
	}
	_, err := s.Server.Run(ctx, `rm -rf `+s.at(".uploy", "lock"), nil)
	return err
}

// FailedError describes a deploy that stopped, and whether the site changed.
type FailedError struct {
	Stage   string
	Live    bool // the new release is already live
	Partial bool // some files changed and others did not
	Err     error
}

func (e *FailedError) Error() string { return e.Stage + " failed\n" + e.Err.Error() }
func (e *FailedError) Unwrap() error { return e.Err }

// Apply carries out a plan. The caller must hold the lock.
func (s *Session) Apply(ctx context.Context, p *Plan, rep Reporter) (release string, err error) {
	if s.Target.FilesOnly() {
		return s.fileApply(ctx, p, rep)
	}
	id := strings.Replace(time.Now().UTC().Format("20060102-150405.000"), ".", "-", 1)
	dir := s.at("releases", id)
	live, created := false, false

	step := func(label, stage string, fn func() (string, error)) error {
		rep.Begin(label)
		detail, err := fn()
		if err != nil {
			rep.Fail()
			return &FailedError{Stage: stage, Live: live, Err: err}
		}
		rep.End(detail)
		return nil
	}
	defer func() {
		// Only remove a release this deploy created.
		if err != nil && !live && created {
			c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_, _ = s.Server.Run(c, s.discardScript(id), nil)
		}
	}()

	// Runs after a failure, so that whatever before_deploy did can be undone.
	defer func() {
		if err == nil || (p.Previous == "" && !live) {
			return
		}
		c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		for _, h := range p.DeployFailed {
			rep.Begin("Running " + h.Run)
			if _, failed := s.Server.Run(c, "cd "+s.at("current")+" || exit 1\n"+h.shell(), nil); failed != nil {
				rep.Fail()
				s.warnf("The deploy failed, and so did this deploy_failed command. Check the site: "+h.Run, failed)
				continue
			}
			rep.End("")
		}
	}()

	for _, h := range p.BeforeDeploy {
		err = step("Running "+h.Run, h.Run, func() (string, error) {
			_, err := s.Server.Run(ctx, "cd "+s.at("current")+" || exit 1\n"+h.shell(), nil)
			return "", err
		})
		if err != nil {
			return "", err
		}
	}

	err = step("Preparing release "+id, "preparing the release", func() (string, error) {
		if _, err := s.Server.Run(ctx, "mkdir "+dir, nil); err != nil {
			return "", err
		}
		created = true
		return "", s.prepare(ctx, p, id)
	})
	if err != nil {
		return "", err
	}

	upload := append(append([]string{}, p.Changes.Added...), p.Changes.Changed...)
	sort.Strings(upload)
	err = step("Uploading", "the upload", func() (string, error) {
		return fmt.Sprintf("%d of %d files", len(upload), p.Files), s.upload(ctx, p, id, upload, rep)
	})
	if err != nil {
		return "", err
	}

	if len(p.shared) > 0 {
		err = step("Linking shared files", "linking shared files", func() (string, error) {
			_, err := s.Server.Run(ctx, s.sharedScript(p, id), nil)
			return strings.Join(p.shared, ", "), err
		})
		if err != nil {
			return "", err
		}
	}

	run := func(c Command, folder string) error {
		return step("Running "+c.Run, c.Run, func() (string, error) {
			_, err := s.Server.Run(ctx, "cd "+folder+" || exit 1\n"+c.shell(), nil)
			return "", err
		})
	}
	for _, c := range p.BeforeActivate {
		if err = run(c, dir); err != nil {
			return "", err
		}
	}

	err = step("Switching the live release", "switching the live release", func() (string, error) {
		return "", s.activate(ctx, p, id)
	})
	if err != nil {
		return "", err
	}
	live = true

	for _, c := range p.AfterActivate {
		if failed := run(c, s.at("current")); failed != nil {
			if !c.Optional {
				return id, failed
			}
			s.warn(c, failed)
		}
	}
	// Old releases are tidied last; a failure here does not fail the deploy.
	_ = s.prune(ctx)
	return id, nil
}

// discardScript removes a failed release. It never removes the live one, even
// if the connection dropped right after the switch.
func (s *Session) discardScript(id string) string {
	return "[ \"$(readlink " + s.at("current") + ")\" = " + remote.Quote("releases/"+id) + " ] && exit 0\n" +
		"rm -rf " + s.at("releases", id) + " " + s.at(".uploy", "manifests", id+".json")
}

func (s *Session) prepare(ctx context.Context, p *Plan, id string) error {
	dir := s.at("releases", id)
	script := "set -e\n"
	var stdin strings.Builder
	if p.Previous != "" {
		// Copy the live release, then drop what changed, so only changes are sent.
		script += "cp -a " + s.at("releases", p.Previous) + "/. " + dir + "/\ncd " + dir + "\n"
		drop := append(append([]string{}, p.Changes.Removed...), p.Changes.Changed...)
		folders := map[string]bool{}
		for _, f := range p.Changes.Removed {
			for d := path.Dir(f); d != "."; d = path.Dir(d) {
				folders[d] = true
			}
		}
		empty := make([]string, 0, len(folders))
		for d := range folders {
			empty = append(empty, d)
		}
		sort.Sort(sort.Reverse(sort.StringSlice(empty)))
		if len(drop) > 0 {
			for _, f := range drop {
				stdin.WriteString("./" + f + "\x00")
			}
			script += "xargs -0 rm -f --\n"
		}
		for _, d := range empty {
			script += "rmdir " + remote.Quote("./"+d) + " 2>/dev/null || true\n"
		}
	}
	_, err := s.Server.Run(ctx, script, strings.NewReader(stdin.String()))
	return err
}

type counter struct {
	r     io.Reader
	done  *int64
	total int64
	rep   Reporter
}

func (c counter) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	*c.done += int64(n)
	c.rep.Progress(*c.done, c.total)
	return n, err
}

// upload streams the changed files as one compressed archive.
func (s *Session) upload(ctx context.Context, p *Plan, id string, files []string, rep Reporter) error {
	if len(files) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	reader, writer := io.Pipe()
	packed := make(chan error, 1)
	go func() {
		err := pack(writer, p, files, rep)
		if err != nil {
			cancel() // stop the server side so a partial archive is never accepted
		}
		writer.CloseWithError(err)
		packed <- err
	}()
	_, err := s.Server.Run(ctx, "cd "+s.at("releases", id)+" && tar -xzf -", reader)
	reader.Close()
	if perr := <-packed; perr != nil && !errors.Is(perr, io.ErrClosedPipe) {
		return perr
	}
	return err
}

func pack(w io.Writer, p *Plan, files []string, rep Reporter) error {
	gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	tw := tar.NewWriter(gz)
	var done int64
	for _, name := range files {
		entry := p.manifest[name]
		f, err := os.Open(filepath.Join(p.dir, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		mode := int64(0o644)
		if entry.Exec {
			mode = 0o755
		}
		err = tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: entry.Size, ModTime: time.Now(), Typeflag: tar.TypeReg})
		h := sha256.New()
		if err == nil {
			_, err = io.Copy(tw, io.TeeReader(counter{f, &done, p.UploadBytes, rep}, h))
		}
		f.Close()
		if err != nil || hex.EncodeToString(h.Sum(nil)) != entry.Hash {
			return fmt.Errorf("%s changed while it was being uploaded; run the deploy again", name)
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func (s *Session) sharedScript(p *Plan, id string) string {
	b := &strings.Builder{}
	b.WriteString("set -e\n")
	for _, rel := range p.shared {
		in := s.at("releases", id, rel)
		keep := s.at("shared", rel)
		link := strings.Repeat("../", strings.Count(rel, "/")+2) + "shared/" + rel
		if rel == "storage" && s.Config.Recipe == "laravel" {
			for _, d := range []string{"app/public", "framework/cache/data", "framework/sessions", "framework/views", "logs"} {
				fmt.Fprintf(b, "mkdir -p %s\n", s.at("shared", rel, d))
			}
		}
		if rel == "writable" && s.Config.Recipe == "codeigniter" {
			for _, d := range []string{"cache", "logs", "session", "uploads", "debugbar"} {
				fmt.Fprintf(b, "mkdir -p %s\n", s.at("shared", rel, d))
			}
		}
		if (s.Config.Recipe == "drupal" && rel == "web/sites/default/files") || (s.Config.Recipe == "cakephp" && rel == "logs") ||
			(s.Config.Recipe == "yii2" && (rel == "runtime" || rel == "web/assets")) ||
			(s.Config.Recipe == "craftcms" && (rel == "storage" || rel == "web/cpresources")) {
			fmt.Fprintf(b, "mkdir -p %s\n", keep)
		}
		if rel == "var/log" && s.Config.Recipe == "symfony" {
			fmt.Fprintf(b, "mkdir -p %s\n", keep)
		}
		if rel == "wp-content/uploads" && s.Config.Recipe == "wordpress" {
			// Without the folder the link points nowhere and media uploads fail.
			fmt.Fprintf(b, "mkdir -p %s\n", keep)
		}
		fmt.Fprintf(b, "mkdir -p %s %s\n", s.at("shared", path.Dir(rel)), s.at("releases", id, path.Dir(rel)))
		fmt.Fprintf(b, "if [ -e %[1]s ] && [ ! -L %[1]s ] && [ ! -e %[2]s ]; then mv %[1]s %[2]s; fi\n", in, keep)
		fmt.Fprintf(b, "rm -rf %s\nln -s %s %s\n", in, remote.Quote(link), in)
	}
	if s.Config.Recipe == "symfony" && !slices.ContainsFunc(p.shared, func(r string) bool { return r == "var" || r == "var/data" }) {
		// A database under var/ belongs to one release and would be lost.
		fmt.Fprintf(b, "if grep -Eq '^DATABASE_URL=.*sqlite.*project_dir' %s 2>/dev/null; then\necho 'DATABASE_URL puts the SQLite database inside the release, where the next deploy loses it. Give a path under shared/ instead.' >&2\nexit 1\nfi\n", s.at("shared", ".env"))
	}
	if s.Config.Recipe == "laravel" {
		b.WriteString(s.databaseScript(p, id))
		dir := s.at("releases", id)
		fmt.Fprintf(b, "cd %s\nmkdir -p bootstrap/cache\nrm -f bootstrap/cache/*.php\n", dir)
		b.WriteString("if [ -d public ]; then rm -rf public/storage; ln -s ../storage/app/public public/storage; fi\n")
	}
	return b.String()
}

// databaseScript keeps Laravel's SQLite database in shared/, outside the
// releases, so that a deploy or a rollback never swaps the live data.
func (s *Session) databaseScript(p *Plan, id string) string {
	const rel = "database/database.sqlite"
	if slices.Contains(p.shared, "database") || slices.Contains(p.shared, rel) {
		return "" // the configuration already shares it
	}
	keep := s.at("shared", rel)
	env := s.at("shared", ".env")
	link := "ln -sfn ../../../shared/" + rel
	b := &strings.Builder{}
	// A site deployed by an earlier version has its data in the live release.
	// Move that one, not the copy just made, and link every older release to it.
	if p.Previous != "" {
		live := s.at("releases", p.Previous, rel)
		fmt.Fprintf(b, "if [ ! -e %[1]s ] && [ -f %[2]s ] && [ ! -L %[2]s ]; then\n", keep, live)
		fmt.Fprintf(b, "mkdir -p %s\nchmod --reference=%s %s\n", s.at("shared", "database"), s.at("releases", p.Previous, "database"), s.at("shared", "database"))
		for _, end := range []string{"-wal", "-shm", "-journal", ""} {
			fmt.Fprintf(b, "if [ -f %[1]s ]; then mv %[1]s %[2]s; fi\n", s.at("releases", p.Previous, rel+end), s.at("shared", rel+end))
		}
		fmt.Fprintf(b, "%s %s\n", link, live)
		fmt.Fprintf(b, "for f in %s/*/%s; do\nif [ -f \"$f\" ] && [ ! -L \"$f\" ]; then mv \"$f\" \"$f.before-shared\"; %s \"$f\"; fi\ndone\nfi\n", s.at("releases"), rel, link)
	}
	// A new SQLite site needs an empty file for the first migration.
	fmt.Fprintf(b, "if [ ! -e %[1]s ] && ! grep -q '^DB_DATABASE=' %[2]s 2>/dev/null && { grep -Eq '^DB_CONNECTION=.?sqlite' %[2]s 2>/dev/null || ! grep -q '^DB_CONNECTION=' %[2]s 2>/dev/null; }; then\nmkdir -p %[3]s\n: > %[1]s\nfi\n", keep, env, s.at("shared", "database"))
	in := s.at("releases", id, rel)
	fmt.Fprintf(b, "if [ -e %s ]; then\nmkdir -p %s\nrm -f %s-wal %s-shm %s-journal\n%s %s\nfi\n", keep, s.at("releases", id, "database"), in, in, in, link, in)
	return b.String()
}

func (s *Session) switchScript(id string) string {
	next := s.at(".uploy", "next")
	return "ln -sfn " + remote.Quote("releases/"+id) + " " + next + "\nmv -Tf " + next + " " + s.at("current") + "\n"
}

func (s *Session) history(action, id string) string {
	line := time.Now().UTC().Format(time.RFC3339) + " " + action + " " + id + " by " + s.by()
	return "printf '%s\\n' " + remote.Quote(line) + " >> " + s.at(".uploy", "history") + "\n"
}

// activate records the release and moves the live link in one server command.
func (s *Session) activate(ctx context.Context, p *Plan, id string) error {
	manifest, err := json.Marshal(p.manifest)
	if err != nil {
		return err
	}
	meta, err := json.Marshal(Release{ID: id, Previous: p.Previous, Commit: p.Commit, Dirty: p.Dirty,
		By: s.by(), At: time.Now().UTC().Format(time.RFC3339), Files: p.Files})
	if err != nil {
		return err
	}
	file := func(ext string) string { return s.at(".uploy", "manifests", id+ext) }
	script := "set -e\ncat > " + file(".json") + "\n" + s.switchScript(id) +
		"printf '%s\\n' " + remote.Quote(string(meta)) + " > " + file(".meta") + "\n" + s.history("deploy", id)
	_, err = s.Server.Run(ctx, script, strings.NewReader(string(manifest)))
	return err
}

// Rollback points the live link back at an earlier release. The caller holds the lock.
func (s *Session) Rollback(ctx context.Context, id string) error {
	if s.Target.FilesOnly() {
		return s.fileRollback(ctx, id)
	}
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%q is not a release name", id)
	}
	script := "set -e\ntest -d " + s.at("releases", id) + "\n" + s.switchScript(id) + s.history("rollback", id)
	if _, err := s.Server.Run(ctx, script, nil); err != nil {
		return err
	}
	for _, c := range append(s.refreshCommands(), hooks(s.Hooks().AfterRollback)...) {
		if _, err := s.Server.Run(ctx, "cd "+s.at("current")+" || exit 1\n"+c.shell(), nil); err != nil {
			s.warn(c, err)
		}
	}
	return nil
}

func (s *Session) warn(c Command, err error) {
	s.warnf("The live release changed, but this step failed: "+c.Run, err)
}

func (s *Session) warnf(what string, err error) {
	s.Warnings = append(s.Warnings, what+"\n"+err.Error())
}

// Prune keeps the newest releases, plus the live one and the one before it.
func (s *Session) prune(ctx context.Context) error {
	st, err := s.State(ctx)
	if err != nil {
		return err
	}
	current, _ := st.Find(st.Current)
	script := ""
	for i, r := range st.Releases {
		if i < s.Config.Keep() || r.ID == st.Current || r.ID == current.Previous {
			continue
		}
		script += "rm -rf " + s.at("releases", r.ID) + " " + s.at(".uploy", "manifests", r.ID+".json") + " " + s.at(".uploy", "manifests", r.ID+".meta") + "\n"
	}
	if script == "" {
		return nil
	}
	_, err = s.Server.Run(ctx, script, nil)
	return err
}

// Healthy asks the site whether it still answers.
func Healthy(ctx context.Context, url string) (string, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	var last error
	for attempt := range 3 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", "uploy-health-check")
		res, err := client.Do(req)
		if err != nil {
			last = err
			continue
		}
		res.Body.Close()
		if res.StatusCode < 400 {
			return res.Status, nil
		}
		last = fmt.Errorf("%s answered %s", url, res.Status)
	}
	return "", last
}

// CheckItem is one line of a connection check.
type CheckItem struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Warn   bool   `json:"warning,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// Check confirms that the server can take a deploy. It changes nothing.
func (s *Session) Check(ctx context.Context) ([]CheckItem, error) {
	if s.Target.FilesOnly() {
		return s.fileCheck(ctx)
	}
	script := `root=` + s.at() + `
echo "system=$(uname -sr)"
t=$(mktemp -d) || t=
missing=
for c in tar cp mv readlink xargs gzip; do command -v $c >/dev/null 2>&1 || missing="$missing $c"; done
echo "missing=$missing"
if [ -n "$t" ] && ln -s a "$t/x" && mv -Tf "$t/x" "$t/y" 2>/dev/null; then echo atomic=1; else echo atomic=0; fi
[ -n "$t" ] && rm -rf "$t"
p=$root; while [ ! -e "$p" ]; do p=$(dirname "$p"); done
if [ -d "$p" ] && [ -w "$p" ]; then echo writable=1; else echo writable=0; fi
[ -d "$root" ] && echo exists=1
command -v php >/dev/null 2>&1 && echo "php=$(php -r 'echo PHP_VERSION;' 2>/dev/null)"
command -v composer >/dev/null 2>&1 && echo composer=1
[ -f "$root/shared/` + SettingsFile(s.Config.Recipe) + `" ] && echo env=1
command -v node >/dev/null 2>&1 && command -v npm >/dev/null 2>&1 && echo "node=$(node -v)"
[ -d "$root/.uploy/lock" ] && echo "lock=$(cat "$root/.uploy/lock/info" 2>/dev/null)"
true`
	out, err := s.Server.Run(ctx, script, nil)
	if err != nil {
		return nil, err
	}
	v := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if k, val, ok := strings.Cut(l, "="); ok {
			v[k] = val
		}
	}
	items := []CheckItem{{Name: "Connection", OK: true, Detail: v["system"]}}
	add := func(name string, ok bool, good, bad string) {
		d := good
		if !ok {
			d = bad
		}
		items = append(items, CheckItem{Name: name, OK: ok, Detail: d})
	}
	missing := strings.TrimSpace(v["missing"])
	add("Server tools", missing == "" && v["atomic"] == "1", "all present",
		strings.TrimSpace("needs Linux with GNU or BusyBox tools "+missing))
	folder := s.Target.Path
	if v["exists"] != "1" {
		folder += " (will be created)"
	}
	add("Deploy folder", v["writable"] == "1", folder, "no write access to "+s.Target.Path)
	if s.Config.Recipe == "node" && RecipeSteps(s.Config) {
		add("Node.js", v["node"] != "", v["node"], "not found on the server")
		if s.Target.Reload == "" {
			items = append(items, CheckItem{Name: "Restart", OK: true, Warn: true, Detail: "set reload on this target, or the app keeps running the old version"})
		}
	}
	if file := SettingsFile(s.Config.Recipe); RecipeSteps(s.Config) && file != "" {
		add("PHP", v["php"] != "", v["php"], "not found on the server")
		add("Composer", v["composer"] == "1", "found", "not found on the server")
		if v["env"] == "1" {
			items = append(items, CheckItem{Name: "Settings file", OK: true, Detail: "shared/" + file})
		} else {
			items = append(items, CheckItem{Name: "Settings file", OK: true, Warn: true, Detail: "create " + s.Target.Path + "/shared/" + file + " before the first deploy"})
		}
	}
	if info, ok := v["lock"]; ok {
		items = append(items, CheckItem{Name: "Deploy lock", OK: true, Warn: true, Detail: "held by " + info})
	}
	return items, nil
}
