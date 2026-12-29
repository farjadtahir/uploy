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
	"slices"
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
	Publish      string             `yaml:"publish,omitempty"`      // upload only this folder
	Source       string             `yaml:"source,omitempty"`       // "git" deploys the current commit, not the folder
	NodeModules  bool               `yaml:"node_modules,omitempty"` // install Node packages on the server
	Backup       bool               `yaml:"database_backup,omitempty"`
	Exclude      []string           `yaml:"exclude,omitempty"`
	Shared       []string           `yaml:"shared,omitempty"`
	Import       []string           `yaml:"import,omitempty"` // files with shared tasks and hooks
	Tasks        map[string]Task    `yaml:"tasks,omitempty"`
	RecipeSteps  *bool              `yaml:"recipe_steps,omitempty"`
	Hooks        Hooks              `yaml:"hooks,omitempty"`
	Notify       []Notify           `yaml:"notify,omitempty"`
	Targets      map[string]*Target `yaml:"targets"`

	comments yaml.CommentMap
	written  *Config // as in the file, before imports and tasks
}

// Hooks are your own shell commands. Build and AfterDeployLocal run on this
// computer, the others on the server.
type Hooks struct {
	Build            []string `yaml:"build,omitempty"`
	BeforeDeploy     []string `yaml:"before_deploy,omitempty"`
	BeforeActivate   []string `yaml:"before_activate,omitempty"`
	AfterActivate    []string `yaml:"after_activate,omitempty"`
	DeployFailed     []string `yaml:"deploy_failed,omitempty"`
	AfterRollback    []string `yaml:"after_rollback,omitempty"`
	AfterDeployLocal []string `yaml:"after_deploy_local,omitempty"`
}

// HookNames lists the hooks in the order they run.
var HookNames = []string{"build", "before_deploy", "before_activate", "after_activate", "deploy_failed", "after_rollback", "after_deploy_local"}

// List returns the commands of one hook, so that they can be read or replaced.
func (h *Hooks) List(name string) *[]string {
	switch name {
	case "build":
		return &h.Build
	case "before_deploy":
		return &h.BeforeDeploy
	case "before_activate":
		return &h.BeforeActivate
	case "after_activate":
		return &h.AfterActivate
	case "deploy_failed":
		return &h.DeployFailed
	case "after_rollback":
		return &h.AfterRollback
	case "after_deploy_local":
		return &h.AfterDeployLocal
	}
	return nil
}

// OnServer reports whether any hook needs a shell on the server.
func (h Hooks) OnServer() bool {
	return len(h.BeforeDeploy)+len(h.BeforeActivate)+len(h.AfterActivate)+len(h.DeployFailed)+len(h.AfterRollback) > 0
}

// HooksFor returns the hooks of one target. A hook named on the target replaces
// the shared one, and an empty list turns it off.
func (c *Config) HooksFor(t *Target) Hooks {
	out := c.Hooks
	for name, list := range t.Hooks {
		if p := out.List(name); p != nil {
			*p = list
		}
	}
	return out
}

// Notify sends a message to a webhook, such as a Slack incoming webhook.
type Notify struct {
	URL     string   `yaml:"url"`               // may use ${VARIABLES}
	On      []string `yaml:"on,omitempty"`      // success, failure, rollback; all when empty
	Targets []string `yaml:"targets,omitempty"` // all when empty
}

// Events are what a notification can report.
var Events = []string{"success", "failure", "rollback"}

// ValidWebhook requires https, except for a service on this computer.
func ValidWebhook(s string) error {
	u, err := url.Parse(s)
	local := err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(u.Scheme == "http" && local)) {
		return errors.New("a webhook address must start with https://")
	}
	return nil
}

// SplitHost separates the optional user from an entry in hosts.
func SplitHost(entry, user string) (string, string) {
	if at := strings.LastIndex(entry, "@"); at >= 0 {
		return entry[:at], entry[at+1:]
	}
	return user, entry
}

