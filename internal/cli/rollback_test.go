package cli

import (
	"strings"
	"testing"
)

func TestRollbackRefusesAReleaseWithoutTo(t *testing.T) {
	err := (&app{args: []string{"staging", "42"}}).rollbackCmd()
	if err == nil {
		t.Fatal("the extra word was ignored")
	}
	var p *problem
	message, next := explain(err, &app{})
	if !strings.Contains(message, `"42"`) || !strings.Contains(next, "uploy rollback staging --to 42") {
		t.Errorf("unhelpful: %q %q %T", message, next, p)
	}
}
