package deploy

import (
	"crypto/sha256"
	_ "embed"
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
	"github.com/farjadtahir/uploy/internal/remote"
)

// Command is one step that runs on the server.
type Command struct {
	Run    string `json:"run"`
	Source string `json:"source"` // "recipe" or "hook"
	// A failure of an optional step is a warning: the site is already live.
	Optional bool `json:"optional,omitempty"`
	// Once runs on the first server only: it changes a database they share.
	Once bool `json:"first_server_only,omitempty"`

	script string // what actually runs, when Run is only a description
}

func (c Command) shell() string {
	if c.script != "" {
		return c.script
	}
	return c.Run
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
	LeftOut        bool         `json:"uncommitted_changes_left_out,omitempty"` // source: git
	Adopting       bool         `json:"adopting,omitempty"`                     // the live release is another tool's
	Changes        project.Diff `json:"changes"`
	UploadBytes    int64        `json:"upload_bytes"`
	Files          int          `json:"files"`
	BeforeActivate []Command    `json:"before_activate"`
	AfterActivate  []Command    `json:"after_activate"`
	BeforeDeploy   []Command    `json:"before_deploy,omitempty"` // in the live release
	DeployFailed   []Command    `json:"if_deploy_fails,omitempty"`
	AfterRollback  []Command    `json:"if_rolled_back,omitempty"`
	LocalAfter     []string     `json:"on_your_computer_after,omitempty"`
	HealthCheck    string       `json:"health_check,omitempty"`
	Secrets        []string     `json:"kept_local,omitempty"`
	Risky          []string     `json:"risky_files,omitempty"` // uploaded, but may hold private data
	Symlinks       []string     `json:"skipped_links,omitempty"`
	MissingEnv     bool         `json:"missing_env,omitempty"`
	SettingsFile   string       `json:"settings_file,omitempty"`
	Approval       bool         `json:"approval_required"`
	Method         string       `json:"method,omitempty"`
	FilesOnly      bool         `json:"files_only,omitempty"`
	Partial        bool         `json:"unfinished_deploy,omitempty"`
	Blocked        []string     `json:"blocked,omitempty"` // rules of the target that are not met

	// Servers is filled in when the target has several hosts.
	Servers []ServerPlan `json:"servers,omitempty"`
	others  []*Plan

	manifest project.Manifest
	shared   []string
	dir      string
	export   string
}

// Discard removes the temporary folder of a plan made with source: git.
func (p *Plan) Discard() {
	if p != nil && p.export != "" {
		_ = os.RemoveAll(p.export)
	}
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
	case "drupal":
		return []string{"web/sites/default/files", "web/sites/default/settings.php"}
	case "cakephp":
		return []string{"config/app_local.php", "logs"}
	case "yii2":
		return []string{"runtime", "web/assets"}
	case "craftcms":
		return []string{".env", "storage", "web/cpresources"}
	case "node":
		return []string{".env"}
	}
	return nil
}

// SettingsFile is the file with server settings that a person must create in
// shared/ before the first deploy, or "" when the recipe needs none.
func SettingsFile(recipe string) string {
	switch recipe {
	case "laravel", "symfony", "codeigniter", "craftcms":
		return ".env"
	case "drupal":
		return "web/sites/default/settings.php"
	case "cakephp":
		return "config/app_local.php"
	}
	return ""
}

// PublicFolder is where the web server should point, inside the release.
func PublicFolder(recipe string) string {
	switch recipe {
	case "laravel", "symfony", "codeigniter":
		return "/public"
	case "drupal", "yii2", "craftcms":
		return "/web"
	case "cakephp":
		return "/webroot"
	}
	return ""
}

// Shared lists the paths kept between releases.
func Shared(c *config.Config) []string {
	if len(c.Shared) > 0 {
		return c.Shared
	}
	return DefaultShared(c.Recipe)
}

func hasPHPFiles(dir string) bool {
	found, _ := filepath.Glob(filepath.Join(dir, "*.php"))
	return len(found) > 0
}

// sparkMigrate fails when a migration does: CodeIgniter's own exit code says
// success even then, so its output is read as well.
const sparkMigrate = `s=0; out=$(php spark migrate --all 2>&1) || s=$?; echo "$out" >&2; case "$out" in *'Exception]'*|*'Error]'*) s=1;; esac; [ $s -eq 0 ]`

