package remote

import (
	"os/exec"
	"testing"
)

func TestQuoteSurvivesTheShell(t *testing.T) {
	for _, s := range []string{"plain", "it's", "$(id)", "a b; rm -rf /", "`x`", `\n"'`} {
		out, err := exec.Command("sh", "-c", "printf %s "+Quote(s)).Output()
		if err != nil || string(out) != s {
			t.Errorf("Quote(%q) gave %q, %v", s, out, err)
		}
	}
}
