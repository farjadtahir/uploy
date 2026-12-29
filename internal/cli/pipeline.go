package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/farjadtahir/uploy/internal/config"
)

// latestRelease is what a development build writes into a pipeline.
const latestRelease = "0.11.0"

var (
	releaseVersion = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	configVariable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
)

// pipeline is what a CI job needs to deploy one target.
type pipeline struct {
	name, version  string
	protected, ssh bool
	composer, pnpm bool
	node, symfony  bool
	variables      []string // ${NAMES} used by the target
	hidden         []string // ${NAMES} in webhook addresses, stored as secrets
	password       string   // variable holding the FTP password
	onPush         string   // branch whose pushes deploy, if asked for
}

func newPipeline(c *config.Config, dir, name, version string) (*pipeline, error) {
	t, ok := c.Targets[name]
	if !ok {
		return nil, fail("See them with: uploy target list", "there is no target called %q", name)
	}
	if !releaseVersion.MatchString(version) {
		version = latestRelease
	}
	ftp := t.Method == "ftp" || t.Method == "ftps" || t.Method == "cpanel"
	p := &pipeline{name: name, version: version, protected: t.NeedsTypedApproval(), ssh: !ftp, symfony: c.Recipe == "symfony"}
	if ftp {
		if t.PasswordEnv == "" || !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(t.PasswordEnv) {
			return nil, fail("Add a line such as password_env: DEPLOY_SECRET to the target in uploy.yaml.",
				"a pipeline cannot type a password or token, so the target needs password_env")
		}
		p.password = t.PasswordEnv
	}
	for _, field := range append([]string{t.Host, t.User, t.Path, t.IdentityFile, t.HealthCheck, t.StatePath}, t.Hosts...) {
		for _, m := range configVariable.FindAllStringSubmatch(field, -1) {
			if !slices.Contains(p.variables, m[1]) {
				p.variables = append(p.variables, m[1])
			}
		}
	}
	for _, n := range c.Notify {
		for _, m := range configVariable.FindAllStringSubmatch(n.URL, -1) {
			if !slices.Contains(p.hidden, m[1]) {
				p.hidden = append(p.hidden, m[1])
			}
		}
	}
	// A name used in both places is kept secret.
	p.variables = slices.DeleteFunc(p.variables, func(v string) bool { return slices.Contains(p.hidden, v) })
	sort.Strings(p.variables)
	sort.Strings(p.hidden)
	builds := strings.Join(c.HooksFor(t).Build, "\n")
	p.pnpm = strings.Contains(builds, "pnpm")
	p.node = p.pnpm || strings.Contains(builds, "npm") || strings.Contains(builds, "yarn")
	// Without a shell on the server, dependencies are installed here and uploaded.
	if _, err := os.Stat(filepath.Join(dir, "composer.json")); err == nil && t.FilesOnly() {
		p.composer = true
	}
	return p, nil
}

