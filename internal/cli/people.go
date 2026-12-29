package cli

// Commands only a person can use: trust, approve and the audit log.

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/guard"
	"github.com/farjadtahir/uploy/internal/ui"
)

// person refuses to go on unless someone is typing at a terminal. No flag
// overrides this.
func (a *app) person(command string) error {
	if !a.ui.Interactive() || a.o.json || a.o.quiet || a.o.yes {
		return fail("Run it yourself in a terminal, without --yes, --json or --quiet.", "%s needs a person", command)
	}
	return nil
}

func (a *app) trustCmd() error {
	if err := a.person("trust"); err != nil {
		return err
	}
	abs, err := filepath.Abs(a.configPath())
	if err != nil {
		return err
	}
	c, err := a.load()
	if err != nil {
		return err
	}
	u := a.ui
	u.Header("trust", c.Project)
	files := [][2]string{{"File", abs}}
	for _, name := range c.Import {
		files = append(files, [2]string{"Imports", ui.Clean(name)})
	}
	u.KeyValues(files)
	u.Println()
	var rows [][]string
	for _, n := range c.TargetNames() {
		t := c.Targets[n]
		method := t.Method
		if method == "" {
			method = "ssh"
		}
		secret := ""
		if t.PasswordEnv != "" {
			secret = "password from $" + t.PasswordEnv
			if t.Method == "cpanel" {
				secret = "API token from $" + t.PasswordEnv
			}
		} else if t.PasswordFile != "" {
			secret = "password from " + t.PasswordFile
		}
		server := t.Label()
		if len(t.Hosts) > 0 {
			server = strings.Join(t.Hosts, ", ") // every server it may connect to
		}
		rows = append(rows, []string{n, method, ui.Clean(server), ui.Clean(t.Path), ui.Clean(secret)})
	}
	u.Table([]string{"TARGET", "METHOD", "SERVER", "FOLDER", ""}, rows, nil)
	u.Println()
	a.showCommands(c)
	u.Println("  An assistant may connect to these servers and read their release lists.")
	u.Println("  It still needs your approval for every deploy and rollback.")
	u.Println()
	ok, err := u.Confirm("Trust this file as it is now?", false)
	if err != nil {
		return err
	}
	if !ok {
		return ui.ErrCancelled
	}
	if err := guard.Trust(abs); err != nil {
		return err
	}
	a.record("trust", "", "", "ok")
	u.Success("Trusted. If the file changes, you will be asked again.")
	u.Println()
	return nil
}

var hookTitles = map[string]string{
	"build":              "Commands on your computer",
	"before_deploy":      "Your commands on the server, before anything changes",
	"before_activate":    "Your commands on the server, before the switch",
	"after_activate":     "Your commands on the server, after the switch",
	"deploy_failed":      "Your commands on the server, if a deploy fails",
	"after_rollback":     "Your commands on the server, after a rollback",
	"after_deploy_local": "Commands on your computer, after a deploy",
}

func (a *app) showList(title string, list []string) {
	if len(list) == 0 {
		return
	}
	a.ui.Section(title)
	for _, h := range list {
		a.ui.Println("    " + ui.Clean(h))
	}
	a.ui.Println()
}

// showCommands lists every command in the config, so that trusting the file
// means having seen them all.
func (a *app) showCommands(c *config.Config) {
	var hooks []string
	for _, n := range c.Notify {
		hooks = append(hooks, webhookShown(n.URL))
	}
	a.showList("Messages about deploys are sent to", hooks)
	for _, name := range c.TaskNames() {
		a.showList("Task "+name+", run with uploy task", c.Tasks[name])
	}
	for _, hook := range config.HookNames {
		a.showList(hookTitles[hook], *c.Hooks.List(hook))
	}
	for _, name := range c.TargetNames() {
		t := c.Targets[name]
		for _, hook := range config.HookNames {
			a.showList(hookTitles[hook]+" ("+name+" only)", t.Hooks[hook])
		}
		if t.Reload != "" {
			a.showList("Reload command ("+name+")", []string{t.Reload})
		}
	}
}

