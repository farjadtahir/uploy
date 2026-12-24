package deploy

// Deploys for hosts where only files can be moved (SFTP, FTP, FTPS).
//
// Server layout, with <state> defaulting to <path>/.uploy:
//
//	<path>                the site itself
//	<state>/live.json     the live release and its file list
//	<state>/releases/     file lists of earlier releases
//	<state>/store/<hash>  earlier file versions, used by rollback
//	<state>/staging/      uploads waiting to be moved into place

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/project"
	"github.com/farjadtahir/uploy/internal/remote"
	"github.com/farjadtahir/uploy/internal/transfer"
)

type snapshot struct {
	Release Release          `json:"release"`
	Files   project.Manifest `json:"files"`
}

type liveFile struct {
	snapshot
	History []string `json:"history"` // earlier release ids, oldest first
}

const htaccess = "Require all denied\n<IfModule !mod_authz_core.c>\nDeny from all\n</IfModule>\n"

func (s *Session) stateDir(parts ...string) string {
	base := s.Target.StatePath
	if base == "" {
		base = path.Join(s.Target.Path, ".uploy")
	}
	return path.Join(append([]string{base}, parts...)...)
}

func (s *Session) site(rel string) string { return path.Join(s.Target.Path, rel) }

// usesPassword reports whether the method signs in with a secret UpLoy holds.
func (s *Session) usesPassword() bool {
	m := s.Target.Method
	return m == "ftp" || m == "ftps" || m == "cpanel"
}

// Authenticate gets the FTP password or cPanel token up front, before any progress display
// could cover the question.
func (s *Session) Authenticate() error {
	if s.password != "" || !s.usesPassword() {
		return nil
	}
	p, err := s.lookupPassword()
	s.password = p
	return err
}

func (s *Session) connect(ctx context.Context) (transfer.FS, error) {
	if s.dial != nil {
		return s.dial(ctx)
	}
	t := s.Target
	if t.Method == "sftp" {
		return transfer.DialSFTP(ctx, s.Server.Args())
	}
	if err := s.Authenticate(); err != nil {
		return nil, err
	}
	if t.Method == "cpanel" {
		return transfer.DialCPanel(ctx, transfer.CPanelOptions{Host: t.Host, Port: t.Port, User: t.User, Token: s.password})
	}
	return transfer.DialFTP(ctx, transfer.FTPOptions{Host: t.Host, Port: t.Port, User: t.User, Password: s.password, TLS: t.Method == "ftps"})
}

// with runs fn on a fresh connection.
func (s *Session) with(ctx context.Context, fn func(transfer.FS) error) error {
	fs, err := s.connect(ctx)
	if err != nil {
		return err
	}
	defer fs.Close()
	return fn(fs)
}

// mkdirs creates a folder and its parents; existing ones are fine.
func mkdirs(fs transfer.FS, dir string, seen map[string]bool) {
	if dir == "/" || dir == "." || seen[dir] {
		return
	}
	mkdirs(fs, path.Dir(dir), seen)
	_ = fs.Mkdir(dir) // a real problem shows up on the next upload
	seen[dir] = true
}

func readJSON(fs transfer.FS, p string, v any) error {
	var b bytes.Buffer
	if err := fs.Get(p, &b); err != nil {
		return err
	}
	if err := json.Unmarshal(b.Bytes(), v); err != nil {
		return fmt.Errorf("%s on the server is damaged: %w", p, err)
	}
	return nil
}

// writeJSON replaces a file in one rename, so it is never half written.
func writeJSON(fs transfer.FS, p string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := fs.Put(p+".new", bytes.NewReader(data)); err != nil {
		return err
	}
	return fs.Rename(p+".new", p)
}