// branchName allows ordinary git branch names, and nothing that would change
// the meaning of the workflow file or match more than one branch.
var branchName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._/-]*$`)

// deployOnPush lets a push start the deploy. Protected targets keep the manual
// start, so that a merge cannot put them live.
func (p *pipeline) deployOnPush(t *config.Target, branch string) error {
	switch {
	case !branchName.MatchString(branch):
		return fail("Give one branch name, such as --on-push main.", "%q is not a branch name", branch)
	case p.protected:
		return fail("Start protected targets by hand, or choose another target.", "%s is protected, so a push will not deploy it", p.name)
	case t.Branch != "" && t.Branch != branch:
		return fail("Use --on-push "+t.Branch+", or change branch in uploy.yaml.", "%s only deploys from %s", p.name, t.Branch)
	}
	p.onPush = branch
	return nil
}

func (p *pipeline) deploy() string {
	cmd := "uploy deploy " + p.name + " --yes --rollback-on-failure"
	if p.protected {
		cmd += " --confirm " + p.name
	}
	return cmd
}

// install downloads a fixed release and checks it before it is used.
func (p *pipeline) install() []string {
	file := "uploy_" + p.version + "_linux_amd64.tar.gz"
	base := "https://github.com/farjadtahir/uploy/releases/download/v" + p.version
	return []string{
		`dir=$(mktemp -d) && cd "$dir"`,
		"curl -fsSLO " + base + "/" + file,
		"curl -fsSLO " + base + "/SHA256SUMS",
		"grep ' " + file + "$' SHA256SUMS | sha256sum -c -",
		"tar -xzf " + file + " ./uploy",
	}
}

// keys writes the SSH key and the server's known key. Host checking stays on.
var keys = []string{
	"install -m 700 -d ~/.ssh",
	`(umask 077; printf '%s\n' "$SSH_PRIVATE_KEY" > ~/.ssh/id_ed25519)`,
	`printf '%s\n' "$SSH_KNOWN_HOSTS" >> ~/.ssh/known_hosts`,
}

const composerInstall = "composer install --no-dev --no-interaction --optimize-autoloader"

func (p *pipeline) github() string {
	b := &strings.Builder{}
	line := func(format string, a ...any) { fmt.Fprintf(b, format+"\n", a...) }
	block := func(lines []string) {
		line("        run: |")
		for _, l := range lines {
			line("          %s", l)
		}
	}
	if p.onPush == "" {
		line("# Written by UpLoy. Start it from the Actions tab.")
	} else {
		line("# Written by UpLoy. Runs on every push to %s, or from the Actions tab.", p.onPush)
	}
	line("name: Deploy %s", p.name)
	line("on:")
	line("  workflow_dispatch:")
	if p.onPush == "" {
		line("  # To deploy on every push as well, add:")
		line("  # push:")
		line("  #   branches: [main]")
	} else {
		line("  push:")
		line("    branches: [%q]", p.onPush)
	}
	line("permissions:")
	line("  contents: read")
	line("concurrency: deploy-%s", p.name)
	line("jobs:")
	line("  deploy:")
	line("    runs-on: ubuntu-latest")
	line("    # Add required reviewers to this environment to have a person approve each run.")
	line("    environment: %s", p.name)
	line("    steps:")
	line("      - uses: actions/checkout@v5")
	line("      - name: Install UpLoy")
	block(append(p.install(), `echo "$dir" >> "$GITHUB_PATH"`))
	if p.ssh {
		line("      - name: Set up SSH")
		line("        env:")
		line("          SSH_PRIVATE_KEY: ${{ secrets.SSH_PRIVATE_KEY }}")
		line("          SSH_KNOWN_HOSTS: ${{ secrets.SSH_KNOWN_HOSTS }}")
		block(keys)
	}
	if p.pnpm {
		line("      - run: corepack enable")
	}
	if p.composer {
		line("      - name: Install PHP packages")
		if p.symfony {
			line("        env:")
			line("          APP_ENV: prod")
		}
		line("        run: %s", composerInstall)
	}
	line("      - name: Deploy")
	if len(p.variables) > 0 || len(p.hidden) > 0 || p.password != "" {
		line("        env:")
		for _, v := range p.variables {
			line("          %s: ${{ vars.%s }}", v, v)
		}
		for _, v := range p.hidden {
			line("          %s: ${{ secrets.%s }}", v, v)
		}
		if p.password != "" {
			line("          %s: ${{ secrets.%s }}", p.password, p.password)
		}
	}
	line("        run: %s", p.deploy())
	return b.String()
}

func (p *pipeline) gitlab() string {
	b := &strings.Builder{}
	line := func(format string, a ...any) { fmt.Fprintf(b, format+"\n", a...) }
	step := func(cmd string) {
		line("    - |")
		line("      %s", cmd)
	}
	image := "debian:bookworm"
	if p.node {
		image = "node:22-bookworm"
	}
	packages := "ca-certificates curl git openssh-client"
	if p.composer {
		packages += " composer unzip php-cli php-curl php-mbstring php-xml"
	}
	line("# Written by UpLoy. Start it with the play button on the pipeline.")
	line("deploy_%s:", p.name)
	line("  stage: deploy")
	line("  image: %s", image)
	line("  when: manual")
	line("  resource_group: %s", p.name)
	line("  environment: %s", p.name)
	line("  script:")
	step("apt-get update -qq && apt-get install -y -qq " + packages + " > /dev/null")
	step(`project="$PWD"`)
	for _, c := range p.install() {
		step(c)
	}
	step(`export PATH="$dir:$PATH" && cd "$project"`)
	if p.ssh {
		for _, c := range keys {
			step(c)
		}
	}
	if p.pnpm {
		step("corepack enable")
	}
	if p.composer {
		if p.symfony {
			step("APP_ENV=prod " + composerInstall)
		} else {
			step("COMPOSER_ALLOW_SUPERUSER=1 " + composerInstall)
		}
	}
	step(p.deploy())
	return b.String()
}

// secrets lists what has to be stored in the CI service.
func (p *pipeline) secrets() [][2]string {
	var rows [][2]string
	if p.ssh {
		rows = append(rows,
			[2]string{"SSH_PRIVATE_KEY", "a key made only for deploys"},
			[2]string{"SSH_KNOWN_HOSTS", "the output of ssh-keyscan for every server, after you check it"})
	}
	if p.password != "" {
		rows = append(rows, [2]string{p.password, "the FTP password or cPanel API token"})
	}
	for _, v := range p.variables {
		rows = append(rows, [2]string{v, "variable used in uploy.yaml"})
	}
	for _, v := range p.hidden {
		rows = append(rows, [2]string{v, "webhook address: store it as a secret"})
	}
	return rows
}

func (a *app) ciCmd() error {
	const usage = "Use: uploy ci github <target> [--on-push <branch>]  or  uploy ci gitlab <target>"
	if len(a.args) != 2 || (a.args[0] != "github" && a.args[0] != "gitlab") {
		return fail(usage, "say which service and which target")
	}
	service, name := a.args[0], a.args[1]
	c, err := a.load()
	if err != nil {
		return err
	}
	dir := a.projectDir()
	p, err := newPipeline(c, dir, name, Version)
	if err != nil {
		return err
	}
	if a.o.onPush != "" {
		if service != "github" {
			return fail(usage, "--on-push works with github only")
		}
		if err := p.deployOnPush(c.Targets[name], a.o.onPush); err != nil {
			return err
		}
	}
	file, text := filepath.Join(dir, ".github", "workflows", "deploy-"+name+".yml"), p.github()
	include := ""
	if service == "gitlab" {
		file, text = filepath.Join(dir, ".gitlab-ci.yml"), p.gitlab()
		if _, err := os.Lstat(file); err == nil {
			include = ".gitlab/uploy-" + name + ".yml"
			file = filepath.Join(dir, filepath.FromSlash(include))
		}
	}
	u := a.ui
	if a.o.dryRun {
		fmt.Print(text)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if os.IsExist(err) {
		return fail("Delete or rename it first, or see the new one with --dry-run.", "%s already exists, so nothing was changed", file)
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	u.Header("ci", name)
	u.Success("Created " + file)
	if include != "" {
		u.Println()
		u.Println("  Add this to .gitlab-ci.yml:")
		u.Println("    include: " + include)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		u.Println()
		u.Println("  " + u.Yellow("!") + " The pipeline belongs at the top of the repository, and this folder is not it.")
	}
	if rows := p.secrets(); len(rows) > 0 {
		u.Section("Store these in your CI settings")
		u.KeyValues(rows)
	}
	u.Println()
	if p.onPush == "" {
		u.Hint("Commit uploy.yaml and the new file, then start the pipeline by hand.")
	} else {
		u.Hint("Store the settings above first: the next push to " + p.onPush + " deploys.")
	}
	u.Println()
	if a.o.json {
		return a.emit(map[string]any{"created": file, "secrets": p.secrets()})
	}
	return nil
}
