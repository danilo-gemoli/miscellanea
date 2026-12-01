package sso

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/danilo-gemoli/miscellanea/src/rh-sso/pkg/websession"
)

// Keep the no-JavaScript page variants self-contained: testing this standalone
// module must not require HTML captures from elsewhere in the repository.
func TestSSOPages(t *testing.T) {
	for _, tt := range []struct {
		name, body, tag, key, value, attr, want string
		login                                   bool
	}{
		{name: "noscript continue", body: `<form action="/continue"><noscript><input name="continue" value="CONTINUE"></noscript></form>`, tag: "input", key: "name", value: "continue", attr: "value", want: "CONTINUE", login: true},
		{name: "legacy login form", body: `<form id="login_form" method="post"></form>`, tag: "form", key: "id", value: "login_form", attr: "method", want: "post", login: true},
		{name: "login form", body: `<form id="login-form" method="post"></form>`, tag: "form", key: "id", value: "login-form", attr: "method", want: "post", login: true},
		{name: "noscript finish", body: `<noscript><a id="finishLoginLink" href="/finish">Finish</a></noscript>`, tag: "a", key: "id", value: "finishLoginLink", attr: "href", want: "/finish"},
		{name: "authenticated", body: `<html ng-app="associatePortal"><title>Account</title></html>`, tag: "html", key: "ng-app", value: "associatePortal", attr: "ng-app", want: "associatePortal"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(tt.body))
			}))
			defer server.Close()
			client, err := New(filepath.Join(t.TempDir(), "cookies.txt"))
			if err != nil {
				t.Fatal(err)
			}
			p, err := client.Request(t.Context(), http.MethodGet, server.URL, nil, "", http.StatusOK)
			if err != nil {
				t.Fatal(err)
			}
			if got := websession.Attribute(websession.Element(p.Node, tt.tag, tt.key, tt.value), tt.attr); got != tt.want {
				t.Fatalf("%s attribute = %q, want %q", tt.tag, got, tt.want)
			}
			if got := isLogin(p); got != tt.login {
				t.Fatalf("isLogin = %t, want %t", got, tt.login)
			}
			if tt.tag == "form" && loginForm(p) == nil {
				t.Fatal("recorded login form was not recognized")
			}
		})
	}
}