// Target is one place to deploy to.
type Target struct {
	Method string `yaml:"method,omitempty"` // ssh (default), sftp, ftp, ftps or cpanel
	Host   string `yaml:"host,omitempty"`
	// Hosts lists several servers that get the same release, over ssh only.
	// The first one also runs database migrations.
	Hosts        []string `yaml:"hosts,omitempty"`
	Parallel     int      `yaml:"parallel,omitempty"` // connections when moving files
	User         string   `yaml:"user,omitempty"`
	Port         int      `yaml:"port,omitempty"`
	Path         string   `yaml:"path"`
	IdentityFile string   `yaml:"identity_file,omitempty"`
	Approval     string   `yaml:"approval,omitempty"`
	HealthCheck  string   `yaml:"health_check,omitempty"`
	StatePath    string   `yaml:"state_path,omitempty"`      // files-only methods
	PasswordEnv  string   `yaml:"password_env,omitempty"`    // ftp, ftps and cpanel (the API token)
	PasswordFile string   `yaml:"password_file,omitempty"`   // ftp, ftps and cpanel
	AllowPlain   bool     `yaml:"allow_plaintext,omitempty"` // required for ftp
	Reload       string   `yaml:"reload,omitempty"`          // run after the live release changes
	// Hooks replaces shared hooks, by name, for this target only.
	Hooks        map[string][]string `yaml:"hooks,omitempty"`
	Branch       string              `yaml:"branch,omitempty"`        // deploy only from this branch
	RequireClean bool                `yaml:"require_clean,omitempty"` // refuse uncommitted changes
}

// FilesOnly reports whether the host can move files but not run commands.
func (t *Target) FilesOnly() bool {
	return t.Method == "sftp" || t.Method == "ftp" || t.Method == "ftps" || t.Method == "cpanel"
}

