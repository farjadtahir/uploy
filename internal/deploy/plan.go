package deploy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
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

// Shared lists the paths kept between releases.
func Shared(c *config.Config) []string {
	if len(c.Shared) > 0 || c.Recipe != "laravel" {
		return c.Shared
	}
	return []string{"storage", ".env"}
}

func recipeCommands(c *config.Config, dir string) []Command {
	if !RecipeSteps(c) {
		return nil
	}
	var run []string
	composer := "composer install --no-dev --no-interaction --optimize-autoloader"
	switch c.Recipe {
	case "laravel":
		run = []string{composer, "php artisan migrate --force", "php artisan config:cache", "php artisan route:cache", "php artisan view:cache"}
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

// Scan reads the local project according to the config.
func Scan(c *config.Config, dir string) (*project.Result, error) {
	exclude := c.Exclude
	// With composer running on the server there is no need to upload vendor.
	if c.Recipe == "php" && RecipeSteps(c) && hasComposer(dir) {
		exclude = append([]string{"/vendor"}, exclude...)
	}
	recipe := c.Recipe
	if recipe == "laravel" && !RecipeSteps(c) {
		exclude = append([]string{"/storage", "/bootstrap/cache/*.php", "/public/storage", "/public/hot"}, exclude...)
		recipe = "" // without composer on the server, vendor must be uploaded
	}
	return project.Scan(dir, project.NewExcluder(recipe, exclude, Shared(c)))
}

// NewPlan compares the local project with the server.
func (s *Session) NewPlan(dir string, local *project.Result, state *State) *Plan {
	p := &Plan{
		Target: s.Name, Server: s.Target.Address(), Path: s.Target.Path, Previous: state.Current,
		Changes:        project.Compare(state.Manifest, local.Files),
		Files:          len(local.Files),
		BeforeActivate: append(append([]Command{}, recipeCommands(s.Config, dir)...), hooks(s.Config.Hooks.BeforeActivate)...),
		AfterActivate:  hooks(s.Config.Hooks.AfterActivate),
		HealthCheck:    s.Target.HealthCheck,
		Secrets:        local.Secrets,
		Symlinks:       local.Symlinks,
		Approval:       s.Target.NeedsTypedApproval(),
		manifest:       local.Files,
		shared:         Shared(s.Config),
		dir:            dir,
	}
	p.Commit, p.Dirty = project.Git(dir)
	for _, list := range [][]string{p.Changes.Added, p.Changes.Changed} {
		for _, f := range list {
			p.UploadBytes += local.Files[f].Size
		}
	}
	if s.Config.Recipe == "laravel" && !state.HasEnv {
		for _, sh := range p.shared {
			p.MissingEnv = p.MissingEnv || strings.TrimSpace(sh) == ".env"
		}
	}
	// The ID covers everything an approval is meant to cover.
	blob, _ := json.Marshal([]any{p.Target, p.Server, s.Target.Port, p.Path, p.Previous, p.Commit,
		p.manifest, p.shared, p.BeforeActivate, p.AfterActivate, p.HealthCheck})
	sum := sha256.Sum256(blob)
	p.ID = hex.EncodeToString(sum[:6])
	return p
}
