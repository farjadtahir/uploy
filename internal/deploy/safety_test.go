package deploy

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
)

func safetySession(recipe string, t *config.Target) *Session {
	return &Session{Config: &config.Config{Project: "p", Recipe: recipe}, Name: "production", Target: t}
}

func TestBackupRunsBeforeMigrations(t *testing.T) {
	s := safetySession("laravel", &config.Target{Path: "/var/www/app"})
	s.Config.Backup = true
	list := s.withBackup(recipeCommands(s.Config, t.TempDir(), false))
	if !strings.HasPrefix(list[0].Run, "composer ") || list[1].Run != "back up the database" || !strings.Contains(list[2].Run, "migrate") {
		t.Fatalf("wrong order: %v", list)
	}
	// An exit code of zero is not enough: the script must confirm the backup.
	if !strings.Contains(list[1].shell(), `[ -s "$ok" ]`) {
		t.Fatal("success is not confirmed")
	}
	s.Config.Backup = false
	if got := s.withBackup(nil); len(got) != 0 {
		t.Fatalf("backup added without being asked: %v", got)
	}
}

func TestRefreshCommands(t *testing.T) {
	s := safetySession("laravel", &config.Target{Path: "/var/www/app", Reload: "reload-php"})
	got := s.refreshCommands()
	if len(got) != 2 || got[0].Run != "reload-php" || got[1].Run != restartWorkers || !got[0].Optional || !got[1].Optional {
		t.Fatalf("got %v", got)
	}
	s.Target.Method = "sftp"
	if len(s.refreshCommands()) != 0 {
		t.Fatal("a files only target cannot run commands")
	}
}

func TestBranchAndCleanRules(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"symbolic-ref", "HEAD", "refs/heads/main"},
		{"-c", "user.name=t", "-c", "user.email=t@t.test", "commit", "-q", "--allow-empty", "-m", "one"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("git: %v %s", err, out)
		}
	}
	s := safetySession("php", &config.Target{Branch: "main", RequireClean: true})
	if got := s.rules(dir, "abc", false); len(got) != 0 {
		t.Fatalf("clean main was refused: %v", got)
	}
	if got := s.rules(dir, "abc", true); len(got) != 1 {
		t.Fatalf("uncommitted changes: %v", got)
	}
	if got := s.rules(dir, "", false); len(got) != 1 {
		t.Fatalf("no commit: %v", got)
	}
	s.Target.Branch = "release"
	if got := s.rules(dir, "abc", false); len(got) != 1 {
		t.Fatalf("wrong branch: %v", got)
	}

	// A CI service checks out a commit, so its variables name the branch.
	if out, err := exec.Command("git", "-C", dir, "checkout", "-q", "--detach").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	os.Unsetenv("GITHUB_REF_TYPE")
	t.Setenv("CI", "")
	t.Setenv("CI_COMMIT_BRANCH", "release")
	if len(s.rules(dir, "abc", false)) != 1 {
		t.Fatal("the variable was believed outside CI")
	}
	t.Setenv("CI", "true")
	t.Setenv("GITHUB_REF_TYPE", "")
	if got := s.rules(dir, "abc", false); len(got) != 0 {
		t.Fatalf("CI branch was not read: %v", got)
	}
}
