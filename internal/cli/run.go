package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/project"
	"github.com/farjadtahir/uploy/internal/ui"
)

// makePlan builds the project, reads the server and compares the two.
func (a *app) makePlan(c *config.Config, s *deploy.Session) (plan *deploy.Plan, err error) {
	u := a.ui
	if err := s.Authenticate(); err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(a.projectDir())
	if err != nil {
		return nil, err
	}
	source, commit := dir, ""
	if c.Source == "git" {
		step := u.Step("Exporting the current commit")
		source, commit, err = project.Export(a.ctx, dir)
		if err != nil {
			step.Fail()
			return nil, err
		}
		step.Done(commit)
		defer func() {
			if plan == nil {
				os.RemoveAll(source)
			}
		}()
	}
	if !a.o.noBuild {
		for _, h := range s.Hooks().Build {
			step := u.Step("Building " + u.Dim(ui.Clean(h)))
			out, err := a.local(source, h, "UPLOY_PROJECT_DIR="+dir)
			if err != nil {
				step.Fail()
				return nil, fail("Nothing was sent to the server. Fix the build and try again.",
					"the build command %q failed\n%s", h, tail(out))
			}
			step.Done("")
		}
	}
	step := u.Step("Reading local files")
	local, err := deploy.Scan(s.Effective(), source)
	if err != nil {
		step.Fail()
		return nil, err
	}
	if commit != "" {
		local.Export, local.Commit = source, commit
	}
	if len(local.Files) == 0 {
		step.Fail()
		return nil, fail("Check the folder and the exclude list in "+a.configPath(), "there are no files to deploy")
	}
	if err := s.CheckNames(local.Files); err != nil {
		step.Fail()
		return nil, err
	}
	step.Done(ui.Plural(len(local.Files), "file"))

	step = u.Step("Comparing with " + s.Target.Address())
	state, err := s.State(a.ctx)
	if err != nil {
		step.Fail()
		return nil, err
	}
	detail := "first deploy"
	if state.Current != "" {
		detail = "live release " + state.Current
	}
	step.Done(detail)
	return s.NewPlan(dir, local, state), nil
}

// local runs one of your commands on this computer.
func (a *app) local(dir, command string, env ...string) ([]byte, error) {
	shell, flag := "sh", "-c"
	if runtime.GOOS == "windows" {
		shell, flag = "cmd", "/c"
	}
	cmd := exec.CommandContext(a.ctx, shell, flag, command)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	return cmd.CombinedOutput()
}

// tail keeps the end of a command's output, where the reason usually is.
func tail(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.Join(lines[max(0, len(lines)-12):], "\n")
}

// afterLocal runs the commands for this computer once a deploy has succeeded.
// A failure is a warning, because the site is already live.
func (a *app) afterLocal(s *deploy.Session, p *deploy.Plan, release string) {
	for _, h := range p.LocalAfter {
		step := a.ui.Step("Running here " + a.ui.Dim(ui.Clean(h)))
		out, err := a.local(a.projectDir(), h, "UPLOY_PROJECT="+s.Config.Project, "UPLOY_TARGET="+s.Name, "UPLOY_RELEASE="+release)
		if err != nil {
			step.Fail()
			s.Warnings = append(s.Warnings, "Deployed, but this command on your computer failed: "+h+"\n"+tail(out))
			continue
		}
		step.Done("")
	}
}

const shortList = 8

