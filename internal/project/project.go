// Package project inspects the local project: framework, files and hashes.
package project

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Entry describes one deployable file.
type Entry struct {
	Hash string `json:"h"`
	Exec bool   `json:"x,omitempty"`
	Size int64  `json:"s"`
}

// Manifest maps slash separated relative paths to file entries.
type Manifest map[string]Entry

// Detect guesses the recipe from files in dir.
func Detect(dir string) (recipe, reason string) {
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	if exists("artisan") {
		return "laravel", "found an artisan file"
	}
	if exists("wp-load.php") || exists("wp-config-sample.php") || exists("wp-content") {
		return "wordpress", "found WordPress files"
	}
	if data, err := os.ReadFile(filepath.Join(dir, "composer.json")); err == nil {
		var c struct {
			Require map[string]string `json:"require"`
		}
		if json.Unmarshal(data, &c) == nil {
			switch {
			case c.Require["laravel/framework"] != "":
				return "laravel", "composer.json requires Laravel"
			case c.Require["symfony/framework-bundle"] != "":
				return "symfony", "composer.json requires Symfony"
			case c.Require["codeigniter4/framework"] != "":
				return "codeigniter", "composer.json requires CodeIgniter"
			case c.Require["drupal/core-recommended"] != "" || c.Require["drupal/core"] != "":
				return "drupal", "composer.json requires Drupal"
			case c.Require["craftcms/cms"] != "":
				return "craftcms", "composer.json requires Craft CMS"
			case c.Require["cakephp/cakephp"] != "":
				return "cakephp", "composer.json requires CakePHP"
			case c.Require["yiisoft/yii2"] != "":
				return "yii2", "composer.json requires Yii 2"
			}
		}
		return "php", "found composer.json"
	}
	if exists("index.php") {
		return "php", "found index.php"
	}
	if server := nodeServer(dir); server != "" {
		return "node", "package.json starts a server using " + server
	}
	if folder, _ := Frontend(dir); folder != "" {
		return "static", "package.json builds a front end into " + folder
	}
	return "static", "no PHP files found at the top level"
}

// nodeServer names the server framework of a Node app, or "".
func nodeServer(dir string) string {
	for _, php := range []string{"index.php", "composer.json", "artisan"} {
		if _, err := os.Stat(filepath.Join(dir, php)); err == nil {
			return ""
		}
	}
	p := readPackage(dir)
	if p.Scripts["start"] == "" {
		return ""
	}
	for _, name := range []string{"next", "nuxt", "@nestjs/core", "express", "fastify", "koa", "hono"} {
		if p.Deps[name] != "" {
			return name
		}
	}
	return ""
}

type packageJSON struct {
	Scripts map[string]string `json:"scripts"`
	Deps    map[string]string `json:"dependencies"`
	Dev     map[string]string `json:"devDependencies"`
}

func readPackage(dir string) packageJSON {
	var p packageJSON
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || json.Unmarshal(data, &p) != nil {
		return packageJSON{}
	}
	return p
}

// NodeInstall is the command that installs a Node app's packages on the
// server, building it there when it has a build script.
func NodeInstall(dir string) string {
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	build := readPackage(dir).Scripts["build"] != ""
	switch {
	case exists("pnpm-lock.yaml"):
		if build {
			return "pnpm install --frozen-lockfile && pnpm run build && pnpm prune --prod"
		}
		return "pnpm install --frozen-lockfile --prod"
	case exists("yarn.lock"):
		if build {
			return "yarn install --frozen-lockfile && yarn build && yarn install --frozen-lockfile --production --ignore-scripts"
		}
		return "yarn install --frozen-lockfile --production"
	}
	install := "npm install"
	if exists("package-lock.json") {
		install = "npm ci"
	}
	if build {
		return install + " && npm run build && npm prune --omit=dev"
	}
	return install + " --omit=dev"
}

