package deploy

import (
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/project"
)

// Migrations change a database the servers share, so only the first runs them.
func TestOnlyTheFirstServerMigrates(t *testing.T) {
	c := &config.Config{Project: "p", Recipe: "laravel", Targets: map[string]*config.Target{
		"prod": {Hosts: []string{"a", "deploy@b"}, Path: "/srv/site"},
	}}
	s, err := NewSession(c, "prod")
	if err != nil {
		t.Fatal(err)
	}
	if got := len(s.Servers()); got != 2 {
		t.Fatalf("servers: %d", got)
	}
	if got := s.peers[0].Target.Address(); got != "deploy@b" {
		t.Fatalf("second server: %s", got)
	}
	state := &State{Manifest: project.Manifest{}, HasEnv: true}
	state.peers = []*State{{Manifest: project.Manifest{}, HasEnv: true}}
	p := s.NewPlan(t.TempDir(), &project.Result{Files: project.Manifest{}}, state)
	migrates := func(q *Plan) bool {
		for _, c := range q.BeforeActivate {
			if strings.Contains(c.Run, "migrate") {
				return true
			}
		}
		return false
	}
	if !migrates(p) || len(p.others) != 1 || migrates(p.others[0]) {
		t.Fatalf("first: %v, others: %+v", migrates(p), p.others)
	}
	if len(p.others[0].BeforeActivate) == 0 {
		t.Fatal("the second server still needs composer and caches")
	}
}

func TestHostAndHostsTogetherAreRefused(t *testing.T) {
	c := &config.Config{Project: "p", Recipe: "static", Targets: map[string]*config.Target{
		"prod": {Host: "a", Hosts: []string{"b"}, Path: "/srv/site"},
	}}
	if err := c.Validate(); err == nil {
		t.Fatal("expected an error")
	}
}