// Label is Address for lists: it says how many more servers there are.
func (t *Target) Label() string {
	if len(t.Hosts) == 0 {
		return t.Address()
	}
	user, host := SplitHost(t.Hosts[0], t.User)
	if user != "" {
		host = user + "@" + host
	}
	if len(t.Hosts) > 1 {
		host += fmt.Sprintf(" +%d more", len(t.Hosts)-1)
	}
	return host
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
	// One colon, or one after a bracket, is a port. IPv6 addresses have more.
	if strings.Count(s, ":") == 1 || strings.Contains(s, "]:") {
		return errors.New("leave the port out of the host: use port, or set it for that host in ~/.ssh/config")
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

func pathError(t *Target) error {
	if t.FilesOnly() {
		return ValidFolder(t.Path)
	}
	return ValidPath(t.Path)
}

// userError allows FTP names such as user@domain, which SSH would not.
func userError(t *Target) error {
	if t.Method == "ftp" || t.Method == "ftps" {
		if strings.ContainsAny(t.User, "\r\n\x00") {
			return errors.New("that is not a valid user name")
		}
		return nil
	}
	return ValidUser(t.User)
}

// ValidFolder checks a path for a files-only host. UpLoy only touches files it
// uploaded there, so an account's top folder is allowed.
func ValidFolder(s string) error {
	if !strings.HasPrefix(s, "/") || strings.ContainsAny(s, "\n\r\x00") || (s != "/" && path.Clean(s) != strings.TrimRight(s, "/")) {
		return errors.New("use a full path such as /public_html, without '..' or line breaks")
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
	if err := c.assemble(file); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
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
	case "laravel", "symfony", "codeigniter", "drupal", "cakephp", "yii2", "craftcms", "wordpress", "php", "node", "static":
	default:
		return fmt.Errorf("recipe must be laravel, symfony, codeigniter, drupal, cakephp, yii2, craftcms, wordpress, php, node or static, not %q", c.Recipe)
	}
	if p := c.Publish; p != "" {
		if c.Recipe != "static" {
			return errors.New("publish only works with the static recipe")
		}
		if strings.HasPrefix(p, "/") || path.Clean(p) != p || p == "." || p == ".." || strings.HasPrefix(p, "../") || strings.ContainsAny(p, "\\\n\r\x00") {
			return fmt.Errorf("publish %q must be a folder inside the project, such as dist", p)
		}
	}
	if c.Source != "" && c.Source != "git" {
		return fmt.Errorf("source must be git or left out, not %q", c.Source)
	}
	if c.NodeModules && c.Recipe == "node" {
		return errors.New("the node recipe already installs packages; remove node_modules")
	}
	if c.NodeModules && slices.Contains(c.Shared, "node_modules") {
		return errors.New("node_modules: true manages that folder; remove node_modules from shared")
	}
	if c.Backup && c.Recipe != "laravel" && c.Recipe != "symfony" {
		return errors.New("database_backup works with the laravel and symfony recipes; for others use a before_activate hook")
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
	for i, n := range c.Notify {
		if !strings.Contains(n.URL, "${") {
			if err := ValidWebhook(n.URL); err != nil {
				return fmt.Errorf("notify %d: %w", i+1, err)
			}
		}
		for _, on := range n.On {
			if !slices.Contains(Events, on) {
				return fmt.Errorf("notify %d: %q is not an event; use %s", i+1, on, strings.Join(Events, ", "))
			}
		}
		for _, target := range n.Targets {
			if _, ok := c.Targets[target]; !ok {
				return fmt.Errorf("notify %d: there is no target called %q", i+1, target)
			}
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
		switch t.Method {
		case "", "ssh", "sftp", "ftps", "cpanel":
		case "ftp":
			if !t.AllowPlain {
				return fmt.Errorf("target %s: plain FTP sends the password unencrypted; use ftps or sftp, or add allow_plaintext: true", name)
			}
		default:
			return fmt.Errorf("target %s: method must be ssh, sftp, ftps, ftp or cpanel", name)
		}
		if len(t.Hosts) > 0 {
			if t.Host != "" {
				return fmt.Errorf("target %s: use host or hosts, not both", name)
			}
			if t.FilesOnly() {
				return fmt.Errorf("target %s: several hosts need ssh", name)
			}
		}
		if t.Parallel < 0 || t.Parallel > 10 {
			return fmt.Errorf("target %s: parallel must be between 1 and 10", name)
		}
		for hook := range t.Hooks {
			if (&Hooks{}).List(hook) == nil {
				return fmt.Errorf("target %s: there is no hook called %q; the hooks are %s", name, hook, strings.Join(HookNames, ", "))
			}
		}
		if t.FilesOnly() && c.Recipe == "node" {
			return fmt.Errorf("target %s uses %s, but a Node app needs ssh to install packages and restart", name, t.Method)
		}
		if t.FilesOnly() && c.HooksFor(t).OnServer() {
			return fmt.Errorf("target %s uses %s, which cannot run the server hooks in this file", name, t.Method)
		}
		if t.FilesOnly() && (c.Backup || c.NodeModules || t.Reload != "") {
			return fmt.Errorf("target %s uses %s, which cannot run database_backup, node_modules or reload on the server", name, t.Method)
		}
		if strings.ContainsAny(t.Reload+t.Branch, "\n\r\x00") {
			return fmt.Errorf("target %s: reload and branch must each be a single line", name)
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

// TaskNames returns task names in a stable order.
func (c *Config) TaskNames() []string {
	names := make([]string, 0, len(c.Tasks))
	for n := range c.Tasks {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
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
	t.Hosts = slices.Clone(original.Hosts)
	var missing []string
	fields := []*string{&t.Host, &t.User, &t.Path, &t.IdentityFile, &t.HealthCheck, &t.StatePath}
	for i := range t.Hosts {
		fields = append(fields, &t.Hosts[i])
	}
	for _, field := range fields {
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
	if len(t.Hosts) > 0 {
		seen := map[string]bool{}
		for _, entry := range t.Hosts {
			user, host := SplitHost(entry, t.User)
			if err := ValidHost(host); err != nil && hostPattern.MatchString(host) {
				return nil, fmt.Errorf("target %s, hosts: %q: %w", name, entry, err)
			}
			if ValidHost(host) != nil || ValidUser(user) != nil {
				return nil, fmt.Errorf("target %s, hosts: %q is not a host or user@host", name, entry)
			}
			if seen[user+"@"+host] {
				return nil, fmt.Errorf("target %s, hosts: %q is listed twice", name, entry)
			}
			seen[user+"@"+host] = true
		}
		// The first server stands for the target where one name is needed.
		t.User, t.Host = SplitHost(t.Hosts[0], t.User)
	}
	for label, err := range map[string]error{"host": ValidHost(t.Host), "user": userError(&t), "path": pathError(&t), "health_check": ValidURL(t.HealthCheck)} {
		if err != nil {
			return nil, fmt.Errorf("target %s, %s: %w", name, label, err)
		}
	}
	if t.StatePath != "" {
		err := ValidFolder(t.StatePath)
		if err == nil && path.Clean(t.StatePath) == "/" {
			err = errors.New("give the state its own folder")
		}
		if err != nil {
			return nil, fmt.Errorf("target %s, state_path: %w", name, err)
		}
		t.StatePath = path.Clean(t.StatePath)
	}
	if t.Method == "cpanel" {
		if p := path.Clean(t.Path); p == "/" || p == "/public_html" || strings.HasPrefix(p, "/public_html/") {
			return nil, fmt.Errorf("target %s, path: cpanel needs the full path, such as /home/USER/public_html", name)
		}
	}
	if (t.Method == "ftp" || t.Method == "ftps" || t.Method == "cpanel") && t.User == "" {
		return nil, fmt.Errorf("target %s: %s needs a user", name, t.Method)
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
	data, err := yaml.MarshalWithOptions(c.forSaving(), opts...)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(data, []byte("#")) {
		data = append([]byte("# UpLoy configuration. Safe to commit: keep passwords and keys out of this file.\n"), data...)
	}
	return os.WriteFile(file, data, 0o644)
}
