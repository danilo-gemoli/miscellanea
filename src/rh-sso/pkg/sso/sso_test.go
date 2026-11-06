package sso

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/danilo-gemoli/miscellanea/src/rh-sso/pkg/websession"
)

// Use the repository's captured SSO responses, including its no-JavaScript
// CONTINUE control and the older login_form spelling, rather than only synthetic HTML.
func TestRecordedSSOPages(t *testing.T) {
	for _, tt := range []struct {
		file, tag, key, value, attr, want string
		login                             bool
	}{
		{file: "GET_nojs_auth-redhat-com.html", tag: "input", key: "name", value: "continue", attr: "value", want: "CONTINUE", login: true},
		{file: "POST_nojs_auth-redhat-com.html", tag: "form", key: "id", value: "login_form", attr: "method", want: "post", login: true},
		{file: "POST_login_success_nojs_auth-redhat-com.html", tag: "a", key: "id", value: "finishLoginLink", attr: "id", want: "finishLoginLink"},
		{file: "GET_nojs_already_loggedin_auth-redhat-com.html", tag: "html", key: "ng-app", value: "associatePortal", attr: "ng-app", want: "associatePortal"},
	} {
		t.Run(tt.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("../../../../hack/farms/data/auth-redhat-com", tt.file))
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write(data)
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
