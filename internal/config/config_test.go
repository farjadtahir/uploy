package config

import "testing"

func TestDangerousValuesAreRejected(t *testing.T) {
	for _, p := range []string{"", "/", "/var", "relative/path", "/var/www/../..", "/var/www/a\nb"} {
		if ValidPath(p) == nil {
			t.Errorf("path %q was accepted", p)
		}
	}
	for _, h := range []string{"", "-oProxyCommand=x", "a b", "a;b"} {
		if ValidHost(h) == nil {
			t.Errorf("host %q was accepted", h)
		}
	}
	if err := ValidPath("/var/www/app"); err != nil {
		t.Error(err)
	}
}

func TestSourceAndNodeModules(t *testing.T) {
	ssh := map[string]*Target{"a": {Host: "h", Path: "/var/www/a"}}
	for _, c := range []*Config{
		{Recipe: "laravel", Source: "git", NodeModules: true, Targets: ssh},
		{Recipe: "static", Source: "git", Targets: map[string]*Target{"a": {Method: "sftp", Host: "h", Path: "/a"}}},
	} {
		c.Project = "p"
		if err := c.Validate(); err != nil {
			t.Error(err)
		}
	}
	for name, c := range map[string]*Config{
		"unknown source":  {Recipe: "laravel", Source: "svn", Targets: ssh},
		"node recipe":     {Recipe: "node", NodeModules: true, Targets: ssh},
		"also shared":     {Recipe: "laravel", NodeModules: true, Shared: []string{"node_modules"}, Targets: ssh},
		"without a shell": {Recipe: "laravel", NodeModules: true, Targets: map[string]*Target{"a": {Method: "sftp", Host: "h", Path: "/a"}}},
	} {
		c.Project = "p"
		if c.Validate() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
