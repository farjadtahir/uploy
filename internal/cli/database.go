package cli

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/ui"
)

const dbUsage = `Use: uploy db backups <target>
     uploy db restore <target> [--to <backup>]`

func (a *app) dbCmd() error {
	if len(a.args) == 0 || (a.args[0] != "backups" && a.args[0] != "restore") {
		return fail(dbUsage, "say backups or restore")
	}
	action := a.args[0]
	a.args = a.args[1:]
	if len(a.args) > 1 {
		return fail(dbUsage, "db %s does not understand %q", action, ui.Clean(a.args[1]))
	}
	_, s, err := a.session("db " + action)
	if err != nil {
		return err
	}
	if err := s.CanBackUp(); err != nil {
		return err
	}
	u := a.ui
	if err := s.Authenticate(); err != nil {
		return err
	}
	list, err := s.Backups(a.ctx)
	if err != nil {
		return err
	}
	if action == "backups" && a.o.json {
		return a.emit(list)
	}
	u.Header("db "+action, s.Name)
	if len(list) == 0 {
		if action == "restore" {
			return fail("Backups are made before each deploy when uploy.yaml has database_backup: true", "there are no backups on %s", s.Target.Address())
		}
		u.Println("  No backups yet. Add database_backup: true to uploy.yaml to make one before each deploy.")
		u.Println()
		return nil
	}
	if action == "backups" {
		var rows [][]string
		for _, b := range list {
			rows = append(rows, []string{b.Name, b.At.Local().Format("2 Jan 15:04"), ui.Bytes(b.Bytes)})
		}
		u.Table([]string{"BACKUP", "TAKEN", "SIZE"}, rows, nil)
		u.Println()
		u.Hint("uploy db restore " + s.Name + " --to <backup>")
		u.Println()
		return nil
	}
	return a.restore(s, list)
}

func (a *app) restore(s *deploy.Session, list []deploy.Backup) error {
	u := a.ui
	i := slices.IndexFunc(list, func(b deploy.Backup) bool { return b.Name == a.o.to || b.File == a.o.to })
	if a.o.to == "" {
		if !u.Interactive() || a.o.json || a.o.quiet {
			return fail("List them with: uploy db backups "+s.Name, "say which backup with --to")
		}
		var opts []ui.Option
		for _, b := range list {
			opts = append(opts, ui.Option{Value: b.Name, Label: b.Name, Note: b.At.Local().Format("2 Jan 15:04") + "  " + ui.Bytes(b.Bytes)})
		}
		name, err := u.Select("Which backup?", opts, 0)
		if err != nil {
			return err
		}
		i = slices.IndexFunc(list, func(b deploy.Backup) bool { return b.Name == name })
	}
	if i < 0 {
		return fail("List them with: uploy db backups "+s.Name, "there is no backup called %q", ui.Clean(a.o.to))
	}
	b := list[i]
	u.KeyValues([][2]string{
		{"Server", s.Target.Address()},
		{"Backup", u.Accent(b.Name) + u.Dim("  taken "+b.At.Local().Format("2 Jan 15:04")+", "+ui.Bytes(b.Bytes))},
	})
	u.Println()
	u.Warn("This replaces the database with that copy. Everything written since it was taken will be lost.")
	u.Println("    " + u.Dim("A backup named after a release was taken before that release changed the database."))
	u.Println("    " + u.Dim("The current database is backed up first. Code is not changed: use uploy rollback for that."))
	u.Println()
	if a.o.dryRun {
		u.Hint("Dry run: nothing was changed.")
		u.Println()
		return nil
	}
	// Always the target's name: a plain yes is too easy for this.
	if a.o.confirm != s.Name {
		if a.o.confirm != "" || !u.Interactive() || a.o.json || a.o.quiet {
			return fail("Add --confirm "+s.Name+" once a person has approved it.", "restoring needs a person, so nothing was changed")
		}
		answer, err := u.Ask("Type "+s.Name+" to restore", "", "", nil)
		if err != nil {
			return err
		}
		if answer != s.Name {
			return ui.ErrCancelled
		}
		u.Println()
	}
	unlock, err := s.Lock(a.ctx)
	if err != nil {
		return err
	}
	defer unlock()

	up, err := s.Maintenance(a.ctx)
	if err != nil {
		return fail("Nothing was changed.", "could not put the site into maintenance mode\n%v", err)
	}
	// The site must come back even if the person presses Ctrl+C meanwhile.
	bringUp := func() error {
		if up == nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		return up(ctx)
	}
	step := u.Step("Backing up the current database")
	safety, err := s.BackUpBeforeRestore(a.ctx, b)
	if err != nil {
		step.Fail()
		next := "Nothing was changed."
		if bringUp() != nil {
			next += " The site is still in maintenance mode: uploy run " + s.Name + " -- php artisan up"
		}
		return fail(next, "%v", err)
	}
	step.Done(safety)
	step = u.Step("Restoring " + b.Name)
	extra, err := s.Restore(a.ctx, b)
	if err != nil {
		step.Fail()
		a.record("restore", s.Name, b.Name, "failed")
		next := "Check the database. To go back: uploy db restore " + s.Name + " --to " + safety
		if up != nil {
			next += "\nThe site is still in maintenance mode. When the data is right: uploy run " + s.Name + " -- php artisan up"
		}
		if strings.Contains(err.Error(), "The database was not changed.") {
			next = "The database is as it was."
			if bringUp() != nil {
				next += " The site is still in maintenance mode: uploy run " + s.Name + " -- php artisan up"
			}
		}
		return fail(next, "the restore did not finish\n%v", err)
	}
	step.Done("")
	a.record("restore", s.Name, b.Name, "ok")
	if err := bringUp(); err != nil {
		u.Warn("The site is still in maintenance mode: uploy run " + s.Name + " -- php artisan up")
	}
	if len(extra) > 0 {
		u.Println()
		u.Warn("These tables were not in the backup and are still there: " + ui.Clean(joinSome(extra)))
		u.Println("    " + u.Dim("A migration that creates one of them again will fail until you remove it."))
	}
	u.Println()
	u.Success("Restored " + b.Name + " on " + s.Name)
	u.Hint("Undo with: uploy db restore " + s.Name + " --to " + safety)
	u.Println()
	return nil
}

func joinSome(list []string) string {
	out := ""
	for i, v := range list {
		if i == 10 {
			return out + " and more"
		}
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}
