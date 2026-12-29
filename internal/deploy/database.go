package deploy

// Listing and restoring the backups that database_backup makes.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/remote"
)

// Backup is one saved copy of the database on the server.
type Backup struct {
	File  string    `json:"file"`
	Name  string    `json:"name"` // the release it was taken for, or before-restore-…
	Bytes int64     `json:"bytes"`
	At    time.Time `json:"at"`
}

var backupFile = regexp.MustCompile(`^((?:before-restore-)?[0-9]{8}-[0-9]{6}(?:-[0-9]{3})?)\.(?:sql|sqlite)\.gz$`)

// CanBackUp says why this target cannot use database backups, or nil.
func (s *Session) CanBackUp() error {
	if s.Target.FilesOnly() {
		return fmt.Errorf("%s uses %s, which cannot run commands on the server", s.Name, s.Target.Method)
	}
	if s.Config.Recipe != "laravel" && s.Config.Recipe != "symfony" {
		return errors.New("database backups work with the laravel and symfony recipes")
	}
	return nil
}

// Backups lists the saved copies, newest first.
func (s *Session) Backups(ctx context.Context) ([]Backup, error) {
	out, err := s.Server.Run(ctx, "cd "+s.at("backups")+" 2>/dev/null || exit 0\n"+
		`for f in *.gz; do if [ -f "$f" ]; then printf '%s %s\n' "$(wc -c < "$f")" "$f"; fi; done`, nil)
	if err != nil {
		return nil, err
	}
	var list []Backup
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		m := backupFile.FindStringSubmatch(fields[1])
		size, err := strconv.ParseInt(fields[0], 10, 64)
		if m == nil || err != nil {
			continue
		}
		stamp := strings.TrimPrefix(m[1], "before-restore-")
		at, _ := time.Parse("20060102-150405", stamp[:15])
		list = append(list, Backup{File: fields[1], Name: m[1], Bytes: size, At: at})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At.After(list[j].At) })
	return list, nil
}

// database runs the backup script inside the live release.
func (s *Session) database(ctx context.Context, env map[string]string) (string, error) {
	set := "UPLOY_OK=\"$ok\" UPLOY_RECIPE=" + remote.Quote(s.Config.Recipe) + " UPLOY_BACKUPS=" + s.at("backups") +
		" UPLOY_KEEP=" + strconv.Itoa(s.Config.Keep())
	for _, key := range []string{"UPLOY_NAME", "UPLOY_PROTECT", "UPLOY_RESTORE"} {
		set += " " + key + "=" + remote.Quote(env[key])
	}
	script := "cd " + s.at("current") + " || exit 1\nok=$(mktemp) || exit 1\n" +
		set + " php <<'UPLOY_PHP'\n" + backupScript + "UPLOY_PHP\n" +
		"code=1; [ -s \"$ok\" ] && code=0; rm -f \"$ok\"; [ $code -eq 0 ]"
	return s.Server.Run(ctx, script, nil)
}

// BackUpBeforeRestore saves what is there now and returns its name. It never
// removes the backup that is about to be restored.
func (s *Session) BackUpBeforeRestore(ctx context.Context, restoring Backup) (string, error) {
	name := "before-restore-" + time.Now().UTC().Format("20060102-150405")
	_, err := s.database(ctx, map[string]string{"UPLOY_NAME": name,
		"UPLOY_PROTECT": path.Join(s.Target.Path, "backups", restoring.File)})
	return name, err
}

// Restore puts a backup back. It returns tables that exist now and were not in
// the backup, which MySQL and MariaDB leave in place.
func (s *Session) Restore(ctx context.Context, b Backup) (extra []string, err error) {
	if !backupFile.MatchString(b.File) {
		return nil, fmt.Errorf("%q is not a backup file", b.File)
	}
	out, err := s.database(ctx, map[string]string{"UPLOY_RESTORE": path.Join(s.Target.Path, "backups", b.File)})
	for _, line := range strings.Split(out, "\n") {
		if table, ok := strings.CutPrefix(line, "extra-table "); ok {
			extra = append(extra, table)
		}
	}
	return extra, err
}

// Maintenance puts a Laravel site into maintenance mode unless a person already
// has, and returns how to take it out again.
func (s *Session) Maintenance(ctx context.Context) (up func(context.Context) error, err error) {
	if s.Config.Recipe != "laravel" {
		return nil, nil
	}
	in := "cd " + s.at("current") + " || exit 1\n"
	out, err := s.Server.Run(ctx, in+"if [ -f storage/framework/down ]; then echo already; else php artisan down >&2; fi", nil)
	if err != nil || strings.TrimSpace(out) == "already" {
		return nil, err
	}
	return func(ctx context.Context) error {
		_, err := s.Server.Run(ctx, in+"php artisan up >&2", nil)
		return err
	}, nil
}
