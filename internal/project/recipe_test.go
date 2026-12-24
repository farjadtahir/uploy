package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectFrameworksAndFrontEnds(t *testing.T) {
	for _, c := range []struct {
		files          map[string]string
		recipe, folder string
	}{
		{map[string]string{"composer.json": `{"require":{"symfony/framework-bundle":"7.4.*"}}`}, "symfony", ""},
		{map[string]string{"composer.json": `{"require":{"codeigniter4/framework":"^4"}}`}, "codeigniter", ""},
		{map[string]string{"package.json": `{"scripts":{"build":"vite build"},"devDependencies":{"vite":"^7"}}`}, "static", "dist"},
		{map[string]string{"package.json": `{"scripts":{"build":"x"},"dependencies":{"react-scripts":"5"}}`}, "static", "build"},
		{map[string]string{"package.json": `{"scripts":{"build":"vite build"},"devDependencies":{"vite":"^7"}}`, "index.php": ""}, "php", ""},
		{map[string]string{"package.json": `{"dependencies":{"express":"5"}}`}, "static", ""},
		{map[string]string{"package.json": `{"scripts":{"start":"node ."},"dependencies":{"express":"5"}}`}, "node", ""},
		{map[string]string{"package.json": `{"scripts":{"start":"next start","build":"next build"},"dependencies":{"next":"16"}}`}, "node", ""},
		{map[string]string{"composer.json": `{"require":{"drupal/core-recommended":"^11"}}`}, "drupal", ""},
		{map[string]string{"composer.json": `{"require":{"craftcms/cms":"^5"}}`}, "craftcms", ""},
		{map[string]string{"composer.json": `{"require":{"cakephp/cakephp":"^5"}}`}, "cakephp", ""},
		{map[string]string{"composer.json": `{"require":{"yiisoft/yii2":"~2.0"}}`}, "yii2", ""},
	} {
		dir := t.TempDir()
		for name, body := range c.files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		recipe, _ := Detect(dir)
		folder, _ := Frontend(dir)
		if recipe != c.recipe || folder != c.folder {
			t.Errorf("%v: got %s %q, want %s %q", c.files, recipe, folder, c.recipe, c.folder)
		}
	}
}