func (s *Session) live(fs transfer.FS) (*liveFile, error) {
	l := &liveFile{}
	err := readJSON(fs, s.stateDir("live.json"), l)
	if errors.Is(err, transfer.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	// The list comes from the server, so no path in it may leave the site.
	for p, e := range l.Files {
		if !safeRel(p) || !isHash(e.Hash) {
			return nil, errors.New("the file list on the server contains an unsafe entry")
		}
	}
	for _, id := range l.History {
		if !idPattern.MatchString(id) {
			return nil, errors.New("the release history on the server is damaged")
		}
	}
	return l, nil
}

// unfinished merges the list of a deploy that stopped half way into old, and
// returns the files whose content on the server is uncertain.
func (s *Session) unfinished(fs transfer.FS, old project.Manifest) (project.Manifest, []string, bool, error) {
	var next project.Manifest
	err := readJSON(fs, s.stateDir("pending.json"), &next)
	if errors.Is(err, transfer.ErrNotExist) {
		return old, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	merged := project.Manifest{}
	for p, e := range old {
		merged[p] = e
	}
	var dirty []string
	for p, e := range next {
		if !safeRel(p) || !isHash(e.Hash) {
			return nil, nil, false, errors.New("the file list on the server contains an unsafe entry")
		}
		if was, ok := old[p]; !ok {
			merged[p] = e
			dirty = append(dirty, p)
		} else if was.Hash != e.Hash {
			dirty = append(dirty, p)
		}
	}
	for p := range old {
		if _, ok := next[p]; !ok {
			dirty = append(dirty, p)
		}
	}
	return merged, dirty, true, nil
}

func hashOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func safeRel(p string) bool {
	return p != "" && !strings.HasPrefix(p, "/") && path.Clean(p) == p && p != ".." && !strings.HasPrefix(p, "../") &&
		p != ".uploy" && !strings.HasPrefix(p, ".uploy/") && !strings.ContainsAny(p, "\r\n\x00")
}

func isHash(h string) bool {
	b, err := hex.DecodeString(h)
	return err == nil && len(b) == sha256.Size
}

func (s *Session) fileState(ctx context.Context) (st *State, err error) {
	st = &State{HasEnv: true, Manifest: project.Manifest{}}
	err = s.with(ctx, func(fs transfer.FS) error {
		l, err := s.live(fs)
		if err != nil {
			return err
		}
		files, dirty, partial, err := s.unfinished(fs, l.Files)
		if err != nil {
			return err
		}
		if files != nil {
			st.Manifest = files
		}
		st.Dirty, st.Partial = dirty, partial
		if l.Release.ID == "" {
			return nil
		}
		st.Current = l.Release.ID
		current := l.Release
		current.Current = true
		st.Releases = []Release{current}
		for i := len(l.History) - 1; i >= 0; i-- {
			var old snapshot
			if readJSON(fs, s.stateDir("releases", l.History[i]+".json"), &old) == nil {
				st.Releases = append(st.Releases, old.Release)
			}
		}
		return nil
	})
	return st, err
}

func (s *Session) fileLock(ctx context.Context) (func(), error) {
	info := Actor() + " at " + time.Now().UTC().Format("2006-01-02 15:04 UTC")
	err := s.with(ctx, func(fs transfer.FS) error {
		seen := map[string]bool{}
		for _, d := range []string{"releases", "store", "staging", "replaced"} {
			mkdirs(fs, s.stateDir(d), seen)
		}
		if s.Target.Method == "cpanel" {
			if err := s.probe(fs); err != nil {
				return err
			}
		}
		// Keep web servers that read .htaccess from serving the state folder.
		if err := fs.Put(s.stateDir(".htaccess"), strings.NewReader(htaccess)); err != nil {
			return fmt.Errorf("cannot write to %s: %w", s.stateDir(), err)
		}
		if err := fs.Mkdir(s.stateDir("lock")); err != nil {
			var b bytes.Buffer
			if fs.Get(s.stateDir("lock", "info"), &b) == nil {
				return &LockedError{Info: b.String()}
			}
			return &LockedError{}
		}
		return fs.Put(s.stateDir("lock", "info"), strings.NewReader(info))
	})
	if err != nil {
		return nil, err
	}
	return func() {
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = s.fileUnlock(c)
	}, nil
}

func (s *Session) fileUnlock(ctx context.Context) error {
	return s.with(ctx, func(fs transfer.FS) error {
		_ = fs.Remove(s.stateDir("lock", "info"))
		return s.rmdir(fs, s.stateDir("lock"))
	})
}

func (s *Session) rmdir(fs transfer.FS, dir string) error {
	if r, ok := fs.(interface{ Rmdir(string) error }); ok {
		return r.Rmdir(dir)
	}
	return nil
}

// stage uploads one file to the staging folder, skipping it if an earlier,
// interrupted deploy already sent it completely.
func (s *Session) stage(fs transfer.FS, e project.Entry, open func() (io.ReadCloser, error)) (sent bool, err error) {
	dest := s.stateDir("staging", e.Hash)
	if size, err := fs.Size(dest); err == nil && size == e.Size {
		return false, nil
	}
	in, err := open()
	if err != nil {
		return false, err
	}
	defer in.Close()
	h := sha256.New()
	// Upload under another name, so a partial file is never taken as complete.
	if err := fs.Put(dest+".part", io.TeeReader(in, h)); err != nil {
		return false, err
	}
	if hex.EncodeToString(h.Sum(nil)) != e.Hash {
		return false, errors.New("the file changed while it was being uploaded; run the deploy again")
	}
	return true, fs.Rename(dest+".part", dest)
}

// keep moves a live file into the store unless that version is already there.
// Never overwriting the store makes a repeated, interrupted deploy safe.
func (s *Session) keep(fs transfer.FS, rel string, old project.Entry) error {
	stored := s.stateDir("store", old.Hash)
	if _, err := fs.Size(stored); err == nil {
		return nil
	}
	err := fs.Rename(s.site(rel), stored)
	if errors.Is(err, transfer.ErrNotExist) {
		return nil
	}
	return err
}

// move brings the site from old to next. Staged files must already be uploaded.
func (s *Session) move(fs transfer.FS, id string, old, next project.Manifest, d project.Diff) error {
	seen := map[string]bool{}
	used := map[string]int{}
	for _, list := range [][]string{d.Added, d.Changed} {
		for _, rel := range list {
			used[next[rel].Hash]++
		}
	}
	for _, rel := range append(append([]string{}, d.Added...), d.Changed...) {
		e := next[rel]
		mkdirs(fs, path.Dir(s.site(rel)), seen)
		if prev, ok := old[rel]; ok {
			if err := s.keep(fs, rel, prev); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
		} else {
			// A file UpLoy did not put there is moved aside, not destroyed.
			sum := sha256.Sum256([]byte(rel))
			aside := s.stateDir("replaced", id+"-"+hex.EncodeToString(sum[:8]))
			if err := fs.Rename(s.site(rel), aside); err != nil && !errors.Is(err, transfer.ErrNotExist) {
				return fmt.Errorf("%s: %w", rel, err)
			}
		}
		staged := s.stateDir("staging", e.Hash)
		if used[e.Hash]--; used[e.Hash] > 0 {
			// Several files share this content: copy it, keeping the staged one.
			var b bytes.Buffer
			if err := fs.Get(staged, &b); err != nil {
				return err
			}
			if err := fs.Put(s.site(rel), &b); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
			continue
		}
		if err := fs.Rename(staged, s.site(rel)); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
	}
	for _, rel := range d.Removed {
		if err := s.keep(fs, rel, old[rel]); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if err := fs.Remove(s.site(rel)); err != nil && !errors.Is(err, transfer.ErrNotExist) {
			return fmt.Errorf("%s: %w", rel, err)
		}
	}
	return nil
}

func (s *Session) fileApply(ctx context.Context, p *Plan, rep Reporter) (release string, err error) {
	id := strings.Replace(time.Now().UTC().Format("20060102-150405.000"), ".", "-", 1)
	fs, err := s.connect(ctx)
	if err != nil {
		return "", err
	}
	defer fs.Close()
	l, err := s.live(fs)
	if err != nil {
		return "", err
	}

	upload := append(append([]string{}, p.Changes.Added...), p.Changes.Changed...)
	sort.Strings(upload)
	rep.Begin("Uploading")
	var done int64
	resumed := 0
	uploaded := map[string]bool{} // identical files are sent once
	for _, rel := range upload {
		e := p.manifest[rel]
		sent, err := s.stage(fs, e, func() (io.ReadCloser, error) {
			return os.Open(filepath.Join(p.dir, filepath.FromSlash(rel)))
		})
		if err != nil {
			rep.Fail()
			return "", &FailedError{Stage: "the upload", Err: fmt.Errorf("%s: %w", rel, err)}
		}
		if sent {
			uploaded[e.Hash] = true
		} else if !uploaded[e.Hash] {
			resumed++
		}
		done += e.Size
		rep.Progress(done, p.UploadBytes)
	}
	detail := fmt.Sprintf("%d of %d files", len(upload), p.Files)
	if resumed > 0 {
		detail += fmt.Sprintf(", %d already there", resumed)
	}
	rep.End(detail)

	rep.Begin("Moving files into place")
	// Save the old file list first; rollback depends on it.
	history := l.History
	if l.Release.ID != "" {
		if err := writeJSON(fs, s.stateDir("releases", l.Release.ID+".json"), l.snapshot); err != nil {
			rep.Fail()
			return "", &FailedError{Stage: "saving the earlier release", Err: err}
		}
		history = append(history, l.Release.ID)
	}
	old, _, _, err := s.unfinished(fs, l.Files)
	if err == nil {
		err = writeJSON(fs, s.stateDir("pending.json"), p.manifest)
	}
	if err == nil {
		err = s.move(fs, id, old, p.manifest, p.Changes)
	}
	if err == nil {
		next := &liveFile{snapshot: snapshot{Release: Release{ID: id, Previous: l.Release.ID, Commit: p.Commit, Dirty: p.Dirty,
			By: s.by(), At: time.Now().UTC().Format(time.RFC3339), Files: p.Files}, Files: p.manifest}, History: history}
		s.filePrune(fs, next)
		err = writeJSON(fs, s.stateDir("live.json"), next)
	}
	if err == nil {
		err = fs.Remove(s.stateDir("pending.json"))
	}
	if err != nil {
		rep.Fail()
		return "", &FailedError{Stage: "moving files into place", Partial: true, Err: err}
	}
	rep.End(removedNote(len(p.Changes.Removed)))
	return id, nil
}

func removedNote(removed int) string {
	if removed == 0 {
		return ""
	}
	return fmt.Sprintf("%d removed", removed)
}

// filePrune forgets releases beyond the limit and the file versions only they used.
func (s *Session) filePrune(fs transfer.FS, l *liveFile) {
	extra := len(l.History) - (s.Config.Keep() - 1)
	if extra <= 0 {
		return
	}
	drop, keep := l.History[:extra], l.History[extra:]
	needed := map[string]bool{}
	for _, id := range keep {
		var old snapshot
		if readJSON(fs, s.stateDir("releases", id+".json"), &old) != nil {
			return // without the full picture, delete nothing
		}
		for _, e := range old.Files {
			needed[e.Hash] = true
		}
	}
	for _, id := range drop {
		var old snapshot
		if readJSON(fs, s.stateDir("releases", id+".json"), &old) == nil {
			for _, e := range old.Files {
				if !needed[e.Hash] && isHash(e.Hash) {
					_ = fs.Remove(s.stateDir("store", e.Hash))
				}
			}
			_ = fs.Remove(s.stateDir("releases", id+".json"))
		}
	}
	l.History = slices.Clone(keep)
}

// fileRollback restores an earlier release from the store. Every file needed is
// fetched and verified before the site is touched.
func (s *Session) fileRollback(ctx context.Context, id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%q is not a release name", id)
	}
	return s.with(ctx, func(fs transfer.FS) error {
		l, err := s.live(fs)
		if err != nil {
			return err
		}
		files, dirty, partial, err := s.unfinished(fs, l.Files)
		if err != nil {
			return err
		}
		// After a half finished deploy, the live release itself can be restored.
		repair := partial && id == l.Release.ID
		at := slices.Index(l.History, id)
		if at < 0 && !repair {
			return fmt.Errorf("release %s is not on the server", id)
		}
		old := l.snapshot
		if !repair {
			old = snapshot{}
			if err := readJSON(fs, s.stateDir("releases", id+".json"), &old); err != nil {
				return err
			}
		}
		for p, e := range old.Files {
			if !safeRel(p) || !isHash(e.Hash) {
				return errors.New("the file list on the server contains an unsafe entry")
			}
		}
		old.Files = project.WithoutDatabases(s.Config.Recipe, old.Files)
		d := project.Compare(project.WithoutDatabases(s.Config.Recipe, files), old.Files)
		for _, f := range dirty {
			if _, ok := old.Files[f]; ok && !slices.Contains(d.Changed, f) && !slices.Contains(d.Added, f) {
				d.Changed = append(d.Changed, f)
			}
		}
		var unchanged []string
		for _, rel := range append(append([]string{}, d.Added...), d.Changed...) {
			e := old.Files[rel]
			var b bytes.Buffer
			if err := fs.Get(s.stateDir("store", e.Hash), &b); err != nil {
				// A half finished deploy may not have reached this file yet.
				var now bytes.Buffer
				if fs.Get(s.site(rel), &now) == nil && hashOf(now.Bytes()) == e.Hash {
					unchanged = append(unchanged, rel)
					continue
				}
				return fmt.Errorf("the saved copy of %s is missing, so nothing was changed", rel)
			}
			if hashOf(b.Bytes()) != e.Hash {
				return fmt.Errorf("the saved copy of %s was altered on the server, so nothing was changed", rel)
			}
			if err := fs.Put(s.stateDir("staging", e.Hash), &b); err != nil {
				return err
			}
		}
		skip := func(rel string) bool { return slices.Contains(unchanged, rel) }
		d.Added, d.Changed = slices.DeleteFunc(d.Added, skip), slices.DeleteFunc(d.Changed, skip)
		if err := writeJSON(fs, s.stateDir("releases", l.Release.ID+".json"), l.snapshot); err != nil {
			return err
		}
		if err := writeJSON(fs, s.stateDir("pending.json"), old.Files); err != nil {
			return err
		}
		if err := s.move(fs, id, files, old.Files, d); err != nil {
			return &FailedError{Stage: "the rollback", Partial: true, Err: err}
		}
		done := func() error { return fs.Remove(s.stateDir("pending.json")) }
		if repair {
			return done()
		}
		// Releases after the restored one stay available with --to.
		history := append(slices.Delete(slices.Clone(l.History), at, at+1), l.Release.ID)
		release := old.Release
		release.Previous = ""
		if at > 0 {
			release.Previous = l.History[at-1]
		}
		if err := writeJSON(fs, s.stateDir("live.json"), &liveFile{snapshot: snapshot{Release: release, Files: old.Files}, History: history}); err != nil {
			return err
		}
		return done()
	})
}

func (s *Session) fileCheck(ctx context.Context) ([]CheckItem, error) {
	t := s.Target
	fs, err := s.connect(ctx)
	if err != nil {
		return nil, err
	}
	defer fs.Close()
	protocol := map[string]string{"sftp": "SFTP", "ftps": "FTP over TLS", "ftp": "plain FTP", "cpanel": "cPanel API over HTTPS"}[t.Method]
	items := []CheckItem{{Name: "Connection", OK: true, Detail: protocol}}
	if t.Method == "ftp" {
		items = append(items, CheckItem{Name: "Encryption", OK: true, Warn: true, Detail: "none: the password and files travel in the clear"})
	}
	seen := map[string]bool{}
	mkdirs(fs, s.stateDir(), seen)
	probe := s.stateDir("probe")
	err = fs.Put(probe, strings.NewReader("uploy"))
	if err == nil {
		err = fs.Rename(probe, probe+".moved")
	}
	if err == nil {
		err = fs.Remove(probe + ".moved")
	}
	detail := t.Path
	if err != nil {
		detail = "cannot write, rename and delete in " + s.stateDir()
	}
	items = append(items, CheckItem{Name: "Deploy folder", OK: err == nil, Detail: detail})
	if t.Method == "cpanel" {
		for _, d := range []string{"staging"} {
			mkdirs(fs, s.stateDir(d), seen)
		}
		item := CheckItem{Name: "Self test", OK: true, Detail: "the server behaves as UpLoy expects"}
		if err := s.probe(fs); err != nil {
			item.OK, item.Detail = false, err.Error()
		}
		items = append(items, item)
	}
	items = append(items, CheckItem{Name: "Server commands", OK: true, Warn: true, Detail: "not available: composer, artisan and server hooks cannot run"})
	if t.StatePath == "" {
		items = append(items, CheckItem{Name: "State folder", OK: true, Warn: true, Detail: "inside the site; set state_path outside the web root if the host allows it"})
	}
	return items, nil
}

// lookupPassword reads the FTP password without ever taking it from the command line.
func (s *Session) lookupPassword() (string, error) {
	t := s.Target
	if t.PasswordEnv != "" {
		if v := os.Getenv(t.PasswordEnv); v != "" {
			return v, nil
		}
		return "", fmt.Errorf("set the %s environment variable to the password or API token", t.PasswordEnv)
	}
	if t.PasswordFile != "" {
		file := expandHome(t.PasswordFile)
		info, err := os.Stat(file)
		if err != nil {
			return "", err
		}
		// Windows protects files with access lists that these bits do not show.
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			return "", fmt.Errorf("other users can read %s; run: chmod 600 %s", file, remote.Quote(file))
		}
		data, err := os.ReadFile(file)
		return strings.TrimRight(string(data), "\r\n"), err
	}
	// A saved login password is not an API token.
	if p, ok := keychain(t.Host, t.User); ok && t.Method != "cpanel" {
		return p, nil
	}
	if s.Password != nil {
		if t.Method == "cpanel" {
			return s.Password(t.Address() + " (cPanel API token)")
		}
		return s.Password(t.Address())
	}
	return "", errors.New("no password: set password_env or password_file for this target")
}
