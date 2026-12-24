package deploy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/project"
)

// Command is one step that runs on the server.
type Command struct {
	Run    string `json:"run"`
	Source string `json:"source"` // "recipe" or "hook"
}

// Plan is everything a deploy will do. It is built before anything changes.
type Plan struct {
	ID             string       `json:"id"`
	Target         string       `json:"target"`
	Server         string       `json:"server"`
	Path           string       `json:"path"`
	Previous       string       `json:"previous_release,omitempty"`
	Commit         string       `json:"commit,omitempty"`
	Dirty          bool         `json:"uncommitted_changes,omitempty"`
	Changes        project.Diff `json:"changes"`
	UploadBytes    int64        `json:"upload_bytes"`
	Files          int          `json:"files"`
	BeforeActivate []Command    `json:"before_activate"`
	AfterActivate  []Command    `json:"after_activate"`
	HealthCheck    string       `json:"health_check,omitempty"`
	Secrets        []string     `json:"kept_local,omitempty"`
	Symlinks       []string     `json:"skipped_links,omitempty"`
	MissingEnv     bool         `json:"missing_env,omitempty"`
	Approval       bool         `json:"approval_required"`
	Method         string       `json:"method,omitempty"`
	FilesOnly      bool         `json:"files_only,omitempty"`
	Partial        bool         `json:"unfinished_deploy,omitempty"`

	manifest project.Manifest
	shared   []string
	dir      string
}

// RecipeSteps reports whether the recipe runs its own server commands.
func RecipeSteps(c *config.Config) bool { return c.RecipeSteps == nil || *c.RecipeSteps }

func hasComposer(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "composer.json"))
	return err == nil
}

// DefaultShared is what a recipe keeps between releases.
func DefaultShared(recipe string) []string {
	switch recipe {
	case "laravel":
		return []string{"storage", ".env"}
	case "symfony":
		return []string{".env", "var/log"}
	case "codeigniter":
		return []string{".env", "writable"}
	case "wordpress":
		return []string{"wp-content/uploads", "wp-config.php"}
	}
	return nil
}

// Shared lists the paths kept between releases.
func Shared(c *config.Config) []string {
	if len(c.Shared) > 0 {
		return c.Shared
	}
	return DefaultShared(c.Recipe)
}

// needsEnvFile reports whether the app reads its settings from a .env file.
func needsEnvFile(recipe string) bool {
	return recipe == "laravel" || recipe == "symfony" || recipe == "codeigniter"
}

func hasPHPFiles(dir string) bool {
	found, _ := filepath.Glob(filepath.Join(dir, "*.php"))
	return len(found) > 0
}

// sparkMigrate fails when a migration does: CodeIgniter's own exit code says
// success even then, so its output is read as well.
const sparkMigrate = `s=0; out=$(php spark migrate --all 2>&1) || s=$?; echo "$out" >&2; case "$out" in *'Exception]'*|*'Error]'*) s=1;; esac; [ $s -eq 0 ]`

func recipeCommands(c *config.Config, dir string) []Command {
	if !RecipeSteps(c) {
		return nil
	}
	var run []string
	composer := "composer install --no-dev --no-interaction --optimize-autoloader"
	switch c.Recipe {
	case "laravel":
		run = []string{composer, "php artisan migrate --force", "php artisan config:cache", "php artisan route:cache", "php artisan view:cache"}
	case "symfony":
		run = []string{composer}
		if hasPHPFiles(filepath.Join(dir, "migrations")) {
			run = append(run, "php bin/console doctrine:migrations:migrate --no-interaction --allow-no-migration")
		}
	case "codeigniter":
		run = []string{composer}
		if hasPHPFiles(filepath.Join(dir, "app", "Database", "Migrations")) {
			run = append(run, sparkMigrate)
		}
	case "php":
		if hasComposer(dir) {
			run = []string{composer}
		}
	}
	out := make([]Command, len(run))
	for i, r := range run {
		out[i] = Command{Run: r, Source: "recipe"}
	}
	return out
}

func hooks(list []string) []Command {
	out := []Command{}
	for _, h := range list {
		out = append(out, Command{Run: h, Source: "hook"})
	}
	return out
}

// Effective is the config as it applies to this target: without a shell, no
// recipe command can run, so dependencies must be uploaded.
func (s *Session) Effective() *config.Config {
	if !s.Target.FilesOnly() {
		return s.Config
	}
	c := *s.Config
	off := false
	c.RecipeSteps = &off
	c.Shared = nil
	if needsEnvFile(c.Recipe) {
		c.Shared = DefaultShared(c.Recipe)
	}
	return &c
}

