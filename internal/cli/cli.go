// Package cli connects commands to the deploy engine and the terminal UI.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/remote"
	"github.com/farjadtahir/uploy/internal/ui"
)

// Version is set at build time.
var Version = "0.1.0-dev"

type options struct {
	config, confirm, plan, to, recipe, name, host, user, path, identity, approval, health, onPush string
	port                                                                                          int
	method                                                                                        string
	json, noColor, quiet, yes, dryRun, files, noBuild, autoRollback, help, version                bool
	allowPlain, noOpen, adopt                                                                     bool
}

type app struct {
	ctx  context.Context
	ui   *ui.UI
	o    options
	args []string
}

// problem is an error that carries advice on what to do next.
type problem struct{ message, next string }

func (p *problem) Error() string { return p.message }

func fail(next, format string, a ...any) error { return &problem{fmt.Sprintf(format, a...), next} }

// errSilent ends with a failure code after the command already explained why.
var errSilent = errors.New("")

type command struct {
	name, args, summary string
	run                 func(*app) error
}

var commands []command

func init() {
	commands = []command{
		{"init", "", "Set up this project", (*app).initCmd},
		{"target", "add | list | remove", "Manage where you deploy", (*app).targetCmd},
		{"validate", "", "Check uploy.yaml without connecting", (*app).validateCmd},
		{"check", "<target>", "Test the connection and server", (*app).checkCmd},
		{"plan", "<target>", "See what a deploy would change", (*app).planCmd},
		{"deploy", "<target>", "Deploy, after you approve the plan", (*app).deployCmd},
		{"rollback", "<target>", "Go back to the previous release", (*app).rollbackCmd},
		{"releases", "<target>", "Show what was deployed, and by whom", (*app).releasesCmd},
		{"env", "[edit|push] <target>", "Manage the server's settings file", (*app).envCmd},
		{"ssh", "<target>", "Open a shell in the live release", (*app).sshCmd},
		{"run", "<target> -- <command>", "Run a command on the server", (*app).runCmd},
		{"task", "[<name> <target>]", "List your tasks, or run one", (*app).taskCmd},
		{"db", "backups | restore <target>", "List or restore database backups", (*app).dbCmd},
		{"upgrade", "", "Install the newest UpLoy", (*app).upgradeCmd},
		{"unlock", "<target>", "Clear a lock left by an interrupted deploy", (*app).unlockCmd},
		{"ci", "github | gitlab <target>", "Write a deploy pipeline", (*app).ciCmd},
		{"ui", "", "Open a view only dashboard", (*app).uiCmd},
		{"mcp", "", "Let an AI assistant work with this project", (*app).mcpCmd},
		{"trust", "", "Let the assistant use this config", (*app).trustCmd},
		{"approve", "[request]", "Approve what the assistant asked to do", (*app).approveCmd},
		{"log", "", "Show what was done from this computer", (*app).logCmd},
	}
}