func (a *app) showPlan(p *deploy.Plan) {
	u := a.ui
	u.Println()
	if len(p.Servers) > 0 {
		u.Section(fmt.Sprintf("%d servers, switched together", len(p.Servers)))
		for i, s := range p.Servers {
			note := ""
			if i == 0 {
				note = "  also runs migrations; files listed below"
			}
			live := s.Previous
			if live == "" {
				live = "first deploy"
			}
			u.Printf("    %s  %s%s\n", ui.Clean(s.Server), u.Dim(fmt.Sprintf("%s  +%d ~%d -%d", live, s.Added, s.Changed, s.Removed)), u.Dim(note))
		}
		u.Println()
	}
	d := p.Changes
	if d.Empty() {
		u.Println("  " + u.Bold("No file changes") + u.Dim(" since the live release"))
	} else {
		u.Printf("  %s   %s   %s   %s\n",
			u.Green(fmt.Sprintf("+ %d added", len(d.Added))),
			u.Yellow(fmt.Sprintf("~ %d changed", len(d.Changed))),
			u.Red(fmt.Sprintf("- %d removed", len(d.Removed))),
			u.Dim(ui.Bytes(p.UploadBytes)+" to upload"))
		u.Println()
		shown := 0
		for _, group := range []struct {
			mark  string
			paint func(string) string
			files []string
		}{{"-", u.Red, d.Removed}, {"~", u.Yellow, d.Changed}, {"+", u.Green, d.Added}} {
			for _, f := range group.files {
				if !a.o.files && shown >= shortList {
					break
				}
				u.Println("    " + group.paint(group.mark) + " " + ui.Clean(f))
				shown++
			}
		}
		if rest := len(d.Added) + len(d.Changed) + len(d.Removed) - shown; rest > 0 {
			u.Println("    " + u.Dim(fmt.Sprintf("and %d more (use --files to list them all)", rest)))
		}
	}
	u.Println()

	n := 1
	for _, g := range []struct {
		title string
		list  []deploy.Command
	}{{"On the server, in the live release, before anything changes", p.BeforeDeploy},
		{"On the server, before the switch", p.BeforeActivate}, {"On the server, after the switch", p.AfterActivate},
		{"Only if the deploy fails", p.DeployFailed}, {"Only if it is rolled back", p.AfterRollback},
		{"On this computer, after success", local(p.LocalAfter)}} {
		if len(g.list) == 0 {
			continue
		}
		u.Section(g.title)
		for _, c := range g.list {
			from := ""
			if c.Source == "hook" {
				from = u.Dim("  your hook")
			}
			u.Printf("    %s %s%s\n", u.Dim(fmt.Sprintf("%d.", n)), ui.Clean(c.Run), from)
			n++
		}
		u.Println()
	}

	commit := ""
	if p.Commit != "" {
		commit = p.Commit
		if p.Dirty {
			commit += u.Yellow(" with uncommitted changes")
		}
	}
	rows := [][2]string{{"Server", p.Server + ":" + p.Path}}
	if commit != "" {
		rows = append(rows, [2]string{"Commit", commit})
	}
	if p.HealthCheck != "" {
		rows = append(rows, [2]string{"Health check", p.HealthCheck})
	}
	rows = append(rows, [2]string{"Plan ID", p.ID})
	u.KeyValues(rows)

	if n := len(p.Secrets); n > 0 {
		names := p.Secrets[:min(n, 3)]
		more := ""
		if n > 3 {
			more = fmt.Sprintf(" and %d more", n-3)
		}
		u.Println()
		u.Info(u.Dim("Kept on this computer: " + ui.Clean(strings.Join(names, ", ")) + more))
	}
	if n := len(p.Risky); n > 0 {
		names := p.Risky[:min(n, 5)]
		more := ""
		if n > 5 {
			more = fmt.Sprintf(" and %d more", n-5)
		}
		u.Println()
		u.Warn("These will be uploaded and may hold private data: " + ui.Clean(strings.Join(names, ", ")) + more + ". Add them to exclude to keep them here.")
	}
	if p.LeftOut {
		u.Println()
		u.Info(u.Dim("Uncommitted changes in your folder are not part of this deploy."))
	}
	if p.Adopting {
		live := ui.Clean(p.Previous)
		u.Println()
		u.Warn("Release " + live + " was made by another tool, and UpLoy will take this site over.")
		u.Println("    " + u.Dim("It uploads a complete new release beside the old ones, then moves the current link."))
		u.Println("    " + u.Dim("The old releases stay, and you can roll back to "+live+". Stop deploying with the other tool."))
	}
	if n := len(p.Symlinks); n > 0 {
		u.Println()
		u.Warn(fmt.Sprintf("%s will not be uploaded, for example %s", ui.Plural(n, "local link"), ui.Clean(p.Symlinks[0])))
	}
	if p.Partial {
		u.Println()
		if len(p.Servers) > 0 {
			u.Warn("The servers are not on the same release, or an earlier deploy stopped. This one brings them together.")
		} else {
			u.Warn("The last deploy stopped half way. This one finishes the job.")
		}
	}
	if p.FilesOnly {
		u.Println()
		u.Warn("No commands run over " + map[string]string{"sftp": "SFTP", "ftps": "FTPS", "ftp": "FTP", "cpanel": "the cPanel API"}[p.Method] + ". Files change one by one, so visitors may briefly see a mix.")
		if p.Previous == "" {
			u.Warn("Files already there with the same names are moved into the state folder.")
		}
	}
	if strings.Contains(strings.Join(commandsOf(p), " "), "migrate") {
		u.Println()
		u.Warn("Migrations change the database. Rollback restores code, not data.")
	}
	if p.MissingEnv {
		u.Println()
		u.Warn(p.Path + "/shared/" + p.SettingsFile + " does not exist on the server yet")
	}
	for _, why := range p.Blocked {
		u.Println()
		u.Warn(ui.Clean(why) + ". A deploy will be refused.")
	}
	u.Println()
}

