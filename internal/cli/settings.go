package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/ui"
)

const envUsage = `Use: uploy env <target>              list the settings, values hidden
     uploy env edit <target>         open the file in your editor
     uploy env push <target> <file>  send a file from this computer`

func (a *app) envCmd() error {
	action, words := "show", a.args
	if len(words) > 0 && (words[0] == "edit" || words[0] == "push" || words[0] == "show") {
		action, words = words[0], words[1:]
	}
	file := ""
	if action == "push" {
		if len(words) != 2 {
			return fail(envUsage, "say which target and which file")
		}
		file, words = words[1], words[:1]
	}
	a.args = words
	_, s, err := a.session("env")
	if err != nil {
		return err
	}
	u := a.ui
	u.Header("env "+action, s.Name)
	name := s.SettingsName()
	if name == "" {
		return fail("List it under shared in uploy.yaml, such as: shared: [.env]", "this project has no settings file")
	}
	if err := s.Authenticate(); err != nil {
		return err
	}
	switch action {
	case "push":
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		return a.saveSettings(s, data, nil)
	case "edit":
		return a.editSettings(s)
	}
	data, found, err := s.ReadSettings(a.ctx)
	if err != nil {
		return err
	}
	if !found {
		u.Println("  " + ui.Clean(s.SettingsPath()) + " is not on the server yet.")
		u.Println()
		u.Hint("uploy env edit " + s.Name)
		u.Println()
		return nil
	}
	u.Println("  " + u.Dim(ui.Clean(s.Target.Address()+":"+s.SettingsPath())))
	u.Println()
	if keys := envKeys(name, data); keys != nil {
		var rows [][]string
		for _, k := range keys {
			rows = append(rows, []string{ui.Clean(k[0]), k[1]})
		}
		u.Table([]string{"SETTING", "VALUE"}, rows, nil)
	} else {
		u.Printf("  %d lines, %s. Its contents are not shown.\n", bytes.Count(data, []byte("\n")), ui.Bytes(int64(len(data))))
	}
	for _, n := range s.Servers()[1:] {
		other, ok, err := n.ReadSettings(a.ctx)
		if err != nil {
			return err
		}
		if !ok || !bytes.Equal(other, data) {
			u.Println()
			u.Warn(ui.Clean(n.Target.Address()) + " has a different file")
		}
	}
	u.Println()
	return nil
}

var envLine = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_.]*)\s*=(.*)$`)

// envKeys lists the names in an environment file without any value. It returns
// nil for other kinds of file.
func envKeys(name string, data []byte) [][2]string {
	if !strings.HasPrefix(path.Base(name), ".env") {
		return nil
	}
	out := [][2]string{}
	quote := byte(0) // inside a value that runs over several lines
	for _, line := range strings.Split(string(data), "\n") {
		if quote != 0 {
			if strings.IndexByte(line, quote) >= 0 {
				quote = 0
			}
			continue
		}
		m := envLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		value, state := strings.TrimSpace(m[2]), "set"
		if value == "" || value == `""` || value == "''" {
			state = "empty"
		}
		if value != "" && (value[0] == '"' || value[0] == '\'') && strings.IndexByte(value[1:], value[0]) < 0 {
			quote = value[0]
		}
		out = append(out, [2]string{m[1], state})
	}
	return out
}

func (a *app) editSettings(s *deploy.Session) error {
	u := a.ui
	if !u.Interactive() || a.o.json || a.o.quiet {
		return fail("Send a file instead: uploy env push "+s.Name+" <file>", "editing needs a terminal")
	}
	data, found, err := s.ReadSettings(a.ctx)
	if err != nil {
		return err
	}
	if !found {
		// Start from the project's example, when it has one.
		if example, err := os.ReadFile(filepath.Join(a.projectDir(), s.SettingsName()+".example")); err == nil {
			data = example
			u.Info(u.Dim("Starting from " + s.SettingsName() + ".example"))
		}
	}
	dir, err := os.MkdirTemp("", "uploy-settings-")
	if err != nil {
		return err
	}
	for _, n := range s.Servers()[1:] {
		if other, ok, err := n.ReadSettings(a.ctx); err == nil && (!ok || !bytes.Equal(other, data)) && found {
			u.Warn(ui.Clean(n.Target.Address()) + " has a different file. Saving replaces it with yours.")
		}
	}
	local := filepath.Join(dir, path.Base(s.SettingsName()))
	if err := os.WriteFile(local, data, 0o600); err != nil {
		return err
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "windows":
		if editor == "" {
			editor = "notepad"
		}
		cmd = exec.CommandContext(a.ctx, editor, local)
	default:
		if editor == "" {
			editor = "vi"
		}
		cmd = exec.CommandContext(a.ctx, "sh", "-c", editor+` "$1"`, "sh", local)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.RemoveAll(dir)
		return fail("Set EDITOR to the editor you use.", "the editor %q did not finish: %v", editor, err)
	}
	edited, err := os.ReadFile(local)
	if err != nil {
		return err
	}
	if found && bytes.Equal(edited, data) || len(bytes.TrimSpace(edited)) == 0 {
		os.RemoveAll(dir)
		u.Info("Nothing changed.")
		u.Println()
		return nil
	}
	// The copy stays until the server has it, so that no edit is lost.
	if err := a.saveSettings(s, edited, data); err != nil {
		u.Warn("Your edited copy is in " + local)
		return err
	}
	os.RemoveAll(dir)
	return nil
}

// saveSettings writes the file to every server. seen is what was read before
// editing, to notice a change made in the meantime.
func (a *app) saveSettings(s *deploy.Session, data, seen []byte) error {
	u := a.ui
	if len(bytes.TrimSpace(data)) == 0 {
		return fail("", "the file is empty, so nothing was changed")
	}
	where := s.SettingsPath()
	if a.o.dryRun {
		u.Hint("Dry run: " + where + " was not changed.")
		return nil
	}
	if err := a.approve(s, "change the settings", fmt.Sprintf("Replace %s on %s?", path.Base(where), s.Name)); err != nil {
		return err
	}
	unlock, err := s.Lock(a.ctx)
	if err != nil {
		return err
	}
	defer unlock()
	if seen != nil {
		now, found, err := s.ReadSettings(a.ctx)
		if err != nil {
			return err
		}
		if found && !bytes.Equal(now, seen) {
			return fail("Run the command again to edit the new version.", "the file changed on the server while you were editing")
		}
	}
	for _, n := range s.Servers() {
		step := u.Step("Saving to " + n.Target.Address())
		if err := n.WriteSettings(a.ctx, data); err != nil {
			step.Fail()
			return fail("Servers listed above with a tick have the new file. Run the command again for the rest.",
				"could not save on %s\n%v", n.Target.Address(), err)
		}
		n.ApplySettings(a.ctx)
		step.Done("")
	}
	s.Gather()
	a.showWarnings(s)
	a.record("settings", s.Name, path.Base(where), "ok")
	u.Println()
	u.Success("Saved " + where)
	u.Println()
	return nil
}