func parse(args []string) (options, []string, error) {
	var o options
	fs := flag.NewFlagSet("uploy", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for name, p := range map[string]*string{"config": &o.config, "on-push": &o.onPush, "confirm": &o.confirm, "plan": &o.plan, "to": &o.to,
		"recipe": &o.recipe, "method": &o.method, "name": &o.name, "host": &o.host, "user": &o.user, "path": &o.path,
		"identity": &o.identity, "approval": &o.approval, "health-check": &o.health} {
		fs.StringVar(p, name, "", "")
	}
	fs.IntVar(&o.port, "port", 0, "")
	for name, p := range map[string]*bool{"json": &o.json, "allow-plaintext": &o.allowPlain, "no-color": &o.noColor, "quiet": &o.quiet, "q": &o.quiet,
		"yes": &o.yes, "y": &o.yes, "dry-run": &o.dryRun, "files": &o.files, "no-build": &o.noBuild,
		"rollback-on-failure": &o.autoRollback, "help": &o.help, "h": &o.help, "version": &o.version, "no-open": &o.noOpen, "adopt": &o.adopt} {
		fs.BoolVar(p, name, false, "")
	}
	// Everything after -- belongs to the command being run, flags included.
	var rest []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, rest = args[:i], args[i+1:]
	}
	// Flags are accepted before, between and after words.
	var words []string
	for {
		if err := fs.Parse(args); err != nil {
			return o, words, err
		}
		if fs.NArg() == 0 {
			return o, append(words, rest...), nil
		}
		words = append(words, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// stopSignals are those that end a command cleanly, releasing the deploy lock.
// SIGHUP is sent when the terminal closes; under nohup it stays ignored.
func stopSignals() []os.Signal {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	return signals
}

// Run executes one command line and returns the exit code.
func Run(args []string) int {
	o, words, err := parse(args)
	u := ui.New(o.noColor)
	if err != nil {
		u.Error(os.Stderr, err.Error(), "See the options with: uploy help")
		return 2
	}
	u.Quiet = o.quiet || o.json
	ctx, stop := signal.NotifyContext(context.Background(), stopSignals()...)
	defer stop()
	u.Cancel = ctx.Done()
	a := &app{ctx: ctx, ui: u, o: o}

	name := ""
	if len(words) > 0 {
		name, a.args = words[0], words[1:]
	}
	switch {
	case o.version || name == "version":
		fmt.Println("uploy " + Version)
		return 0
	case name == "" && !o.help:
		err = a.welcome()
	case name == "" || name == "help" || o.help:
		a.help()
	default:
		err = fail("See all commands with: uploy help", "unknown command %q", name)
		for _, c := range commands {
			if c.name == name {
				err = c.run(a)
				break
			}
		}
	}
	if err == nil {
		return 0
	}
	if errors.Is(err, errSilent) {
		return 1
	}
	message, next := explain(err, a)
	if ctx.Err() != nil && !errors.Is(err, ui.ErrCancelled) {
		message, next = "stopped", "The live site was only changed if the output above says it was switched."
	}
	if o.json {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"error": message, "next": next})
	} else {
		u.Error(os.Stderr, message, next)
	}
	return 1
}

// explain turns an error into what happened and what to do next.
func explain(err error, a *app) (message, next string) {
	var p *problem
	var re *remote.Error
	var locked *deploy.LockedError
	var failed *deploy.FailedError
	var other *deploy.ForeignError
	target := "<target>"
	if len(a.args) > 0 {
		target = a.args[0]
	}
	var on *deploy.ServerError
	host := ""
	if errors.As(err, &on) {
		host = on.Host
	}
	switch {
	case errors.As(err, &p):
		return p.message, p.next
	case errors.As(err, &other):
		return err.Error(), "If this is the right site, see what taking it over would do: uploy plan " + target + " --adopt"
	case errors.As(err, &locked):
		message = locked.Error()
		if host != "" {
			message = host + ": " + message
		}
		return message, "Wait for it to finish. If it was interrupted, run: uploy unlock " + target
	case errors.As(err, &failed):
		next = "The live site was not changed."
		if failed.Partial {
			next = "Some files were changed and others were not. Run the same command again to finish."
		}
		switch {
		case failed.Unknown:
			next = "UpLoy could not confirm which release is live. Check with: uploy releases " + target
		case len(failed.Still) > 0:
			next = "The new release is still live on " + strings.Join(failed.Still, ", ") + ". Fix the cause and deploy again."
		case failed.Live:
			next = "The new release is live. To undo it, run: uploy rollback " + target
		case failed.Undone:
			next = "The switch was undone, so the earlier release is live again."
		}
		return failed.Error(), next
	case errors.As(err, &re) && re.Connection():
		advice := "Check the host, user and SSH key, then run: uploy check " + target
		switch {
		case strings.Contains(re.Stderr, "REMOTE HOST IDENTIFICATION HAS CHANGED"):
			return "the server's host key has changed, so UpLoy did not connect",
				"This can mean someone is intercepting the connection. Confirm the new key with\nyour host before you update ~/.ssh/known_hosts."
		case strings.Contains(re.Stderr, "Host key verification failed"):
			advice = "Connect once with ssh to check and accept the server's key, then try again."
		case strings.Contains(re.Stderr, "Permission denied"):
			advice = "Add your key to the server, or load it with ssh-add. UpLoy does not use passwords."
		}
		what := "could not connect"
		if host != "" {
			what += " to " + host
		}
		return what + "\n" + re.Error(), advice
	case errors.Is(err, ui.ErrCancelled):
		return err.Error(), ""
	}
	return err.Error(), ""
}

func (a *app) configPath() string {
	if a.o.config != "" {
		return a.o.config
	}
	return config.File
}

func (a *app) projectDir() string { return filepath.Dir(a.configPath()) }

func (a *app) load() (*config.Config, error) {
	c, err := config.Load(a.configPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, fail("Set up the project with: uploy init", "there is no %s here", a.configPath())
	}
	return c, err
}

// targetArg returns the target named on the command line, or asks for one.
func (a *app) targetArg(c *config.Config, command string) (string, error) {
	if len(a.args) > 0 {
		return a.args[0], nil
	}
	names := c.TargetNames()
	if len(names) == 0 {
		return "", fail("Add one with: uploy target add", "there are no targets yet")
	}
	if !a.ui.Interactive() || a.o.json {
		return "", fail("Targets: "+strings.Join(names, ", "), "name a target: uploy %s <target>", command)
	}
	var opts []ui.Option
	for _, n := range names {
		opts = append(opts, ui.Option{Value: n, Label: n, Note: c.Targets[n].Label()})
	}
	name, err := a.ui.Select("Which target?", opts, 0)
	a.args = []string{name}
	return name, err
}

func (a *app) session(command string) (*config.Config, *deploy.Session, error) {
	c, err := a.load()
	if err != nil {
		return nil, nil, err
	}
	name, err := a.targetArg(c, command)
	if err != nil {
		return nil, nil, err
	}
	s, err := a.newSession(c, name)
	return c, s, err
}

// newSession adds a way to ask for an FTP password.
func (a *app) newSession(c *config.Config, name string) (*deploy.Session, error) {
	s, err := deploy.NewSession(c, name)
	if err == nil {
		s.Adopt = a.o.adopt
	}
	if err == nil && a.ui.Interactive() && !a.o.json && !a.o.quiet {
		s.Password = func(account string) (string, error) { return a.ui.Secret("Password for " + account) }
	}
	return s, err
}

func (a *app) emit(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

func (a *app) help() {
	u := a.ui
	u.Header("deploy with a plan", "")
	u.Println("  " + u.Dim("Usage") + "  uploy <command> [options]")
	u.Println()
	for _, c := range commands {
		u.Printf("  %s %s %s\n", u.Accent(fmt.Sprintf("%-9s", c.name)), u.Dim(fmt.Sprintf("%-26s", c.args)), c.summary)
	}
	u.Println()
	u.Section("Options")
	u.KeyValues([][2]string{
		{"--dry-run", "Show what would happen and change nothing"},
		{"--files", "List every changed file in a plan"},
		{"--yes, -y", "Skip the yes or no question"},
		{"--confirm <target>", "Approve a protected target without typing"},
		{"--plan <id>", "Deploy only if the plan is still the same"},
		{"--rollback-on-failure", "Roll back if the health check fails"},
		{"--no-build", "Skip local build hooks"},
		{"--to <name>", "Release to roll back to, backup to restore or version to install"},
		{"--adopt", "Take over a site that another tool deployed"},
		{"--host <server>", "Pick one server for ssh, run or task"},
		{"--on-push <branch>", "Make ci github deploy on each push"},
		{"--json", "Machine readable output"},
		{"--quiet, -q", "Errors only"},
		{"--no-color", "Plain output (NO_COLOR also works)"},
		{"--config <file>", "Use another config file"},
	})
	u.Println()
}

func (a *app) welcome() error {
	u := a.ui
	c, err := config.Load(a.configPath())
	if errors.Is(err, os.ErrNotExist) {
		u.Header("deploy with a plan", "")
		u.Println("  This folder is not set up yet.")
		u.Println()
		u.Println("  " + u.Accent("uploy init") + u.Dim("    set up this project"))
		u.Println("  " + u.Accent("uploy help") + u.Dim("    see every command"))
		u.Println()
		return nil
	}
	if err != nil {
		return err
	}
	u.Header(c.Project, c.Recipe)
	if len(c.Targets) == 0 {
		u.Println("  No targets yet.")
		u.Println()
		u.Hint("uploy target add")
		u.Println()
		return nil
	}
	a.targetTable(c)
	u.Println()
	first := c.TargetNames()[0]
	if _, ok := c.Targets["staging"]; ok {
		first = "staging"
	}
	u.Hint("uploy plan " + first + "   see what would change")
	u.Hint("uploy help       see every command")
	u.Println()
	return nil
}
