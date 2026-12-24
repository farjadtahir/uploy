package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/project"
	"github.com/farjadtahir/uploy/internal/ui"
)

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

func (a *app) asking() bool { return a.ui.Interactive() && !a.o.yes && !a.o.json && !a.o.quiet }

func (a *app) initCmd() error {
	file := a.configPath()
	if _, err := os.Stat(file); err == nil {
		return fail("Add a target with: uploy target add", "%s already exists, so nothing was changed", file)
	}
	dir, err := filepath.Abs(a.projectDir())
	if err != nil {
		return err
	}
	recipe, reason := project.Detect(dir)
	name := strings.Trim(unsafeName.ReplaceAllString(filepath.Base(dir), "-"), "-._")
	if name == "" {
		name = "app"
	}
	if a.o.name != "" {
		name = a.o.name
	}
	if a.o.recipe != "" {
		recipe = a.o.recipe
	}
	u := a.ui
	u.Header("init", "")
	if a.o.recipe == "" {
		u.Info("Detected " + u.Bold(recipe) + u.Dim(" · "+reason))
		u.Println()
	}
	if a.asking() {
		if name, err = u.Ask("Project name", "", name, config.ValidName); err != nil {
			return err
		}
		if a.o.recipe == "" {
			opts := []ui.Option{
				{Value: "laravel", Label: "Laravel", Note: "composer, migrations, caches"},
				{Value: "symfony", Label: "Symfony", Note: "composer, migrations, keeps logs"},
				{Value: "codeigniter", Label: "CodeIgniter", Note: "composer, migrations, keeps writable"},
				{Value: "drupal", Label: "Drupal", Note: "composer, database updates, keeps files"},
				{Value: "cakephp", Label: "CakePHP", Note: "composer, migrations, keeps logs"},
				{Value: "yii2", Label: "Yii 2", Note: "composer, migrations, keeps runtime"},
				{Value: "craftcms", Label: "Craft CMS", Note: "composer, craft up, keeps storage"},
				{Value: "node", Label: "Node.js app", Note: "npm on the server, SSH only"},
				{Value: "wordpress", Label: "WordPress", Note: "keeps wp-config.php and uploads"},
				{Value: "php", Label: "PHP", Note: "composer when composer.json exists"},
				{Value: "static", Label: "Static", Note: "upload files only"},
			}
			def := 0
			for i, o := range opts {
				if o.Value == recipe {
					def = i
				}
			}
			if recipe, err = u.Select("Project type", opts, def); err != nil {
				return err
			}
		}
	}
	c := &config.Config{Project: name, Recipe: recipe, Targets: map[string]*config.Target{}}
	if recipe != "wordpress" {
		c.Shared = deploy.DefaultShared(recipe)
	}
	if recipe == "static" {
		if folder, build := project.Frontend(dir); folder != "" {
			c.Publish, c.Hooks.Build = folder, []string{build}
			u.Info("Only the " + u.Bold(folder) + " folder will be uploaded, after: " + build)
			u.Println()
		}
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if a.o.dryRun {
		u.Info(fmt.Sprintf("Dry run: %s was not written (project %s, type %s)", file, name, recipe))
		return nil
	}
	if err := c.Save(file); err != nil {
		return err
	}
	u.Success("Created " + file)
	u.Println()
	if a.asking() {
		add, err := u.Confirm("Add a server to deploy to now?", true)
		if err != nil {
			return err
		}
		if add {
			u.Println()
			return a.addTarget(c, "")
		}
	}
	u.Hint("Next: uploy target add staging")
	u.Println()
	if a.o.json {
		return a.emit(map[string]string{"created": file, "project": name, "recipe": recipe})
	}
	return nil
}

func (a *app) targetCmd() error {
	sub := "list"
	if len(a.args) > 0 {
		sub, a.args = a.args[0], a.args[1:]
	}
	c, err := a.load()
	if err != nil {
		return err
	}
	name := ""
	if len(a.args) > 0 {
		name = a.args[0]
	}
	switch sub {
	case "add":
		a.ui.Header("target add", "")
		return a.addTarget(c, name)
	case "list":
		if a.o.json {
			return a.emit(c.Targets)
		}
		a.ui.Header("targets", c.Project)
		if len(c.Targets) == 0 {
			a.ui.Hint("Add one with: uploy target add")
		} else {
			a.targetTable(c)
		}
		a.ui.Println()
		return nil
	case "remove":
		if _, ok := c.Targets[name]; !ok {
			return fail("See them with: uploy target list", "there is no target called %q", name)
		}
		if a.o.dryRun {
			a.ui.Info("Dry run: " + name + " was not removed")
			return nil
		}
		if !a.o.yes {
			if !a.asking() {
				return fail("Add --yes to remove it.", "removing a target needs confirmation")
			}
			ok, err := a.ui.Confirm("Remove "+name+" from "+a.configPath()+"? Nothing on the server changes.", false)
			if err != nil || !ok {
				return err
			}
		}
		delete(c.Targets, name)
		if err := c.Save(a.configPath()); err != nil {
			return err
		}
		a.ui.Success("Removed " + name)
		if a.o.json {
			return a.emit(map[string]string{"removed": name})
		}
		return nil
	}
	return fail("Use: uploy target add | list | remove", "unknown target command %q", sub)
}

func (a *app) targetTable(c *config.Config) {
	var rows [][]string
	for _, n := range c.TargetNames() {
		t := c.Targets[n]
		approval := ""
		if t.NeedsTypedApproval() {
			approval = "protected"
		}
		rows = append(rows, []string{n, t.Address(), t.Path, approval})
	}
	a.ui.Table([]string{"TARGET", "SERVER", "FOLDER", ""}, rows, func(_, col int, s string) string {
		switch col {
		case 0:
			return a.ui.Accent(s)
		case 3:
			return a.ui.Yellow(s)
		}
		return s
	})
}

func (a *app) addTarget(c *config.Config, name string) error {
	u := a.ui
	asking := a.asking()
	t := &config.Target{Host: a.o.host, User: a.o.user, Port: a.o.port, Path: a.o.path,
		IdentityFile: a.o.identity, Approval: a.o.approval, HealthCheck: a.o.health,
		Method: a.o.method, AllowPlain: a.o.allowPlain}
	// With enough flags, nothing is asked.
	if name != "" && t.Host != "" && t.Path != "" {
		asking = false
	}
	free := func(s string) error {
		if _, taken := c.Targets[s]; taken {
			return errors.New("that target already exists")
		}
		return config.ValidName(s)
	}
	var err error
	if asking {
		if name == "" {
			def := "staging"
			if _, ok := c.Targets[def]; ok {
				def = "production"
			}
			if name, err = u.Ask("Target name", "", def, free); err != nil {
				return err
			}
		}
		if t.Method == "" {
			method, err := u.Select("How do you connect?", []ui.Option{
				{Value: "ssh", Label: "SSH", Note: "full features"},
				{Value: "sftp", Label: "SFTP", Note: "files only, encrypted"},
				{Value: "ftps", Label: "FTPS", Note: "files only, encrypted"},
				{Value: "ftp", Label: "FTP", Note: "files only, not encrypted"},
				{Value: "cpanel", Label: "cPanel API", Note: "files only, API token, experimental"},
			}, 0)
			if err != nil {
				return err
			}
			t.Method = method
		}
		if t.Method == "ftp" && !t.AllowPlain {
			ok, err := u.Confirm("FTP sends your password unencrypted. Use it anyway?", false)
			if err != nil {
				return err
			}
			if !ok {
				return ui.ErrCancelled
			}
			t.AllowPlain = true
		}
		if t.Host == "" {
			answer, err := u.Ask("Server", "host or user@host", "", func(s string) error {
				usr, host := splitUser(s)
				if err := config.ValidUser(usr); err != nil {
					return err
				}
				return config.ValidHost(host)
			})
			if err != nil {
				return err
			}
			if usr, host := splitUser(answer); usr != "" {
				t.User, t.Host = usr, host
			} else {
				t.Host = host
			}
		}
		ftp := t.Method == "ftp" || t.Method == "ftps"
		label := "FTP user name"
		if t.Method == "cpanel" {
			label = "cPanel user name"
		}
		if (ftp || t.Method == "cpanel") && t.User == "" {
			if t.User, err = u.Ask(label, "", "", func(s string) error {
				if s == "" || strings.ContainsAny(s, "\r\n") {
					return errors.New("enter the user name")
				}
				return nil
			}); err != nil {
				return err
			}
		}
		if t.Port == 0 {
			standard := "22"
			if ftp {
				standard = "21"
			}
			if t.Method == "cpanel" {
				standard = "2083"
			}
			port, err := u.Ask("Port", "", standard, func(s string) error {
				if n, err := strconv.Atoi(s); err != nil || n < 1 || n > 65535 {
					return errors.New("enter a number from 1 to 65535")
				}
				return nil
			})
			if err != nil {
				return err
			}
			if port != standard {
				t.Port, _ = strconv.Atoi(port)
			}
		}
		if t.Path == "" {
			folder, valid := "/var/www/"+c.Project, config.ValidPath
			if t.FilesOnly() {
				folder, valid = "/public_html", config.ValidFolder
			}
			if t.Method == "cpanel" {
				folder = "/home/" + t.User + "/public_html"
			}
			if t.Path, err = u.Ask("Folder on the server", "", folder, valid); err != nil {
				return err
			}
			if t.Method == "ssh" || t.Method == "" {
				u.Println("    " + u.Dim("Point your web server at "+strings.TrimRight(t.Path, "/")+"/current"+publicDir(c)))
			}
		}
		if t.HealthCheck == "" {
			if t.HealthCheck, err = u.Ask("Site address to test after deploy", "optional", "", config.ValidURL); err != nil {
				return err
			}
		}
		if t.Approval == "" {
			protect, err := u.Confirm("Require typing the target name before each deploy?", name == "production" || name == "live")
			if err != nil {
				return err
			}
			if protect {
				t.Approval = "required"
			}
		}
	}
	if name == "" || t.Host == "" || t.Path == "" {
		return fail("Example: uploy target add staging --host example.com --user deploy --path /var/www/app",
			"a target needs a name, --host and --path")
	}
	if err := free(name); err != nil {
		return fail("See them with: uploy target list", "%s: %v", name, err)
	}
	if usr, host := splitUser(t.Host); usr != "" {
		t.User, t.Host = usr, host
	}
	if t.Method == "ssh" {
		t.Method = ""
	}
	if t.Approval == "" && !asking && (name == "production" || name == "live") {
		t.Approval = "required"
	}
	if c.Targets == nil {
		c.Targets = map[string]*config.Target{}
	}
	c.Targets[name] = t
	if err := c.Validate(); err != nil {
		return err
	}
	if _, err := c.Resolve(name); err != nil && !strings.Contains(err.Error(), "environment variables") {
		return err
	}
	if a.o.dryRun {
		u.Info("Dry run: " + name + " was not saved")
		return nil
	}
	if err := c.Save(a.configPath()); err != nil {
		return err
	}
	if asking {
		u.Println()
	}
	u.Success("Saved target " + u.Accent(name) + " to " + a.configPath())
	if asking {
		test, err := u.Confirm("Test the connection now?", true)
		if err != nil {
			return err
		}
		if test {
			u.Println()
			s, err := a.newSession(c, name)
			if err != nil {
				return err
			}
			a.args = []string{name}
			return a.check(s)
		}
	}
	u.Hint("Next: uploy check " + name)
	u.Println()
	if a.o.json {
		return a.emit(map[string]any{"added": name, "target": t})
	}
	return nil
}

func splitUser(s string) (user, host string) {
	if i := strings.LastIndex(s, "@"); i >= 0 {
		return s[:i], s[i+1:]
	}
	return "", s
}

func publicDir(c *config.Config) string { return deploy.PublicFolder(c.Recipe) }

func (a *app) checkCmd() error {
	_, s, err := a.session("check")
	if err != nil {
		return err
	}
	a.ui.Header("check", s.Name)
	return a.check(s)
}

func (a *app) check(s *deploy.Session) error {
	u := a.ui
	if err := s.Authenticate(); err != nil {
		return err
	}
	step := u.Step("Connecting to " + s.Target.Address())
	items, err := s.Check(a.ctx)
	if err != nil {
		step.Fail()
		return err
	}
	step.Done("")
	u.Println()
	ok := true
	width := 0
	for _, it := range items {
		width = max(width, len(it.Name))
	}
	for _, it := range items {
		mark := u.Green("✓")
		switch {
		case !it.OK:
			mark, ok = u.Red("✗"), false
		case it.Warn:
			mark = u.Yellow("!")
		}
		u.Printf("  %s %-*s  %s\n", mark, width, it.Name, u.Dim(ui.Clean(it.Detail)))
	}
	u.Println()
	if a.o.json {
		if err := a.emit(map[string]any{"target": s.Name, "ok": ok, "checks": items}); err != nil {
			return err
		}
	}
	if !ok {
		u.Println("  " + u.Red("Not ready.") + " Fix the items marked ✗ and run this again.")
		u.Println()
		return errSilent
	}
	u.Println("  " + u.Green("Ready.") + u.Dim(" Next: uploy plan "+s.Name))
	u.Println()
	return nil
}
