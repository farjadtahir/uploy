package config

import "testing"

func TestPortInsideHostIsRefused(t *testing.T) {
	for _, bad := range []string{"web1:2200", "10.0.0.1:22", "[::1]:22"} {
		if ValidHost(bad) == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	for _, good := range []string{"web1", "10.0.0.1", "[::1]", "fe80::1%eth0"} {
		if err := ValidHost(good); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
}