func (a *app) approveCmd() error {
	if err := a.person("approve"); err != nil {
		return err
	}
	u := a.ui
	pending, err := guard.Pending()
	if err != nil {
		return err
	}
	if len(a.args) > 0 {
		pending = slices.DeleteFunc(pending, func(r guard.Request) bool { return r.ID != a.args[0] })
	}
	if len(pending) == 0 {
		u.Header("approve", "")
		u.Println("  Nothing is waiting for approval. Requests expire after one hour.")
		u.Println()
		return nil
	}
	if len(pending) > 1 {
		u.Header("approve", "")
		var rows [][]string
		for _, r := range pending {
			rows = append(rows, []string{r.ID, r.Kind, r.Target, ui.Clean(filepath.Dir(r.Config)), r.Created.Local().Format("15:04")})
		}
		u.Table([]string{"REQUEST", "ACTION", "TARGET", "PROJECT", "ASKED"}, rows, nil)
		u.Println()
		u.Hint("uploy approve <request>")
		u.Println()
		return nil
	}
	r := pending[0]
	a.o.config, a.args = r.Config, []string{r.Target}
	u.Header("approve "+r.Kind, r.Target)
	u.KeyValues([][2]string{{"Asked by", "an AI assistant at " + r.Created.Local().Format("15:04")}, {"Project", filepath.Dir(r.Config)}})
	u.Println()
	if !guard.Trusted(r.Config) {
		return fail("Review it and run: uploy trust --config "+r.Config, "uploy.yaml changed since you trusted it")
	}
	c, err := a.load()
	if err != nil {
		return err
	}
	s, err := deploy.NewSession(c, r.Target)
	if err != nil {
		return err
	}
	if err := s.Authenticate(); err != nil {
		return err
	}
	var approved string
	switch r.Kind {
	case "deploy":
		if len(s.Hooks().Build) > 0 {
			a.showCommands(c)
			ok, err := u.Confirm("Run the build commands on this computer to prepare the plan?", false)
			if err != nil {
				return err
			}
			if !ok {
				return ui.ErrCancelled
			}
		}
		p, err := a.makePlan(c, s)
		if err != nil {
			return err
		}
		defer p.Discard()
		a.showPlan(p)
		approved = p.ID
		if p.HealthCheck != "" && p.Previous != "" {
			u.Info("If the health check fails, the previous release is restored.")
			u.Println()
		}
	case "rollback":
		st, err := s.State(a.ctx)
		if err != nil {
			return err
		}
		target, err := rollbackTarget(st, r.To)
		if err != nil {
			return err
		}
		u.KeyValues([][2]string{{"Server", s.Target.Address() + ":" + s.Target.Path}, {"Live now", st.Current},
			{"Go back to", u.Accent(target.ID) + u.Dim("  "+describe(target))}})
		u.Println()
		u.Warn("Only code is restored. Database changes and shared files stay as they are.")
		u.Println()
		a.showList(hookTitles["after_rollback"], s.Hooks().AfterRollback)
		approved = requestKey("rollback", s.Name, st.Current, target.ID)
	default:
		return fail("", "that request is not understood")
	}
	// Approving is always typed, whatever the target's own setting.
	answer, err := u.Ask("Type "+r.Target+" to approve", "or press Enter to refuse", "", nil)
	if err != nil {
		return err
	}
	if answer != r.Target {
		_ = guard.Forget("requests", r)
		a.record("refuse "+r.Kind, r.Target, r.ID, "refused")
		u.Info("Refused. Nothing was changed.")
		u.Println()
		return nil
	}
	if err := guard.Approve(r, approved); err != nil {
		return err
	}
	a.record("approve "+r.Kind, r.Target, r.ID, "ok")
	u.Success("Approved once, for " + guard.ApprovalLife.String()[:2] + " minutes. Tell your assistant to continue.")
	u.Println()
	return nil
}

func (a *app) record(action, target, detail, result string) {
	_ = guard.Log(guard.Entry{Who: deploy.Actor(), Via: "terminal", Action: action, Target: target, Detail: detail, Result: result})
}

func (a *app) logCmd() error {
	entries, err := guard.Entries(30)
	if err != nil {
		return err
	}
	if a.o.json {
		return a.emit(append([]guard.Entry{}, entries...))
	}
	u := a.ui
	u.Header("log", "")
	if len(entries) == 0 {
		u.Println("  Nothing recorded yet.")
		u.Println()
		return nil
	}
	var rows [][]string
	for _, e := range entries {
		at := e.Time
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			at = t.Local().Format("2 Jan 15:04")
		}
		result := ui.Clean(e.Result)
		if len([]rune(result)) > 44 {
			result = string([]rune(result)[:43]) + "…"
		}
		rows = append(rows, []string{at, e.Via, ui.Clean(strings.ReplaceAll(e.Action, "_", " ")), ui.Clean(e.Target), result})
	}
	u.Table([]string{"WHEN", "BY", "ACTION", "TARGET", "RESULT"}, rows, nil)
	u.Println()
	return nil
}