func local(list []string) []deploy.Command {
	var out []deploy.Command
	for _, h := range list {
		out = append(out, deploy.Command{Run: h, Source: "hook"})
	}
	return out
}

func commandsOf(p *deploy.Plan) []string {
	var out []string
	for _, c := range append(append([]deploy.Command{}, p.BeforeActivate...), p.AfterActivate...) {
		out = append(out, c.Run)
	}
	return out
}

func (a *app) planCmd() error {
	c, s, err := a.session("plan")
	if err != nil {
		return err
	}
	a.ui.Header("plan", s.Name)
	p, err := a.makePlan(c, s)
	if err != nil {
		return err
	}
	defer p.Discard()
	if a.o.json {
		return a.emit(p)
	}
	a.showPlan(p)
	adopt := ""
	if p.Adopting && a.o.adopt {
		adopt = " --adopt"
	}
	a.ui.Hint("Nothing was changed. Deploy this plan with: uploy deploy " + s.Name + adopt + " --plan " + p.ID)
	a.ui.Println()
	return nil
}

// approve gets a person's yes, or the flag that stands in for it.
func (a *app) approve(s *deploy.Session, action, question string) error {
	u := a.ui
	if s.Target.NeedsTypedApproval() {
		if a.o.confirm == s.Name {
			return nil
		}
		if a.o.confirm != "" || !u.Interactive() || a.o.json || a.o.quiet {
			return fail("Add --confirm "+s.Name+" once a person has approved it.", "%s is protected, so nothing was changed", s.Name)
		}
		u.Println("  " + u.Yellow(s.Name+" is protected."))
		answer, err := u.Ask("Type "+s.Name+" to "+action, "", "", nil)
		if err != nil {
			return err
		}
		if answer != s.Name {
			return ui.ErrCancelled
		}
		u.Println()
		return nil
	}
	if a.o.yes || a.o.confirm == s.Name {
		return nil
	}
	if !u.Interactive() || a.o.json || a.o.quiet {
		return fail("Add --yes to run without a question.", "approval is needed, so nothing was changed")
	}
	ok, err := u.Confirm(question, false)
	if err != nil {
		return err
	}
	if !ok {
		return ui.ErrCancelled
	}
	u.Println()
	return nil
}

type reporter struct {
	u    *ui.UI
	step *ui.Step
}

func (r *reporter) Begin(label string)         { r.step = r.u.Step(ui.Clean(label)) }
func (r *reporter) Progress(done, total int64) { r.step.Progress(done, total) }
func (r *reporter) End(detail string)          { r.step.Done(detail) }
func (r *reporter) Fail()                      { r.step.Fail() }

