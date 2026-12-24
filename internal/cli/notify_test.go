package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/farjadtahir/uploy/internal/config"
	"github.com/farjadtahir/uploy/internal/deploy"
)

func TestNotify(t *testing.T) {
	var got []notice
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n notice
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &n); err != nil {
			t.Error(err)
		}
		got = append(got, n)
	}))
	defer server.Close()
	t.Setenv("HOOK", server.URL+"/secret")

	c := &config.Config{Project: "shop", Notify: []config.Notify{
		{URL: "${HOOK}"},
		{URL: "${HOOK}", On: []string{"failure"}},
		{URL: "${HOOK}", Targets: []string{"other"}},
		{URL: "${NOT_SET_ANYWHERE}"},
	}}
	s := &deploy.Session{Config: c, Name: "prod"}
	(&app{}).notify(c, s, "success", "20260101-000000", "")
	if len(got) != 1 || got[0].Event != "success" || !strings.Contains(got[0].Text, "Deployed shop to prod") {
		t.Fatalf("sent: %+v", got)
	}
	if len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "NOT_SET_ANYWHERE") {
		t.Fatalf("warnings: %v", s.Warnings)
	}
}

func TestNotifyErrorsDoNotShowTheAddress(t *testing.T) {
	err := post("http://127.0.0.1:1/T000/secret-token", nil)
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("got %v", err)
	}
}
