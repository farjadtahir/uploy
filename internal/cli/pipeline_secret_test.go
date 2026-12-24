package cli

import (
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
)

// Variables are shown in CI logs, so a webhook address must be a secret.
func TestWebhookIsASecretInPipelines(t *testing.T) {
	c := &config.Config{Project: "p", Recipe: "static",
		Notify:  []config.Notify{{URL: "${SLACK_URL}"}},
		Targets: map[string]*config.Target{"prod": {Host: "${HOST}", Path: "/srv/site"}},
	}
	p, err := newPipeline(c, t.TempDir(), "prod", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	out := p.github()
	for _, want := range []string{"SLACK_URL: ${{ secrets.SLACK_URL }}", "HOST: ${{ vars.HOST }}"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "vars.SLACK_URL") {
		t.Fatal("the webhook address is a plain variable")
	}
}