func (a *app) deployCmd() error {
	c, s, err := a.session("deploy")
	if err != nil {
		return err
	}
	u := a.ui
	u.Header("deploy", s.Name)
	start := time.Now()
	p, err := a.makePlan(c, s)
	if err != nil {
		return err
	}
	defer p.Discard()
	if a.o.plan != "" && a.o.plan != p.ID {
		return fail("Review the new plan with: uploy plan "+s.Name,
			"the project or server changed since plan %s was made, so nothing was deployed", a.o.plan)
	}
	if a.o.dryRun {
		if a.o.json {
			return a.emit(p)
		}
		a.showPlan(p)
		u.Hint("Dry run: nothing was changed.")
		u.Println()
		return nil
	}
	a.showPlan(p)
	if len(p.Blocked) > 0 {
		return blocked(p)
	}
	if p.MissingEnv {
		return fail("Create it, then deploy again: uploy env edit "+s.Name,
			"the server has no %s yet, so nothing was deployed", p.SettingsFile)
	}
	// Nothing to send and nothing to run.
	if p.UpToDate() {
		u.Success("Already up to date")
		u.Println()
		if a.o.json {
			return a.emit(map[string]any{"deployed": false, "reason": "up to date", "release": p.Previous})
		}
		return nil
	}
	waiting := time.Now()
	if err := a.approve(s, "deploy", "Deploy to "+s.Name+"?"); err != nil {
		return err
	}
	start = start.Add(time.Since(waiting)) // do not count the time spent deciding

	unlock, err := s.Lock(a.ctx)
	if err != nil {
		return err
	}
	defer unlock()
	state, err := s.State(a.ctx)
	if err != nil {
		return err
	}
	if s.Moved(state, p) {
		return fail("Run the deploy again to see a fresh plan.", "someone else deployed while you were deciding, so nothing was changed")
	}
	release, err := s.Apply(a.ctx, p, &reporter{u: u})
	a.showWarnings(s)
	if err != nil {
		a.record("deploy", s.Name, p.ID, "failed: "+firstLine(err.Error()))
		a.notify(c, s, "failure", "", reason(err))
		a.showWarnings(s)
		return err
	}
	a.record("deploy", s.Name, release, "ok")

	healthy := ""
	if p.HealthCheck != "" {
		step := u.Step("Checking " + p.HealthCheck)
		status, err := deploy.Healthy(a.ctx, p.HealthCheck)
		if err != nil {
			step.Fail()
			return a.unhealthy(c, s, release, p, err)
		}
		step.Done(status)
		healthy = status
	}
	a.afterLocal(s, p, release)
	a.notify(c, s, "success", release, "")
	a.showWarnings(s)
	took := time.Since(start).Round(100 * time.Millisecond)
	if a.o.json {
		return a.emit(map[string]any{"deployed": true, "target": s.Name, "release": release, "previous": p.Previous,
			"health": healthy, "seconds": took.Seconds()})
	}
	u.Println()
	u.Println("  " + u.Green("●") + " " + u.Bold("Deployed to "+s.Name) + u.Dim(fmt.Sprintf("  release %s in %s", release, took)))
	if p.Previous != "" {
		u.Hint("Undo with: uploy rollback " + s.Name)
	}
	u.Println()
	return nil
}

