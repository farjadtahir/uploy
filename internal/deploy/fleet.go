package deploy

// A target with several hosts is handled as one: the same release goes to
// every server, and they switch and roll back together.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/farjadtahir/uploy/internal/project"
)

// Servers lists the sessions of a target, the first server first.
func (s *Session) Servers() []*Session { return append([]*Session{s}, s.peers...) }

// gather moves the other servers' warnings to the session the caller reads.
func (s *Session) gather() {
	for _, p := range s.peers {
		for _, w := range p.Warnings {
			s.Warnings = append(s.Warnings, p.Target.Address()+": "+w)
		}
		p.Warnings = nil
	}
}

type labelled struct {
	Reporter
	host string
}

func (l labelled) Begin(label string) { l.Reporter.Begin(label + "  on " + l.host) }

func (s *Session) labelled(rep Reporter, n *Session) Reporter {
	if len(s.peers) == 0 {
		return rep
	}
	return labelled{rep, n.Target.Address()}
}

func (s *Session) on(n *Session, err error) error {
	if err == nil || len(s.peers) == 0 {
		return err
	}
	return &ServerError{Host: n.Target.Address(), Err: err}
}

// ServerError says which of several servers an error came from.
type ServerError struct {
	Host string
	Err  error
}

func (e *ServerError) Error() string { return e.Host + ": " + e.Err.Error() }
func (e *ServerError) Unwrap() error { return e.Err }

// CanUndo reports whether any server had a release before this plan.
func (p *Plan) CanUndo() bool {
	return p.Previous != "" || slices.ContainsFunc(p.others, func(o *Plan) bool { return o.Previous != "" })
}

// Undo takes each server back to the release it had before this plan was
// applied. stayed lists those that had none, which still run the new one. The
// caller holds the lock.
func (s *Session) Undo(ctx context.Context, p *Plan) (stayed []string, err error) {
	defer s.gather()
	plans := append([]*Plan{p}, p.others...)
	for i, n := range s.Servers() {
		if i >= len(plans) || plans[i].Previous == "" {
			stayed = append(stayed, n.Target.Address())
			continue
		}
		if failed := n.rollback(ctx, plans[i].Previous); failed != nil && err == nil {
			err = s.on(n, failed)
		}
	}
	return stayed, err
}

// State reads what is live. With several servers it is the first one's, and
// Differ names those that are on another release.
func (s *Session) State(ctx context.Context) (*State, error) {
	st, err := s.state(ctx)
	if err != nil {
		return nil, s.on(s, err)
	}
	for _, p := range s.peers {
		p.Adopt = s.Adopt
		other, err := p.state(ctx)
		if err != nil {
			return nil, s.on(p, err)
		}
		st.peers = append(st.peers, other)
		// A server that was never deployed to is new, not out of step.
		if other.Current != "" && other.Current != st.Current {
			st.Differ = append(st.Differ, p.Target.Address())
			st.Partial = true
		}
	}
	return st, nil
}

// Moved reports whether any server changed since the plan was made.
func (s *Session) Moved(st *State, p *Plan) bool {
	if st.Current != p.Previous || len(st.peers) != len(p.others) {
		return true
	}
	for i, other := range st.peers {
		if other.Current != p.others[i].Previous {
			return true
		}
	}
	return false
}

// ServerPlan is what a deploy changes on one of several servers.
type ServerPlan struct {
	Server   string `json:"server"`
	Previous string `json:"previous_release,omitempty"`
	Added    int    `json:"added"`
	Changed  int    `json:"changed"`
	Removed  int    `json:"removed"`
}

// NewPlan compares the local project with every server of the target.
func (s *Session) NewPlan(dir string, local *project.Result, state *State) *Plan {
	p := s.newPlan(dir, local, state)
	if len(s.peers) == 0 {
		return p
	}
	ids := []string{p.ID}
	summary := func(q *Plan) ServerPlan {
		return ServerPlan{q.Server, q.Previous, len(q.Changes.Added), len(q.Changes.Changed), len(q.Changes.Removed)}
	}
	p.Servers = []ServerPlan{summary(p)}
	for i, peer := range s.peers {
		q := peer.newPlan(dir, local, state.peers[i])
		once := func(c Command) bool { return c.Once }
		q.BeforeActivate = slices.DeleteFunc(q.BeforeActivate, once)
		q.AfterActivate = slices.DeleteFunc(q.AfterActivate, once)
		p.others = append(p.others, q)
		p.Servers = append(p.Servers, summary(q))
		p.Partial = p.Partial || q.Partial
		p.Adopting = p.Adopting || q.Adopting
		if q.MissingEnv && !p.MissingEnv {
			p.MissingEnv, p.SettingsFile, p.Server = true, q.SettingsFile, q.Server
		}
		ids = append(ids, q.ID)
	}
	blob, _ := json.Marshal(ids)
	sum := sha256.Sum256(blob)
	p.ID = hex.EncodeToString(sum[:6])
	return p
}

// UpToDate reports whether no server has anything to receive or to run.
func (p *Plan) UpToDate() bool {
	for _, q := range append([]*Plan{p}, p.others...) {
		required := slices.ContainsFunc(q.AfterActivate, func(c Command) bool { return !c.Optional })
		if q.Previous == "" || q.Partial || !q.Changes.Empty() || len(q.BeforeActivate) > 0 || required {
			return false
		}
	}
	return true
}

// Lock stops two changes to one target at the same time, on every server.
func (s *Session) Lock(ctx context.Context) (func(), error) {
	var held []func()
	release := func() {
		for _, unlock := range held {
			unlock()
		}
	}
	for _, n := range s.Servers() {
		unlock, err := n.lock(ctx)
		if err != nil {
			release()
			return nil, s.on(n, err)
		}
		held = append(held, unlock)
	}
	return release, nil
}

// Unlock removes the deploy lock from every server.
func (s *Session) Unlock(ctx context.Context) error {
	for _, n := range s.Servers() {
		if err := n.unlock(ctx); err != nil {
			return s.on(n, err)
		}
	}
	return nil
}

// Rollback goes back to an earlier release on every server that has it. The
// caller holds the lock.
func (s *Session) Rollback(ctx context.Context, id string) error {
	if len(s.peers) == 0 {
		return s.rollback(ctx, id)
	}
	if !namePattern.MatchString(id) {
		return fmt.Errorf("%q is not a release name", id)
	}
	// Look everywhere first, so that nothing is switched when a server is away.
	var have []*Session
	for i, n := range s.Servers() {
		out, err := n.Server.Run(ctx, "if test -d "+n.at("releases", id)+"; then echo yes; fi", nil)
		if err != nil {
			return s.on(n, err)
		}
		switch {
		case strings.TrimSpace(out) == "yes":
			have = append(have, n)
		case i == 0:
			return s.on(n, fmt.Errorf("release %s is not on the server", id))
		default:
			s.Warnings = append(s.Warnings, n.Target.Address()+" does not have release "+id+", so it was left as it is")
		}
	}
	defer s.gather()
	var first error
	for _, n := range have {
		if err := n.rollback(ctx, id); err != nil && first == nil {
			first = s.on(n, err)
		}
	}
	return first
}

// Check confirms that every server can take a deploy. It changes nothing.
func (s *Session) Check(ctx context.Context) ([]CheckItem, error) {
	var all []CheckItem
	for _, n := range s.Servers() {
		items, err := n.check(ctx)
		if err != nil {
			return nil, s.on(n, err)
		}
		if len(s.peers) > 0 {
			for i := range items {
				items[i].Name = n.Target.Address() + "  " + items[i].Name
			}
		}
		all = append(all, items...)
	}
	return all, nil
}