// requires reports whether composer.json asks for a package.
func requires(dir, name string) bool {
	var c struct {
		Require map[string]string `json:"require"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "composer.json"))
	return err == nil && json.Unmarshal(data, &c) == nil && c.Require[name] != ""
}

// live is false on the first deploy, when there may be no installed site for
// an application's own update command to work on.
func recipeCommands(c *config.Config, dir string, live bool) []Command {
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
	case "drupal":
		run = []string{composer}
		if live && requires(dir, "drush/drush") {
			run = append(run, "vendor/bin/drush updatedb --yes", "vendor/bin/drush cache:rebuild")
		}
	case "craftcms":
		run = []string{composer}
		if live {
			run = append(run, "php craft up --interactive=0")
		}
	case "cakephp":
		run = []string{composer}
		if hasPHPFiles(filepath.Join(dir, "config", "Migrations")) {
			run = append(run, "bin/cake migrations migrate")
		}
	case "yii2":
		run = []string{composer}
		if hasPHPFiles(filepath.Join(dir, "migrations")) {
			run = append(run, "php yii migrate --interactive=0")
		}
	case "node":
		run = []string{project.NodeInstall(dir)}
	case "php":
		if hasComposer(dir) {
			run = []string{composer}
		}
	}
	out := make([]Command, len(run))
	for i, r := range run {
		once := strings.Contains(r, "migrat") || strings.Contains(r, "updatedb") || strings.Contains(r, "craft up")
		out[i] = Command{Run: r, Source: "recipe", Once: once}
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

// backupScript is run on the server, from inside the new release.
//
//go:embed backup.php
var backupScript string

const restartWorkers = "php artisan queue:restart"

// Hooks returns the hooks that apply to this target.
func (s *Session) Hooks() config.Hooks { return s.Config.HooksFor(s.Target) }

// refreshCommands make the server notice that the live release changed. They
// run after a deploy and after a rollback.
func (s *Session) refreshCommands() []Command {
	if s.Target.FilesOnly() {
		return nil
	}
	var out []Command
	if s.Target.Reload != "" {
		out = append(out, Command{Run: s.Target.Reload, Source: "reload", Optional: true})
	}
	if s.Config.Recipe == "laravel" && RecipeSteps(s.Config) {
		out = append(out, Command{Run: restartWorkers, Source: "recipe", Optional: true,
			script: restartWorkers + " && { [ ! -d vendor/laravel/horizon ] || php artisan horizon:terminate; }"})
	}
	return out
}

// withBackup puts the database backup before the first migration, or before
// everything when the recipe does not migrate.
func (s *Session) withBackup(list []Command) []Command {
	if !s.Config.Backup || s.Target.FilesOnly() {
		return list
	}
	// The script confirms success in a marker file; see backup.php.
	backup := Command{Run: "back up the database", Source: "recipe", Once: true,
		script: "ok=$(mktemp) || exit 1\n" +
			"UPLOY_OK=\"$ok\" UPLOY_RECIPE=" + remote.Quote(s.Config.Recipe) + " UPLOY_BACKUPS=" + s.at("backups") +
			" UPLOY_KEEP=" + strconv.Itoa(s.Config.Keep()) + " php >&2 <<'UPLOY_PHP'\n" + backupScript + "UPLOY_PHP\n" +
			"code=1; [ -s \"$ok\" ] && code=0; rm -f \"$ok\"; [ $code -eq 0 ]"}
	at := 0
	if len(list) > 0 && strings.HasPrefix(list[0].Run, "composer ") {
		at = 1
	}
	return slices.Insert(list, at, backup)
}

// rules lists why this project may not be deployed to the target right now.
func (s *Session) rules(dir, commit string, dirty bool) []string {
	t := s.Target
	if t.Branch == "" && !t.RequireClean {
		return nil
	}
	if commit == "" {
		return []string{s.Name + " has branch or clean rules, and this folder has no git commit"}
	}
	var out []string
	if t.Branch != "" {
		if on := project.Branch(dir); on != t.Branch {
			if on == "" {
				on = "no branch"
			}
			out = append(out, s.Name+" only deploys from "+t.Branch+", and you are on "+on)
		}
	}
	if t.RequireClean && dirty {
		out = append(out, s.Name+" needs everything committed, and there are uncommitted changes")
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
	return &c
}

// Scan reads the local project according to the config.
func Scan(c *config.Config, dir string) (*project.Result, error) {
	exclude := c.Exclude
	// With composer running on the server there is no need to upload vendor.
	if c.Recipe == "php" && RecipeSteps(c) && hasComposer(dir) {
		exclude = append([]string{"/vendor"}, exclude...)
	}
	// Without a package manager on the server, the packages must be uploaded.
	if RecipeSteps(c) {
		exclude = append(append([]string{}, project.Installed(c.Recipe)...), exclude...)
	}
	root := dir
	if c.Publish != "" {
		root = filepath.Join(dir, filepath.FromSlash(c.Publish))
		if info, err := os.Lstat(root); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("the folder to publish, %s, is not there; run the build first", c.Publish)
		}
	}
	res, err := project.Scan(root, project.NewExcluder(c.Recipe, exclude, Shared(c)))
	if err == nil && c.NodeModules {
		err = needNodeFiles(res.Files)
	}
	return res, err
}

// newPlan compares the local project with one server.
func (s *Session) newPlan(dir string, local *project.Result, state *State) *Plan {
	c := s.Effective()
	own := s.Hooks()
	source := dir
	if local.Export != "" {
		source = local.Export
	}
	p := &Plan{
		Target: s.Name, Server: s.Target.Address(), Path: s.Target.Path, Previous: state.Current,
		Changes:        project.Compare(project.WithoutDatabases(s.Config.Recipe, state.Manifest), local.Files),
		Files:          len(local.Files),
		BeforeActivate: s.withBackup(append(append([]Command{}, recipeCommands(c, source, state.Current != "")...), hooks(own.BeforeActivate)...)),
		AfterActivate:  append(append([]Command{}, s.refreshCommands()...), hooks(own.AfterActivate)...),
		DeployFailed:   hooks(own.DeployFailed),
		AfterRollback:  hooks(own.AfterRollback),
		LocalAfter:     own.AfterDeployLocal,
		HealthCheck:    s.Target.HealthCheck,
		Secrets:        local.Secrets,
		Risky:          project.Risky(local.Files),
		Symlinks:       local.Symlinks,
		Approval:       s.Target.NeedsTypedApproval(),
		manifest:       local.Files,
		shared:         Shared(c),
		Method:         s.Target.Method,
		FilesOnly:      s.Target.FilesOnly(),
		dir:            local.Root,
		export:         local.Export,
		Adopting:       !s.Target.FilesOnly() && foreign(state.Current),
	}
	if c.NodeModules {
		p.BeforeActivate = slices.Insert(p.BeforeActivate, 0, s.nodePackages())
	}
	p.Partial = state.Partial
	// There is no live release to run these in before the first deploy.
	if p.Previous != "" {
		p.BeforeDeploy = hooks(own.BeforeDeploy)
	}
	// Send doubtful files again, whatever the old list says.
	for _, f := range state.Dirty {
		if _, ok := local.Files[f]; ok && !slices.Contains(p.Changes.Changed, f) {
			p.Changes.Changed = append(p.Changes.Changed, f)
		}
	}
	slices.Sort(p.Changes.Changed)
	p.Commit, p.Dirty = project.Git(dir)
	if local.Export != "" {
		p.Commit, p.Dirty, p.LeftOut = local.Commit, false, p.Dirty
	}
	p.Blocked = s.rules(dir, p.Commit, p.Dirty)
	for _, list := range [][]string{p.Changes.Added, p.Changes.Changed} {
		for _, f := range list {
			p.UploadBytes += local.Files[f].Size
		}
	}
	if file := SettingsFile(s.Config.Recipe); file != "" && !state.HasEnv {
		for _, sh := range p.shared {
			if strings.TrimSpace(sh) == file {
				p.MissingEnv, p.SettingsFile = true, file
			}
		}
	}
	// The ID covers everything an approval is meant to cover.
	blob, _ := json.Marshal([]any{p.Target, p.Server, s.Target.Port, p.Method, s.Target.StatePath, p.Path, p.Previous, p.Commit,
		p.manifest, p.shared, p.BeforeActivate, p.AfterActivate, p.HealthCheck,
		p.BeforeDeploy, p.DeployFailed, p.AfterRollback, p.LocalAfter, s.Target.Hosts})
	sum := sha256.Sum256(blob)
	p.ID = hex.EncodeToString(sum[:6])
	return p
}

// CheckNames refuses file names that the connection cannot handle, such as
// some that FTP servers reject or silently
// rename, before anything on the server is touched.
func (s *Session) CheckNames(files project.Manifest) error {
	if s.Target.Method == "cpanel" {
		for p := range files {
			if strings.Contains(p, ",") {
				return fmt.Errorf("cPanel cannot handle the comma in %q; rename or exclude the file", p)
			}
		}
		return nil
	}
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