func (a *app) unhealthy(c *config.Config, s *deploy.Session, release string, p *deploy.Plan, cause error) error {
	u, previous := a.ui, p.Previous
	a.notify(c, s, "failure", release, "the health check did not pass")
	a.showWarnings(s)
	if !p.CanUndo() {
		return fail("This is the first release, so there is nothing to go back to.",
			"release %s is live but the health check failed\n%v", release, cause)
	}
	back := a.o.autoRollback
	if !back && u.Interactive() && !a.o.json && !a.o.quiet && a.ctx.Err() == nil {
		u.Println()
		u.Println("  " + u.Red("The site did not answer correctly: ") + ui.Clean(cause.Error()))
		question := "Roll back to " + previous + " now?"
		if previous == "" {
			question = "Roll back the servers that have an earlier release?"
		}
		yes, err := u.Confirm(question, true)
		if err != nil {
			return err
		}
		back = yes
	}
	if !back {
		return fail("To undo it, run: uploy rollback "+s.Name,
			"release %s is live but the health check failed\n%v", release, cause)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	stayed, err := s.Undo(ctx, p)
	if err == nil {
		a.notify(c, s, "rollback", previous, "")
	}
	a.showWarnings(s)
	if err != nil {
		return fail("Run it again with: uploy rollback "+s.Name, "the rollback failed, %s is still live\n%v", release, err)
	}
	if len(stayed) > 0 {
		return fail("Check those servers. Database changes, if any, were not reversed.",
			"health check failed and %s was only partly rolled back: %s had no earlier release and still runs %s\n%v",
			s.Name, strings.Join(stayed, ", "), release, cause)
	}
	return fail("Database changes, if any, were not reversed.",
		"health check failed, so %s was rolled back to %s\n%v", s.Name, previous, cause)
}

func (a *app) rollbackCmd() error {
	// A release written without --to must not roll back to a different one.
	if len(a.args) > 1 {
		extra := ui.Clean(a.args[1])
		return fail("To go back to a certain release: uploy rollback "+ui.Clean(a.args[0])+" --to "+extra,
			"rollback does not understand %q", extra)
	}
	c, s, err := a.session("rollback")
	if err != nil {
		return err
	}
	u := a.ui
	u.Header("rollback", s.Name)
	if err := s.Authenticate(); err != nil {
		return err
	}
	step := u.Step("Reading releases from " + s.Target.Address())
	state, err := s.State(a.ctx)
	if err != nil {
		step.Fail()
		return err
	}
	step.Done("")
	if len(state.Differ) > 0 {
		u.Warn(ui.Clean(strings.Join(state.Differ, ", ")) + " is on another release than the first server")
	}
	current, ok := state.Find(state.Current)
	id := a.o.to
	if id == "" && state.Partial && ok {
		id = state.Current // undo the half finished deploy
	}
	if id == "" {
		if !ok || current.Previous == "" {
			return fail("See what is there with: uploy releases "+s.Name, "there is no earlier release to go back to")
		}
		id = current.Previous
	}
	target, ok := state.Find(id)
	if !ok {
		return fail("See what is there with: uploy releases "+s.Name, "release %s is not on the server", id)
	}
	if id == state.Current && !state.Partial {
		return fail("", "release %s is already live", id)
	}
	u.Println()
	u.KeyValues([][2]string{
		{"Live now", state.Current},
		{"Go back to", u.Accent(id) + u.Dim("  "+describe(target))},
	})
	u.Println()
	u.Warn("Only code is restored. Database changes and shared files stay as they are.")
	u.Println()
	a.showList("Your commands on the server, after the rollback", s.Hooks().AfterRollback)
	if a.o.dryRun {
		u.Hint("Dry run: nothing was changed.")
		u.Println()
		return nil
	}
	if err := a.approve(s, "roll back", "Roll back "+s.Name+"?"); err != nil {
		return err
	}
	unlock, err := s.Lock(a.ctx)
	if err != nil {
		return err
	}
	defer unlock()
	step = u.Step("Switching the live release")
	if err := s.Rollback(a.ctx, id); err != nil {
		step.Fail()
		return err
	}
	step.Done("")
	a.record("rollback", s.Name, id, "ok")
	a.notify(c, s, "rollback", id, "")
	a.showWarnings(s)
	if s.Target.HealthCheck != "" {
		step = u.Step("Checking " + s.Target.HealthCheck)
		status, err := deploy.Healthy(a.ctx, s.Target.HealthCheck)
		if err != nil {
			step.Fail()
			return fail("Check the site and the server logs.", "rolled back to %s but the health check failed\n%v", id, err)
		}
		step.Done(status)
	}
	u.Println()
	u.Println("  " + u.Green("●") + " " + u.Bold(s.Name+" is back on "+id))
	u.Println()
	if a.o.json {
		return a.emit(map[string]any{"target": s.Name, "release": id, "from": state.Current})
	}
	return nil
}

func blocked(p *deploy.Plan) error {
	return fail("Switch branch or commit your work, or change the rules for "+p.Target+" in uploy.yaml.",
		"nothing was deployed\n%s", strings.Join(p.Blocked, "\n"))
}

// showWarnings prints, once, the steps that failed after the release changed.
func (a *app) showWarnings(s *deploy.Session) {
	for _, w := range s.Warnings {
		a.ui.Println()
		lines := strings.Split(strings.TrimSpace(w), "\n")
		a.ui.Warn(ui.Clean(lines[0]))
		for _, l := range lines[1:] {
			a.ui.Println("    " + a.ui.Dim(ui.Clean(l)))
		}
	}
	s.Warnings = nil
}

func describe(r deploy.Release) string {
	var parts []string
	if r.At != "" {
		parts = append(parts, when(r.At))
	}
	if r.Commit != "" {
		parts = append(parts, r.Commit)
	}
	if r.By != "" {
		parts = append(parts, "by "+r.By)
	}
	return ui.Clean(strings.Join(parts, " · "))
}

func when(at string) string {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return at
	}
	return t.Local().Format("2 Jan 15:04")
}

