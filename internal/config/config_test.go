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
