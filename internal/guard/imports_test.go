package guard

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChangingAnImportEndsTrust(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	file, other := filepath.Join(dir, "uploy.yaml"), filepath.Join(dir, "team.yaml")
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(file, "import: [team.yaml]\n")
	write(other, "tasks: {a: echo}\n")
	if err := Trust(file); err != nil {
		t.Fatal(err)
	}
	if !Trusted(file) {
		t.Fatal("not trusted")
	}
	write(other, "tasks: {a: rm -rf /}\n")
	if Trusted(file) {
		t.Fatal("a changed import is still trusted")
	}
	_ = os.Remove(other)
	if Trusted(file) {
		t.Fatal("a missing import is still trusted")
	}
}
