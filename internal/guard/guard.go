// Package guard holds what keeps an AI assistant in bounds: which configs a
// person has trusted, which plans they approved, the audit log and secret
// removal. Its files live in the user's own settings folder, never in a
// project, so a repository cannot ship its own approval.
package guard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/farjadtahir/uploy/internal/config"
)

const (
	// RequestLife is how long an assistant's request waits for a person.
	RequestLife = time.Hour
	// ApprovalLife is how long an approval stays usable.
	ApprovalLife = 15 * time.Minute
)

// Request is something an assistant asked to do.
type Request struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"` // "deploy" or "rollback"
	Target  string    `json:"target"`
	Config  string    `json:"config"`
	To      string    `json:"to,omitempty"` // release to roll back to
	Created time.Time `json:"created"`
}

// Approval is a person's yes to exactly one plan, usable once.
type Approval struct {
	Request
	Plan     string    `json:"plan"` // what was shown and approved
	Approved time.Time `json:"approved"`
}

func dir(parts ...string) (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	d := filepath.Join(append([]string{base, "uploy"}, parts...)...)
	return d, os.MkdirAll(d, 0o700)
}

func key(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:16])
}

var requestID = regexp.MustCompile(`^[a-f0-9]{12}$`)

// fileHash covers the config and every file it imports.
func fileHash(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	imports, err := config.ImportedFiles(file)
	if err != nil {
		return "", err
	}
	for _, name := range imports {
		more, err := os.ReadFile(name)
		if err != nil {
			return "", err
		}
		part := sha256.Sum256(more)
		data = append(append(data, 0), part[:]...)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// Trust records that a person accepted this config as it is now.
func Trust(config string) error {
	d, err := dir("trusted")
	if err != nil {
		return err
	}
	h, err := fileHash(config)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(d, key(config)), []byte(h), 0o600)
}

// Trusted reports whether the config is unchanged since a person trusted it.
func Trusted(config string) bool {
	d, err := dir("trusted")
	if err != nil {
		return false
	}
	saved, err := os.ReadFile(filepath.Join(d, key(config)))
	if err != nil {
		return false
	}
	h, err := fileHash(config)
	return err == nil && h == string(saved)
}

func path(kind, config, id string) (string, error) {
	if !requestID.MatchString(id) {
		return "", errors.New("that is not a request ID")
	}
	d, err := dir(kind)
	if err != nil {
		return "", err
	}
	return filepath.Join(d, id+"-"+key(config)+".json"), nil
}

func save(kind, config, id string, v any) error {
	p, err := path(kind, config, id)
	if err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}

// Ask stores a request for a person to look at.
func Ask(r Request) error { return save("requests", r.Config, r.ID, r) }

// Pending returns the requests that are still waiting, oldest first.
func Pending() ([]Request, error) {
	d, err := dir("requests")
	if err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(d, "*.json"))
	if err != nil {
		return nil, err
	}
	var out []Request
	for _, f := range files {
		var r Request
		data, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(data, &r) != nil || time.Since(r.Created) > RequestLife {
			_ = os.Remove(f)
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// Approve turns a request into a single use approval for plan.
func Approve(r Request, plan string) error {
	if err := save("approvals", r.Config, r.ID, Approval{Request: r, Plan: plan, Approved: time.Now()}); err != nil {
		return err
	}
	return Forget("requests", r)
}

// Forget removes a request.
func Forget(kind string, r Request) error {
	p, err := path(kind, r.Config, r.ID)
	if err != nil {
		return err
	}
	return os.Remove(p)
}

// Take returns and deletes the approval, so it cannot be used twice.
func Take(config, id string) (*Approval, bool) {
	p, err := path("approvals", config, id)
	if err != nil {
		return nil, false
	}
	// Renaming first means two callers cannot both take it.
	claimed := p + ".used"
	if os.Rename(p, claimed) != nil {
		return nil, false
	}
	defer os.Remove(claimed)
	var a Approval
	data, err := os.ReadFile(claimed)
	if err != nil || json.Unmarshal(data, &a) != nil || a.Config != config || a.ID != id || time.Since(a.Approved) > ApprovalLife {
		return nil, false
	}
	return &a, true
}

// Entry is one line of the audit log.
type Entry struct {
	Time   string `json:"time"`
	Who    string `json:"who"`
	Via    string `json:"via"` // "ai" or "terminal"
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
	Detail string `json:"detail,omitempty"`
	Result string `json:"result"`
}

// Log appends to the audit log.
func Log(e Entry) error {
	d, err := dir()
	if err != nil {
		return err
	}
	e.Time = time.Now().UTC().Format(time.RFC3339)
	e.Detail = Redact(e.Detail)
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(d, "audit.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(data, '\n'))
	return err
}

// Entries returns the newest n audit lines, oldest first.
func Entries(n int) ([]Entry, error) {
	d, err := dir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(d, "audit.log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []Entry
	for _, l := range strings.Split(string(data), "\n") {
		var e Entry
		if json.Unmarshal([]byte(l), &e) == nil && e.Time != "" {
			out = append(out, e)
		}
	}
	return out[max(0, len(out)-n):], err
}

var secretPatterns = []struct {
	re   *regexp.Regexp
	with string
}{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(-----END [A-Z ]*PRIVATE KEY-----|$)`), "[removed private key]"},
	{regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s:@'"]*:[^/\s@'"]+@`), "${1}[removed]@"},
	{regexp.MustCompile(`(?i)\b(authorization:\s*(?:bearer|basic|token)\s+)\S+`), "${1}[removed]"},
	{regexp.MustCompile(`(?i)\b([A-Z0-9_.-]*(?:password|passwd|pwd|secret|token|api[_-]?key|access[_-]?key|app_key|private[_-]?key)[A-Z0-9_.-]*["']?\s*(?:=>|[=:])\s*)("[^"\n]*"|'[^'\n]*'|[^\s,;]+)`), "${1}[removed]"},
	{regexp.MustCompile(`(?i)(identified by\s+|using password:\s*)('[^']*'|\S+)`), "${1}[removed]"},
	{regexp.MustCompile(`(\s-{1,2}(?:password|token|secret)[ =])\S+`), "${1}[removed]"},
	{regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|sk-[A-Za-z0-9_-]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|base64:[A-Za-z0-9+/]{30,}=*)`), "[removed]"},
}

// Redact removes things that look like secrets. It lowers the risk of a leak;
// it cannot recognise every secret.
func Redact(s string) string {
	for _, p := range secretPatterns {
		s = p.re.ReplaceAllString(s, p.with)
	}
	return s
}
