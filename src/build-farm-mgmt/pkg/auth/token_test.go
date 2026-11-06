package auth

import (
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/websession"
)

func TestUserTokenPageLayouts(t *testing.T) {
	for _, tt := range []struct {
		name, body, want string
	}{
		{"legacy code", `<h2>Your API token is</h2><code>sha256~example</code>`, "sha256~example"},
		{"modern pre", `<h2>Your API token is</h2><pre id="token">sha256~example</pre><pre id="login">oc login --token=sha256~example</pre>`, "sha256~example"},
		{"whitespace and nested markup", "<pre id=\"token\">\n <span>sha256~example</span>\n</pre>", "sha256~example"},
		{"prefer explicit token", `<code>unrelated</code><pre id="token">sha256~example</pre>`, "sha256~example"},
		{"JavaScript-rendered token", `<pre id="token"></pre><script>codeSnippet(document.getElementById('token'), ['sha256~example',]);</script>`, "sha256~example"},
		{"JavaScript double quotes and whitespace", "<pre id=\"token\"></pre><script>codeSnippet(\n document.getElementById(\"token\"), [\n\"sha256~example\"\n]);</script>", "sha256~example"},
		{"token snippet after login snippet", `<pre id="token"></pre><script>codeSnippet(document.getElementById('login'), ['oc login', '--token=wrong']);</script><script>codeSnippet(document.getElementById('token'), ['sha256~example']);</script>`, "sha256~example"},
		{"login snippet is not a token", `<pre id="token"></pre><script>codeSnippet(document.getElementById('login'), ['sha256~wrong']);</script>`, ""},
		{"do not evaluate JavaScript", `<pre id="token"></pre><script>codeSnippet(document.getElementById('token'), ['sha256~' + fetchSecret()]);</script>`, ""},
		{"ignore scripts without token element", `<script>codeSnippet(document.getElementById('token'), ['sha256~wrong']);</script>`, ""},
		{"empty explicit token", `<pre id="token"> </pre><code>unrelated</code>`, ""},
		{"empty legacy token", `<code> </code>`, ""},
		{"missing token", `<h2>Unable to display token</h2>`, ""},
		{"shell command only", `<pre id="login">oc login --token=sha256~example</pre>`, ""},
		{"invalid token text", `<pre id="token">not a token</pre>`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			node, err := html.Parse(strings.NewReader(tt.body))
			if err != nil {
				t.Fatal(err)
			}
			got, err := userToken(&websession.Page{Node: node})
			if tt.want == "" {
				if err == nil || got != "" {
					t.Fatal("expected invalid token page to be rejected")
				}
			} else if err != nil || got != tt.want {
				t.Fatalf("extraction failed: %v", err)
			}
		})
	}
}

func TestOAuthEndpoint(t *testing.T) {
	for _, tt := range []struct{ server, want string }{
		{"https://api.build01.ci.example.com:6443", "https://oauth-openshift.apps.build01.ci.example.com"},
		{"https://api.core.example.com", "https://oauth-openshift.apps.core.example.com"},
		{"https://api.build.example.com:8443/", "https://oauth-openshift.apps.build.example.com:8443"},
		{"https://cluster.example.com", ""},
		{"not a URL", ""},
	} {
		t.Run(tt.server, func(t *testing.T) {
			got, err := OAuthEndpoint(tt.server)
			if tt.want == "" {
				if err == nil {
					t.Fatal("expected an invalid endpoint error")
				}
			} else if err != nil || got != tt.want {
				t.Fatalf("OAuthEndpoint = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}
