package deploy

// The server's settings file, such as .env, is kept between releases and never
// uploaded by a deploy. These functions read and write it on request.

import (
	"bytes"
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/remote"
	"github.com/farjadtahir/uploy/internal/transfer"
)

// SettingsName is the file of this project that holds the server's settings,
// or "" when it has none.
func (s *Session) SettingsName() string {
	if file := SettingsFile(s.Config.Recipe); file != "" {
		return file
	}
	shared := Shared(s.Config)
	for _, file := range []string{".env", "wp-config.php"} {
		if slices.Contains(shared, file) {
			return file
		}
	}
	return ""
}

// SettingsPath is where that file lives on the server.
func (s *Session) SettingsPath() string {
	if s.Target.FilesOnly() {
		return s.site(s.SettingsName())
	}
	return path.Join(s.Target.Path, "shared", s.SettingsName())
}

// ReadSettings returns the file of one server, and false when it is not there.
func (s *Session) ReadSettings(ctx context.Context) (data []byte, found bool, err error) {
	if s.Target.FilesOnly() {
		err = s.with(ctx, func(fs transfer.FS) error {
			var b bytes.Buffer
			switch err := fs.Get(s.SettingsPath(), &b); {
			case errors.Is(err, transfer.ErrNotExist):
				return nil
			case err != nil:
				return err
			}
			data, found = b.Bytes(), true
			return nil
		})
		return data, found, err
	}
	file := remote.Quote(s.SettingsPath())
	out, err := s.Server.Run(ctx, "if [ -e "+file+" ]; then echo 1; cat "+file+"; else echo 0; fi", nil)
	if err != nil {
		return nil, false, err
	}
	head, body, _ := strings.Cut(out, "\n")
	return []byte(body), head == "1", nil
}

// WriteSettings replaces the file of one server in one step. Over ssh the old
// version is kept in the state folder. The caller holds the lock.
func (s *Session) WriteSettings(ctx context.Context, data []byte) error {
	if s.Target.FilesOnly() {
		return s.with(ctx, func(fs transfer.FS) error {
			// Written in the protected state folder first, never beside the site.
			next := s.stateDir("settings.new")
			mkdirs(fs, path.Dir(s.SettingsPath()), map[string]bool{})
			if err := fs.Put(next, bytes.NewReader(data)); err != nil {
				return err
			}
			return fs.Rename(next, s.SettingsPath())
		})
	}
	file := remote.Quote(s.SettingsPath())
	old := s.at(".uploy", "settings")
	script := "set -e\numask 027\nmkdir -p " + remote.Quote(path.Dir(s.SettingsPath())) + " " + old + "\n" +
		"next=" + file + ".uploy-new\nrm -f \"$next\"\n" +
		// Copying first keeps the permissions and owner that the file has now.
		"if [ -f " + file + " ]; then cp -p " + file + " " + old + "/" + time.Now().UTC().Format("20060102-150405") + "; cp -p " + file + " \"$next\"; fi\n" +
		"cat > \"$next\"\nmv \"$next\" " + file + "\n" +
		"ls -1 " + old + " | sort -r | tail -n +6 | while read -r f; do rm -f " + old + "/\"$f\"; done\n" +
		s.history("settings", "changed")
	_, err := s.Server.Run(ctx, script, bytes.NewReader(data))
	return err
}

// ApplySettings makes the live release read the new settings.
func (s *Session) ApplySettings(ctx context.Context) {
	if s.Target.FilesOnly() {
		return
	}
	list := s.refreshCommands()
	if s.Config.Recipe == "laravel" && RecipeSteps(s.Config) {
		list = append([]Command{{Run: "php artisan config:cache", Source: "recipe"}}, list...)
	}
	for _, c := range list {
		script := "[ -e " + s.at("current") + " ] || exit 0\ncd " + s.at("current") + " || exit 1\n" + c.shell()
		if _, err := s.Server.Run(ctx, script, nil); err != nil {
			s.warnf("The settings were saved, but this step failed: "+c.Run, err)
		}
	}
}

// Gather moves the other servers' warnings to this session.
func (s *Session) Gather() { s.gather() }
