// Package deploy plans releases and applies them on a server.
//
// Server layout:
//
//	<path>/releases/<id>   one folder per deploy
//	<path>/shared          files kept between releases
//	<path>/current         link to the live release
//	<path>/.uploy          manifests, lock and history
package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/project"
	"github.com/farjadtahir/uploy/internal/remote"
	"github.com/farjadtahir/uploy/internal/transfer"
)

// Release is one deploy that reached the live link.
type Release struct {
	ID       string `json:"id"`
	Previous string `json:"previous,omitempty"`
	Commit   string `json:"commit,omitempty"`
	Dirty    bool   `json:"dirty,omitempty"`
	By       string `json:"by,omitempty"`
	At       string `json:"at"`
	Files    int    `json:"files"`
	Current  bool   `json:"current,omitempty"`
	// Adopted marks the release another tool had live when UpLoy took over.
	Adopted bool `json:"adopted,omitempty"`
}

// State is what is on the server now.
type State struct {
	Current  string
	HasEnv   bool
	Releases []Release // newest first
	Manifest project.Manifest
	// Partial is set when an earlier file deploy stopped half way. Dirty lists
	// the files that may or may not have been replaced.
	Partial bool
	Dirty   []string
	// Differ names servers that are on another release than the first one.
	Differ []string
	peers  []*State
}

// Find returns the release with id.
func (s *State) Find(id string) (Release, bool) {
	for _, r := range s.Releases {
		if r.ID == id {
			return r, true
		}
	}
	return Release{}, false
}

var (
	idPattern = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}(-[0-9]{3})?$`)
	// namePattern also allows release folders of other tools, such as 42.
	namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
)

// foreign reports whether a release was made by another tool.
func foreign(id string) bool { return id != "" && !idPattern.MatchString(id) }

// ForeignError means the live release was made by another tool, and nobody has
// said that UpLoy may take the site over.
type ForeignError struct{ Path, Release string }

func (e *ForeignError) Error() string {
	return fmt.Sprintf("%s/current points to release %s, which UpLoy did not create", e.Path, e.Release)
}

// Session talks to one target.
type Session struct {
	Config *config.Config
	Name   string
	Target *config.Target
	Server remote.Server
	// Password asks the person for an FTP password when nothing else provides it.
	Password func(account string) (string, error)
	password string
	// Via is added to the history when something other than a person drives.
	Via string
	// Adopt allows taking over a site whose live release another tool made.
	Adopt bool
	// Warnings lists steps that failed after the live release had changed.
	Warnings []string
	// peers are the other servers of a target with several hosts.
	peers []*Session
	// dial replaces the network in tests.
	dial func(context.Context) (transfer.FS, error)
}

// by names whoever is deploying.
func (s *Session) by() string {
	if s.Via != "" {
		return Actor() + " via " + s.Via
	}
	return Actor()
}

// NewSession resolves a target from the config.
func NewSession(c *config.Config, name string) (*Session, error) {
	t, err := c.Resolve(name)
	if err != nil {
		return nil, err
	}
	one := func(t *config.Target) *Session {
		return &Session{Config: c, Name: name, Target: t, Server: remote.Server{
			Host: t.Host, User: t.User, Port: t.Port, IdentityFile: expandHome(t.IdentityFile),
		}}
	}
	s := one(t)
	for i := 1; i < len(t.Hosts); i++ {
		other := *t
		other.User, other.Host = config.SplitHost(t.Hosts[i], c.Targets[name].User)
		other.User = os.ExpandEnv(other.User)
		s.peers = append(s.peers, one(&other))
	}
	return s, nil
}

// at returns a quoted path below the target folder.
func (s *Session) at(parts ...string) string {
	return remote.Quote(path.Join(append([]string{s.Target.Path}, parts...)...))
}

// state reads the live release and its history of one server in one round trip.
func (s *Session) state(ctx context.Context) (*State, error) {
	if s.Target.FilesOnly() {
		return s.fileState(ctx)
	}
	script := `root=` + s.at() + `
cur=""
if [ -L "$root/current" ]; then
  link=$(readlink "$root/current"); cur=$(basename "$link")
  case "$link" in "releases/$cur"|"./releases/$cur"|"$root/releases/$cur") ;; *) cur="?";; esac
  [ -d "$root/releases/$cur" ] || cur="?"
elif [ -e "$root/current" ]; then cur="!"; fi
echo "$cur"
if [ -f "$root/shared/` + SettingsFile(s.Config.Recipe) + `" ]; then echo 1; else echo 0; fi
for f in "$root"/.uploy/manifests/*.meta; do
  [ -f "$f" ] && [ -d "$root/releases/$(basename "$f" .meta)" ] && cat "$f"
done
echo ---
if [ -n "$cur" ] && [ -f "$root/.uploy/manifests/$cur.json" ]; then cat "$root/.uploy/manifests/$cur.json"; fi`
	out, err := s.Server.Run(ctx, script, nil)
	if err != nil {
		return nil, err
	}
	head, manifest, ok := strings.Cut(out, "---\n")
	lines := strings.Split(head, "\n")
	if !ok || len(lines) < 2 {
		return nil, errors.New("the server sent an unexpected reply; check that its shell prints nothing on login")
	}
	st := &State{Current: lines[0], HasEnv: lines[1] == "1", Manifest: project.Manifest{}}
	if st.Current == "!" {
		return nil, fmt.Errorf("%s/current is a real folder, not an UpLoy link.\nMove it aside first; UpLoy will not overwrite it.", s.Target.Path)
	}
	if st.Current != "" && !namePattern.MatchString(st.Current) {
		return nil, fmt.Errorf("%s/current does not point to a folder in releases, so UpLoy will not touch it", s.Target.Path)
	}
	for _, l := range lines[2:] {
		var r Release
		if json.Unmarshal([]byte(l), &r) == nil && (idPattern.MatchString(r.ID) || r.Adopted && namePattern.MatchString(r.ID)) {
			r.Current = r.ID == st.Current
			st.Releases = append(st.Releases, r)
		}
	}
	sort.Slice(st.Releases, func(i, j int) bool {
		a, b := st.Releases[i], st.Releases[j]
		if a.Adopted != b.Adopted {
			return b.Adopted // older than anything UpLoy made
		}
		return a.ID > b.ID
	})
	if _, known := st.Find(st.Current); foreign(st.Current) && !known && !s.Adopt {
		return nil, &ForeignError{s.Target.Path, st.Current}
	}
	if strings.TrimSpace(manifest) != "" {
		if err := json.Unmarshal([]byte(manifest), &st.Manifest); err != nil {
			return nil, fmt.Errorf("the file list of release %s on the server is damaged: %w", st.Current, err)
		}
	}
	return st, nil
}
