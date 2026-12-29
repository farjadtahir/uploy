package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/farjadtahir/uploy/internal/guard"
	"github.com/farjadtahir/uploy/internal/remote"
	"github.com/farjadtahir/uploy/internal/ui"
)

// taskCmd lists the tasks, or runs one in the live release.
func (a *app) taskCmd() error {
	c, err := a.load()
	if err != nil {
		return err
	}
	u := a.ui
	if len(a.args) == 0 {
		if a.o.json {
			return a.emit(c.Tasks)
		}
		u.Header("tasks", c.Project)
		if len(c.Tasks) == 0 {
			u.Println("  No tasks yet. Add them under tasks: in " + a.configPath())
			u.Println()
			return nil
		}
		var rows [][]string
		for _, name := range c.TaskNames() {
			rows = append(rows, []string{name, ui.Clean(strings.Join(c.Tasks[name], " && "))})
		}
		u.Table([]string{"TASK", "COMMANDS"}, rows, nil)
		u.Println()
		u.Hint("uploy task <name> <target>")
		u.Println()
		return nil
	}
	name := a.args[0]
	task, ok := c.Tasks[name]
	if !ok {
		return fail("See your tasks with: uploy task", "there is no task called %q", ui.Clean(name))
	}
	if len(a.args) > 2 {
		return fail("Use: uploy task <name> <target>", "task does not understand %q", ui.Clean(a.args[2]))
	}
	a.args = a.args[1:]
	s, servers, err := a.shellServers("task " + name)
	if err != nil {
		return err
	}
	if a.o.dryRun {
		for _, n := range servers {
			u.Info(u.Dim("Would run on " + n.Target.Address() + ":"))
			for _, line := range task {
				u.Info("  " + ui.Clean(line))
			}
		}
		return nil
	}
	if err := a.protect(s, "run the task"); err != nil {
		return err
	}
	// The first command that fails stops the task.
	script := "set -e\n" + strings.Join(task, "\n")
	failed := 0
	for _, n := range servers {
		if len(servers) > 1 {
			fmt.Fprintln(os.Stderr, "── "+n.Target.Address())
		}
		cmd := exec.CommandContext(a.ctx, "ssh", append(n.Server.Args(), "sh -c "+remote.Quote(enter(n.Target.Path)+script))...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		result := "ok"
		if err := cmd.Run(); err != nil {
			failed++
			result = "failed: " + err.Error()
		}
		a.record("task", s.Name, guard.Redact(n.Target.Address()+": "+name), result)
	}
	if failed > 0 {
		return fail("", "the task %s failed on %s", name, ui.Plural(failed, "server"))
	}
	return nil
}
