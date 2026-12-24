package project

import (
	"slices"
	"testing"
)

func TestRiskyUploadsAreNamed(t *testing.T) {
	m := Manifest{"index.php": {}, "db/Dump.SQL": {}, "backup.zip": {}, ".npmrc": {}, "credentials.json": {}, "vendor/pkg/install.sql": {}}
	want := []string{".npmrc", "backup.zip", "credentials.json", "db/Dump.SQL"}
	if got := Risky(m); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for _, key := range []string{"id_ecdsa", "keys/id_dsa"} {
		if !Secret(key) {
			t.Errorf("%s would be uploaded", key)
		}
	}
}
