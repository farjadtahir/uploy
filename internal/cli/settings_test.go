package cli

import (
	"reflect"
	"strings"
	"testing"
)

func TestEnvKeysNeverShowValues(t *testing.T) {
	got := envKeys(".env", []byte("# note\nAPP_KEY=base64:abc\nexport EMPTY=\nQ=\"\"\nKEY=\"-----BEGIN\nMIIsecret=\n-----END\"\nLAST=1\n"))
	want := [][2]string{{"APP_KEY", "set"}, {"EMPTY", "empty"}, {"Q", "empty"}, {"KEY", "set"}, {"LAST", "set"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if envKeys("wp-config.php", []byte("x=1")) != nil {
		t.Fatal("only environment files are listed")
	}
}

func TestWordsAfterDashesAreNotFlags(t *testing.T) {
	o, words, err := parse(strings.Fields("run prod --host web2 -- ls --json -q"))
	if err != nil || o.json || o.quiet || o.host != "web2" {
		t.Fatalf("%+v %v", o, err)
	}
	if want := []string{"run", "prod", "ls", "--json", "-q"}; !reflect.DeepEqual(words, want) {
		t.Fatalf("got %v", words)
	}
}