// Scan reads the local project according to the config.
func Scan(c *config.Config, dir string) (*project.Result, error) {
	exclude := c.Exclude
	// With composer running on the server there is no need to upload vendor.
	if c.Recipe == "php" && RecipeSteps(c) && hasComposer(dir) {
		exclude = append([]string{"/vendor"}, exclude...)
	}
	recipe := c.Recipe
	if recipe == "laravel" && !RecipeSteps(c) {
		exclude = append([]string{project.DatabaseFiles, "/storage", "/bootstrap/cache/*.php", "/public/storage", "/public/hot"}, exclude...)
		recipe = "" // without composer on the server, vendor must be uploaded
	}
	if c.Recipe == "wordpress" {
		recipe = "wordpress" // these paths hold site data on every method
	}
	root := dir
	if c.Publish != "" {
		root = filepath.Join(dir, filepath.FromSlash(c.Publish))
		if info, err := os.Lstat(root); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("the folder to publish, %s, is not there; run the build first", c.Publish)
		}
	}
	return project.Scan(root, project.NewExcluder(recipe, exclude, Shared(c)))
}

// NewPlan compares the local project with the server.
func (s *Session) NewPlan(dir string, local *project.Result, state *State) *Plan {
	c := s.Effective()
	p := &Plan{
		Target: s.Name, Server: s.Target.Address(), Path: s.Target.Path, Previous: state.Current,
		Changes:        project.Compare(project.WithoutDatabases(s.Config.Recipe, state.Manifest), local.Files),
		Files:          len(local.Files),
		BeforeActivate: append(append([]Command{}, recipeCommands(c, dir)...), hooks(s.Config.Hooks.BeforeActivate)...),
		AfterActivate:  hooks(s.Config.Hooks.AfterActivate),
		HealthCheck:    s.Target.HealthCheck,
		Secrets:        local.Secrets,
		Symlinks:       local.Symlinks,
		Approval:       s.Target.NeedsTypedApproval(),
		manifest:       local.Files,
		shared:         Shared(c),
		Method:         s.Target.Method,
		FilesOnly:      s.Target.FilesOnly(),
		dir:            local.Root,
	}
	p.Partial = state.Partial
	// Send doubtful files again, whatever the old list says.
	for _, f := range state.Dirty {
		if _, ok := local.Files[f]; ok && !slices.Contains(p.Changes.Changed, f) {
			p.Changes.Changed = append(p.Changes.Changed, f)
		}
	}
	slices.Sort(p.Changes.Changed)
	p.Commit, p.Dirty = project.Git(dir)
	for _, list := range [][]string{p.Changes.Added, p.Changes.Changed} {
		for _, f := range list {
			p.UploadBytes += local.Files[f].Size
		}
	}
	if needsEnvFile(s.Config.Recipe) && !state.HasEnv {
		for _, sh := range p.shared {
			p.MissingEnv = p.MissingEnv || strings.TrimSpace(sh) == ".env"
		}
	}
	// The ID covers everything an approval is meant to cover.
	blob, _ := json.Marshal([]any{p.Target, p.Server, s.Target.Port, p.Method, s.Target.StatePath, p.Path, p.Previous, p.Commit,
		p.manifest, p.shared, p.BeforeActivate, p.AfterActivate, p.HealthCheck})
	sum := sha256.Sum256(blob)
	p.ID = hex.EncodeToString(sum[:6])
	return p
}

// CheckNames refuses file names that some FTP servers reject or silently
// rename, before anything on the server is touched.
func (s *Session) CheckNames(files project.Manifest) error {
	if s.Target.Method != "ftp" && s.Target.Method != "ftps" {
		return nil
	}
	var bad []string
	for name := range files {
		risky := strings.Contains(name, `\`)
		for _, part := range strings.Split(name, "/") {
			risky = risky || strings.HasSuffix(part, " ")
		}
		if risky {
			bad = append(bad, strconv.Quote(name))
		}
	}
	if len(bad) == 0 {
		return nil
	}
	slices.Sort(bad)
	if len(bad) > 5 {
		bad = append(bad[:5], fmt.Sprintf("and %d more", len(bad)-5))
	}
	return fmt.Errorf("FTP cannot be trusted with these names, which hold a backslash or end in a space: %s. Rename them, add them to exclude, or use SFTP", strings.Join(bad, ", "))
}
