package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func repository(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"},
		{"-c", "user.name=t", "-c", "user.email=t@t.test", "commit", "-q", "-m", "one"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("git: %v %s", err, out)
		}
	}
	return dir
}

func TestExportHoldsOnlyTheCommit(t *testing.T) {
	dir := repository(t, map[string]string{"app/a.php": "committed", "run.sh": "#!/bin/sh", ".gitignore": "ignored.txt\n"})
	for name, body := range map[string]string{"app/a.php": "edited", "untracked.txt": "x", "ignored.txt": "x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	folder, commit, err := Export(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(folder)
	if data, _ := os.ReadFile(filepath.Join(folder, "app/a.php")); string(data) != "committed" {
		t.Errorf("exported %q instead of the committed file", data)
	}
	for _, name := range []string{"untracked.txt", "ignored.txt", ".git"} {
		if _, err := os.Stat(filepath.Join(folder, name)); err == nil {
			t.Errorf("%s was exported", name)
		}
	}
	if info, err := os.Stat(filepath.Join(folder, "run.sh")); err != nil || info.Mode()&0o100 == 0 {
		t.Errorf("the script is not executable: %v", err)
	}
	if now, _ := Git(dir); now != commit {
		t.Errorf("commit is %q, want %q", commit, now)
	}

	// A project in a subfolder of its repository exports that folder only.
	sub, _, err := Export(context.Background(), filepath.Join(dir, "app"))
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sub)
	if _, err := os.Stat(filepath.Join(sub, "a.php")); err != nil {
		t.Error("the subfolder's file is not at the top of the export")
	}
}

func TestExportRefusesWhatItCannotDeliver(t *testing.T) {
	if _, _, err := Export(context.Background(), t.TempDir()); err == nil {
		t.Error("a folder without git was exported")
	}
	// A submodule is found at the top and below a project in a subfolder.
	dir := repository(t, map[string]string{"app/a.php": "x"})
	for _, args := range [][]string{
		{"update-index", "--add", "--cacheinfo", "160000,1234567890123456789012345678901234567890,app/lib"},
		{"-c", "user.name=t", "-c", "user.email=t@t.test", "commit", "-q", "-m", "two"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git: %v %s", err, out)
		}
	}
	for _, from := range []string{dir, filepath.Join(dir, "app")} {
		if folder, _, err := Export(context.Background(), from); err == nil {
			os.RemoveAll(folder)
			t.Errorf("from %s a submodule would be missing from the site, and nothing said so", from)
		}
	}
}
