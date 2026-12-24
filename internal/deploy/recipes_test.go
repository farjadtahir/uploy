package deploy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
)

func files(t *testing.T, names map[string]string) string {
	dir := t.TempDir()
	for name, body := range names {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Without a package manager on the server, the packages must be uploaded, and
// the server's own settings must still stay where they are.
func TestPackagesAreUploadedWhenTheServerCannotInstallThem(t *testing.T) {
	dir := files(t, map[string]string{"vendor/autoload.php": "", "config/app_local.php": "secret",
		"web/sites/default/settings.php": "secret", "web/core/index.php": ""})
	off := false
	for _, recipe := range []string{"laravel", "symfony", "codeigniter", "drupal", "cakephp", "yii2", "craftcms"} {
		for _, steps := range []*bool{nil, &off} {
			res, err := Scan(&config.Config{Recipe: recipe, RecipeSteps: steps}, dir)
			if err != nil {
				t.Fatal(err)
			}
			if _, sent := res.Files["vendor/autoload.php"]; sent != (steps != nil) {
				t.Errorf("%s, recipe steps off %v: vendor uploaded %v", recipe, steps != nil, sent)
			}
			own := map[string]string{"drupal": "web/sites/default/settings.php", "cakephp": "config/app_local.php"}[recipe]
			if _, sent := res.Files[own]; sent {
				t.Errorf("%s uploaded its server settings", recipe)
			}
		}
	}
}

func TestRecipeCommands(t *testing.T) {
	drush := files(t, map[string]string{"composer.json": `{"require":{"drush/drush":"^13"}}`})
	for _, c := range []struct {
		recipe, dir string
		live        bool
		want        string
	}{
		{"drupal", drush, false, "composer"},
		{"drupal", drush, true, "composer | vendor/bin/drush updatedb --yes | vendor/bin/drush cache:rebuild"},
		{"drupal", t.TempDir(), true, "composer"},
		{"craftcms", drush, false, "composer"},
		{"craftcms", drush, true, "composer | php craft up --interactive=0"},
		{"cakephp", files(t, map[string]string{"config/Migrations/a.php": ""}), false, "composer | bin/cake migrations migrate"},
		{"yii2", files(t, map[string]string{"migrations/a.php": ""}), false, "composer | php yii migrate --interactive=0"},
		{"node", files(t, map[string]string{"package.json": `{"scripts":{"build":"x"}}`, "package-lock.json": "{}"}), false, "npm ci && npm run build && npm prune --omit=dev"},
		{"node", files(t, map[string]string{"package.json": `{}`, "yarn.lock": ""}), false, "yarn install --frozen-lockfile --production"},
	} {
		var got []string
		for _, cmd := range recipeCommands(&config.Config{Recipe: c.recipe}, c.dir, c.live) {
			if strings.HasPrefix(cmd.Run, "composer ") {
				cmd.Run = "composer"
			}
			got = append(got, cmd.Run)
		}
		if strings.Join(got, " | ") != c.want {
			t.Errorf("%s live=%v: got %q, want %q", c.recipe, c.live, got, c.want)
		}
	}
}

func TestNodeNeedsSSH(t *testing.T) {
	c := &config.Config{Project: "p", Recipe: "node", Targets: map[string]*config.Target{
		"live": {Method: "sftp", Host: "h", User: "u", Path: "/public_html"}}}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "ssh") {
		t.Fatalf("got %v", err)
	}
}
