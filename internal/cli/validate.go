package cli

import (
	"os"
	"strings"

	"github.com/farjadtahir/uploy/internal/ui"
)

// validateCmd checks the whole config, every target included, without
// connecting anywhere. A plain load only checks what the next command needs.
func (a *app) validateCmd() error {
	c, err := a.load()
	if err != nil {
		return err
	}
	type result struct {
		Target string `json:"target"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}
	var results []result
	bad := 0
	for _, name := range c.TargetNames() {
		r := result{Target: name, OK: true}
		t, err := c.Resolve(name)
		switch {
		case err != nil:
			r.OK, r.Detail = false, strings.TrimPrefix(err.Error(), "target "+name+", ")
		default:
			method := t.Method
			if method == "" {
				method = "ssh"
			}
			r.Detail = method + "  " + t.Address() + ":" + t.Path
			if v := t.PasswordEnv; v != "" && os.Getenv(v) == "" {
				r.Detail += "  (" + v + " is not set in this terminal)"
			}
		}
		if !r.OK {
			bad++
		}
		results = append(results, r)
	}
	if a.o.json {
		if err := a.emit(map[string]any{"valid": bad == 0 && len(results) > 0, "targets": results}); err != nil {
			return err
		}
		if bad > 0 || len(results) == 0 {
			return errSilent
		}
		return nil
	}
	u := a.ui
	u.Header("validate", "")
	for _, r := range results {
		line := r.Target + "  " + u.Dim(ui.Clean(r.Detail))
		if r.OK {
			u.Success(line)
		} else {
			u.Println("  " + u.Red("✗") + " " + r.Target + "  " + ui.Clean(r.Detail))
		}
	}
	u.Println()
	switch {
	case len(results) == 0:
		return fail("Add one with: uploy target add", "there are no targets yet")
	case bad > 0:
		return errSilent
	}
	u.Println("  uploy.yaml is valid. To test a connection, run: uploy check <target>")
	u.Println()
	return nil
}
