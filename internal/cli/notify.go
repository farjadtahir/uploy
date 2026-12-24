package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/deploy"
	"github.com/farjadtahir/uploy/internal/guard"
)

// notice is what a webhook receives. Slack and Mattermost show "text"; the
// other fields are for your own services.
type notice struct {
	Text    string `json:"text"`
	Event   string `json:"event"`
	Project string `json:"project"`
	Target  string `json:"target"`
	Release string `json:"release,omitempty"`
	By      string `json:"by"`
}

// notify tells the configured webhooks what happened. Server output is never
// sent, and a webhook that fails never fails the deploy.
func (a *app) notify(c *config.Config, s *deploy.Session, event, release, detail string) {
	by := deploy.Actor()
	if s.Via != "" {
		by += " via " + s.Via
	}
	what := map[string]string{
		"success":  "Deployed " + c.Project + " to " + s.Name + ": release " + release,
		"failure":  "Deploy of " + c.Project + " to " + s.Name + " failed",
		"rollback": "Rolled back " + c.Project + " on " + s.Name + " to release " + release,
	}[event]
	if detail != "" {
		what += ": " + firstLine(guard.Redact(detail))
	}
	body, err := json.Marshal(notice{Text: what + " (by " + by + ")", Event: event, Project: c.Project, Target: s.Name, Release: release, By: by})
	if err != nil {
		return
	}
	for i, n := range c.Notify {
		if len(n.On) > 0 && !slices.Contains(n.On, event) || len(n.Targets) > 0 && !slices.Contains(n.Targets, s.Name) {
			continue
		}
		if err := post(n.URL, body); err != nil {
			s.Warnings = append(s.Warnings, fmt.Sprintf("Notification %d was not sent\n%v", i+1, err))
		}
	}
}

// reason names the step that failed. Other errors may hold text from the
// server, so nothing of them is sent.
func reason(err error) string {
	var failed *deploy.FailedError
	if errors.As(err, &failed) {
		return failed.Stage + " failed"
	}
	return ""
}

// post sends one message. Errors never repeat the address, which is a secret.
func post(address string, body []byte) error {
	var missing []string
	address = configVariable.ReplaceAllStringFunc(address, func(m string) string {
		key := configVariable.FindStringSubmatch(m)[1]
		v, ok := os.LookupEnv(key)
		if !ok {
			missing = append(missing, key)
		}
		return v
	})
	if len(missing) > 0 {
		return errors.New("set this environment variable first: " + strings.Join(missing, ", "))
	}
	if err := config.ValidWebhook(address); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return errors.New("the webhook address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	// A redirect could send the message somewhere nobody agreed to.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		var u *url.Error
		if errors.As(err, &u) {
			err = u.Err
		}
		return fmt.Errorf("could not reach the webhook: %w", err)
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("the webhook answered %s", res.Status)
	}
	return nil
}

// webhookShown is a webhook address as it may be put on screen: variables stay
// as names, and the secret part of a written address is left out.
func webhookShown(address string) string {
	if strings.Contains(address, "${") {
		return address
	}
	u, err := url.Parse(address)
	if err != nil {
		return "a webhook"
	}
	return u.Scheme + "://" + u.Host + "/…"
}