func (a *app) releasesCmd() error {
	_, s, err := a.session("releases")
	if err != nil {
		return err
	}
	u := a.ui
	u.Header("releases", s.Name)
	if err := s.Authenticate(); err != nil {
		return err
	}
	state, err := s.State(a.ctx)
	if err != nil {
		return err
	}
	if a.o.json {
		return a.emit(append([]deploy.Release{}, state.Releases...))
	}
	if len(state.Differ) > 0 {
		u.Warn(ui.Clean(strings.Join(state.Differ, ", ")) + " is on another release than the first server")
		u.Println()
	}
	if len(state.Releases) == 0 {
		u.Println("  Nothing has been deployed yet.")
		u.Println()
		return nil
	}
	hasCommit := slices.ContainsFunc(state.Releases, func(r deploy.Release) bool { return r.Commit != "" })
	head := []string{"RELEASE", "DEPLOYED", "BY", "FILES", ""}
	if hasCommit {
		head = []string{"RELEASE", "DEPLOYED", "COMMIT", "BY", "FILES", ""}
	}
	var rows [][]string
	for _, r := range state.Releases {
		live := ""
		if r.Current {
			live = "● live"
		}
		row := []string{ui.Clean(r.ID), when(r.At)}
		if hasCommit {
			commit := r.Commit
			if r.Dirty {
				commit += " +edits"
			}
			row = append(row, ui.Clean(commit))
		}
		rows = append(rows, append(row, ui.Clean(r.By), fmt.Sprint(r.Files), live))
	}
	u.Table(head, rows, func(_, col int, v string) string {
		switch col {
		case 0:
			return u.Accent(v)
		case len(head) - 1:
			return u.Green(v)
		}
		return v
	})
	u.Println()
	return nil
}

func (a *app) unlockCmd() error {
	_, s, err := a.session("unlock")
	if err != nil {
		return err
	}
	u := a.ui
	u.Header("unlock", s.Name)
	if err := s.Authenticate(); err != nil {
		return err
	}
	if a.o.dryRun {
		u.Hint("Dry run: the lock was not touched.")
		return nil
	}
	if !a.o.yes {
		if !u.Interactive() || a.o.json || a.o.quiet {
			return fail("Add --yes once you are sure no deploy is running.", "unlocking needs confirmation")
		}
		ok, err := u.Confirm("Is it certain that no deploy is running on "+s.Name+"?", false)
		if err != nil {
			return err
		}
		if !ok {
			return ui.ErrCancelled
		}
	}
	if err := s.Unlock(a.ctx); err != nil {
		return err
	}
	u.Success("Lock cleared")
	u.Println()
	if a.o.json {
		return a.emit(map[string]any{"target": s.Name, "unlocked": true})
	}
	return nil
}
