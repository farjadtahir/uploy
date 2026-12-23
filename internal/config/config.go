// Package config reads, checks and writes uploy.yaml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
)

// File is the default config file name.
const File = "uploy.yaml"

// Config is the content of uploy.yaml.
type Config struct {
	Project      string             `yaml:"project"`
	Recipe       string             `yaml:"recipe"`
	KeepReleases int                `yaml:"keep_releases,omitempty"`
	Exclude      []string           `yaml:"exclude,omitempty"`
	Shared       []string           `yaml:"shared,omitempty"`
	RecipeSteps  *bool              `yaml:"recipe_steps,omitempty"`
	Hooks        Hooks              `yaml:"hooks,omitempty"`
	Targets      map[string]*Target `yaml:"targets"`

	comments yaml.CommentMap
}

// Hooks are shell commands. Build runs on this computer, the others on the server.
type Hooks struct {
	Build          []string `yaml:"build,omitempty"`
	BeforeActivate []string `yaml:"before_activate,omitempty"`
	AfterActivate  []string `yaml:"after_activate,omitempty"`
}

// Target is one place to deploy to.
type Target struct {
	Host         string `yaml:"host"`
	User         string `yaml:"user,omitempty"`
	Port         int    `yaml:"port,omitempty"`
	Path         string `yaml:"path"`
	IdentityFile string `yaml:"identity_file,omitempty"`
	Approval     string `yaml:"approval,omitempty"`
	HealthCheck  string `yaml:"health_check,omitempty"`
}

// NeedsTypedApproval reports whether the target name must be typed to deploy.
func (t *Target) NeedsTypedApproval() bool { return t.Approval == "required" }

// Address is user@host for display and ssh.
func (t *Target) Address() string {
	if t.User != "" {
		return t.User + "@" + t.Host
	}
	return t.Host
}

var (
	namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9_\[][A-Za-z0-9_.:%\[\]-]*$`)
	userPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*\$?$`)
	envPattern  = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
)

// ValidName checks a project or target name.
func ValidName(s string) error {
	if !namePattern.MatchString(s) {
		return errors.New("use letters, numbers, dots, dashes or underscores")
	}
	return nil
}

// ValidHost checks a host name, address or ssh alias.
func ValidHost(s string) error {
	if !hostPattern.MatchString(s) {
		return errors.New("enter a host name, IP address or SSH alias")
	}
	return nil
}

// ValidUser checks an SSH user name. Empty is allowed.
func ValidUser(s string) error {
	if s != "" && !userPattern.MatchString(s) {
		return errors.New("that is not a valid user name")
	}
	return nil
}

// ValidPath rejects server paths that are relative or dangerously broad.
func ValidPath(s string) error {
	if !strings.HasPrefix(s, "/") {
		return errors.New("use an absolute path, such as /var/www/app")
	}
	if strings.ContainsAny(s, "\n\r\x00") || path.Clean(s) != strings.TrimRight(s, "/") {
		return errors.New("remove '..', '.', repeated slashes and line breaks from the path")
	}
	if strings.Count(path.Clean(s), "/") < 2 {
		return errors.New("the path is too broad; use a folder such as /var/www/app")
	}
	return nil
}

// ValidURL checks an optional health check address.
func ValidURL(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("enter a full address starting with https://")
	}
	return nil
}

// Load reads and validates a config file.
func Load(file string) (*Config, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	c := &Config{comments: yaml.CommentMap{}}
	if err := yaml.UnmarshalWithOptions(data, c, yaml.Strict(), yaml.CommentToMap(c.comments)); err != nil {
		return nil, fmt.Errorf("%s has a mistake:\n%s", file, yaml.FormatError(err, false, true))
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return c, nil
}

// Validate checks every setting before anything connects anywhere.
func (c *Config) Validate() error {
	if err := ValidName(c.Project); err != nil {
		return fmt.Errorf("project: %w", err)
	}
	switch c.Recipe {
	case "laravel", "php", "static":
	default:
		return fmt.Errorf("recipe must be laravel, php or static, not %q", c.Recipe)
	}
	if c.KeepReleases < 0 || c.KeepReleases == 1 {
		return errors.New("keep_releases must be at least 2 so that rollback works")
	}
	for _, s := range c.Shared {
		if s == "" || strings.HasPrefix(s, "/") || path.Clean(s) != s || s == "." || s == ".." ||
			strings.HasPrefix(s, "../") || strings.ContainsAny(s, "\n\r\x00") {
			return fmt.Errorf("shared path %q must be a simple path inside the project", s)
		}
	}
	for _, e := range c.Exclude {
		if _, err := path.Match(strings.Trim(e, "/"), "x"); err != nil {
			return fmt.Errorf("exclude pattern %q is not valid", e)
		}
	}
	for _, name := range c.TargetNames() {
		t := c.Targets[name]
		if t == nil {
			return fmt.Errorf("target %s is empty", name)
		}
		if err := ValidName(name); err != nil {
			return fmt.Errorf("target name %q: %w", name, err)
		}
		if t.Approval != "" && t.Approval != "required" {
			return fmt.Errorf("target %s: approval must be \"required\" or left out", name)
		}
		if t.Port < 0 || t.Port > 65535 {
			return fmt.Errorf("target %s: port must be between 1 and 65535", name)
		}
	}
	return nil
}

// TargetNames returns target names in a stable order.
func (c *Config) TargetNames() []string {
	names := make([]string, 0, len(c.Targets))
	for n := range c.Targets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Resolve returns a copy of a target with ${VARIABLES} filled in and checked.
func (c *Config) Resolve(name string) (*Target, error) {
	original, ok := c.Targets[name]
	if !ok {
		if len(c.Targets) == 0 {
			return nil, errors.New("no targets yet; add one with: uploy target add")
		}
		return nil, fmt.Errorf("there is no target called %q; you have: %s", name, strings.Join(c.TargetNames(), ", "))
	}
	t := *original
	var missing []string
	for _, field := range []*string{&t.Host, &t.User, &t.Path, &t.IdentityFile, &t.HealthCheck} {
		*field = envPattern.ReplaceAllStringFunc(*field, func(m string) string {
			key := envPattern.FindStringSubmatch(m)[1]
			v, ok := os.LookupEnv(key)
			if !ok {
				missing = append(missing, key)
			}
			return v
		})
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("set these environment variables first: %s", strings.Join(missing, ", "))
	}
	for label, err := range map[string]error{"host": ValidHost(t.Host), "user": ValidUser(t.User), "path": ValidPath(t.Path), "health_check": ValidURL(t.HealthCheck)} {
		if err != nil {
			return nil, fmt.Errorf("target %s, %s: %w", name, label, err)
		}
	}
	t.Path = path.Clean(t.Path)
	return &t, nil
}

// Keep is how many releases stay on the server.
func (c *Config) Keep() int {
	if c.KeepReleases == 0 {
		return 5
	}
	return c.KeepReleases
}

// Save writes the config, keeping existing comments.
func (c *Config) Save(file string) error {
	var opts []yaml.EncodeOption
	opts = append(opts, yaml.Indent(2), yaml.IndentSequence(true))
	if len(c.comments) > 0 {
		opts = append(opts, yaml.WithComment(c.comments))
	}
	data, err := yaml.MarshalWithOptions(c, opts...)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(data, []byte("#")) {
		data = append([]byte("# UpLoy configuration. Safe to commit: keep passwords and keys out of this file.\n"), data...)
	}
	return os.WriteFile(file, data, 0o644)
}