// Frontend recognises a site that is built before it is published, and returns
// the folder the build writes and the command that runs it.
func Frontend(dir string) (folder, build string) {
	if nodeServer(dir) != "" {
		return "", ""
	}
	for _, php := range []string{"index.php", "composer.json", "artisan"} {
		if _, err := os.Stat(filepath.Join(dir, php)); err == nil {
			return "", ""
		}
	}
	p := readPackage(dir)
	if p.Scripts["build"] == "" {
		return "", ""
	}
	has := func(name string) bool { return p.Deps[name] != "" || p.Dev[name] != "" }
	switch {
	case has("react-scripts"):
		folder = "build"
	case has("vite"):
		folder = "dist"
	default:
		return "", ""
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	switch {
	case exists("pnpm-lock.yaml"):
		build = "pnpm install --frozen-lockfile && pnpm run build"
	case exists("yarn.lock"):
		build = "yarn install --frozen-lockfile && yarn build"
	case exists("package-lock.json"):
		build = "npm ci && npm run build"
	default:
		build = "npm install && npm run build"
	}
	return folder, build
}

// Never uploaded: tool folders and local settings.
var alwaysExclude = []string{".git", ".uploy", "node_modules", ".DS_Store", "uploy.yaml", ".github", ".gitlab", ".gitlab-ci.yml"}

// Never uploaded either, because they usually hold secrets.
var secretExclude = []string{".env", ".env.*", "*.pem", "*.key", "*.p12", "*.ppk", "id_rsa*", "id_ed25519*", "id_ecdsa*", "id_dsa*", "auth.json"}

// Uploaded, because a site can need them, but worth a warning: they often hold
// passwords or a copy of the data.
var riskyUploads = []string{"*.sql", "*.sql.gz", "*.zip", "*.tar", "*.tar.gz", "*.tgz", "*.bak", ".npmrc", "credentials.json"}

// Risky lists the files about to be deployed that deserve a second look.
// Installed libraries are left out.
func Risky(files Manifest) []string {
	var out []string
	for rel := range files {
		if !strings.HasPrefix(rel, "vendor/") && matchesAny(riskyUploads, strings.ToLower(rel)) {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return out
}

// Site data and local settings that belong to the server.
var recipeExclude = map[string][]string{
	"wordpress":   {"/wp-config.php", "/wp-content/uploads", "/wp-content/cache", "/wp-content/upgrade", "/wp-content/debug.log"},
	"laravel":     {"/storage", "/bootstrap/cache/*.php", "/public/storage", "/public/hot", DatabaseFiles},
	"symfony":     {"/var", "/public/bundles"},
	"codeigniter": {"/writable"},
	"drupal":      {"/web/sites/default/files", "/web/sites/default/settings.php", "/web/sites/default/settings.local.php"},
	"cakephp":     {"/config/app_local.php", "/tmp", "/logs"},
	"yii2":        {"/runtime", "/web/assets"},
	"craftcms":    {"/storage", "/web/cpresources"},
	"node":        {"/.next/cache", "/.nuxt"},
}

// Folders that the package manager fills again on the server.
var installed = map[string][]string{
	"laravel":     {"/vendor"},
	"symfony":     {"/vendor"},
	"codeigniter": {"/vendor"},
	"drupal":      {"/vendor", "/web/core", "/web/modules/contrib", "/web/themes/contrib", "/web/profiles/contrib"},
	"cakephp":     {"/vendor"},
	"yii2":        {"/vendor"},
	"craftcms":    {"/vendor"},
}

// Installed lists what need not be uploaded when the server installs packages.
func Installed(recipe string) []string { return installed[recipe] }

// DatabaseFiles are SQLite databases. The one on the server holds live data, so
// a local one is never uploaded over it.
const DatabaseFiles = "/database/*.sqlite*"

// WithoutDatabases drops database files from a Laravel file list, so that an
// earlier upload of one is never changed, removed or restored.
func WithoutDatabases(recipe string, m Manifest) Manifest {
	if recipe != "laravel" {
		return m
	}
	out := Manifest{}
	for name, e := range m {
		if !Matches(DatabaseFiles, name) {
			out[name] = e
		}
	}
	return out
}

// Matches reports whether rel is matched by a pattern. A pattern containing a
// slash is anchored at the project root; otherwise it matches a name anywhere.
func Matches(pattern, rel string) bool {
	trimmed := strings.Trim(pattern, "/")
	if !strings.HasPrefix(pattern, "/") && !strings.Contains(trimmed, "/") {
		ok, _ := path.Match(trimmed, path.Base(rel))
		return ok
	}
	ok, _ := path.Match(trimmed, rel)
	return ok
}

func matchesAny(patterns []string, rel string) bool {
	for _, p := range patterns {
		if Matches(p, rel) {
			return true
		}
	}
	return false
}

// Excluder decides which paths stay local.
type Excluder struct{ patterns []string }

// NewExcluder combines the recipe defaults, user patterns and shared paths.
func NewExcluder(recipe string, user, shared []string) *Excluder {
	p := append([]string{}, alwaysExclude...)
	p = append(p, recipeExclude[recipe]...)
	p = append(p, user...)
	for _, s := range shared {
		p = append(p, "/"+s)
	}
	return &Excluder{patterns: p}
}

// Secret reports whether a path is held back because it may contain secrets.
func Secret(rel string) bool {
	// Installed libraries ship public certificates, and .env.example is a template.
	if rel == ".env.example" || strings.HasPrefix(rel, "vendor/") {
		return false
	}
	return matchesAny(secretExclude, rel)
}

// Excluded reports whether a relative path is left out.
func (e *Excluder) Excluded(rel string) bool {
	return Secret(rel) || matchesAny(e.patterns, rel)
}

// Result is what Scan found.
type Result struct {
	Root     string // the folder the file names are relative to
	Files    Manifest
	Symlinks []string // skipped, they are not uploaded
	Secrets  []string // held back on purpose

	// Set when a commit was exported instead of reading the project folder.
	Export string // the temporary folder
	Commit string
}

// Scan hashes every deployable file under dir.
func Scan(dir string, ex *Excluder) (*Result, error) {
	var files []string
	res := &Result{Root: dir}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if Secret(rel) {
			res.Secrets = append(res.Secrets, rel)
		}
		if ex.Excluded(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.ContainsAny(rel, "\n\r") {
			return fmt.Errorf("a file name contains a line break: %q", rel)
		}
		switch {
		case d.IsDir():
		case d.Type().IsRegular():
			files = append(files, rel)
		default:
			res.Symlinks = append(res.Symlinks, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	m := make(Manifest, len(files))
	var mu sync.Mutex
	var wg sync.WaitGroup
	var first error
	jobs := make(chan string)
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for rel := range jobs {
				entry, err := hashFile(filepath.Join(dir, filepath.FromSlash(rel)))
				mu.Lock()
				if err != nil && first == nil {
					first = err
				}
				m[rel] = entry
				mu.Unlock()
			}
		}()
	}
	for _, f := range files {
		jobs <- f
	}
	close(jobs)
	wg.Wait()
	res.Files = m
	return res, first
}

func hashFile(p string) (Entry, error) {
	f, err := os.Open(p)
	if err != nil {
		return Entry{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Entry{}, err
	}
	exec := info.Mode()&0o111 != 0
	// Windows has no executable bit; a script says so in its first line.
	if runtime.GOOS == "windows" {
		start := make([]byte, 2)
		n, _ := f.ReadAt(start, 0)
		exec = string(start[:n]) == "#!"
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return Entry{}, err
	}
	return Entry{Hash: hex.EncodeToString(h.Sum(nil)), Exec: exec, Size: n}, nil
}

// Diff lists what must change on the server to turn old into new.
type Diff struct {
	Added   []string `json:"added"`
	Changed []string `json:"changed"`
	Removed []string `json:"removed"`
}

// Empty reports whether nothing changes.
func (d Diff) Empty() bool { return len(d.Added)+len(d.Changed)+len(d.Removed) == 0 }

// Compare returns the difference between two manifests.
func Compare(old, new Manifest) Diff {
	d := Diff{Added: []string{}, Changed: []string{}, Removed: []string{}}
	for p, e := range new {
		prev, ok := old[p]
		switch {
		case !ok:
			d.Added = append(d.Added, p)
		case prev.Hash != e.Hash || prev.Exec != e.Exec:
			d.Changed = append(d.Changed, p)
		}
	}
	for p := range old {
		if _, ok := new[p]; !ok {
			d.Removed = append(d.Removed, p)
		}
	}
	sort.Strings(d.Added)
	sort.Strings(d.Changed)
	sort.Strings(d.Removed)
	return d
}

// Branch returns the branch being deployed, or "" on a detached commit. CI
// services often check out a commit, so their branch variables are read then.
func Branch(dir string) string {
	out, err := exec.Command("git", "-C", dir, "symbolic-ref", "--quiet", "--short", "HEAD").Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	if os.Getenv("CI") == "" {
		return ""
	}
	if os.Getenv("GITHUB_REF_TYPE") == "branch" {
		return os.Getenv("GITHUB_REF_NAME")
	}
	return os.Getenv("CI_COMMIT_BRANCH")
}

// Git returns the short commit and whether there are uncommitted changes.
func Git(dir string) (commit string, dirty bool) {
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err
	}
	commit, err := run("rev-parse", "--short", "HEAD")
	if err != nil {
		return "", false
	}
	status, _ := run("status", "--porcelain")
	return commit, status != ""
}
