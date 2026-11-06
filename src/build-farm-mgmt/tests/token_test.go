package tests

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/tpfarmmgmt"
)

type tokenSite struct {
	t         *testing.T
	mu        sync.Mutex
	ssoCalls  string
	failure   string
	requests  map[string]int
	onRequest func(http.ResponseWriter, *http.Request) bool
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f *roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return (*f)(r) }

// Route the actual clients through a local HTTP server, preserving their public
// URLs for cookie/redirect handling. Unexpected external requests fail the test.
func newTokenSite(t *testing.T, failure string) *tokenSite {
	t.Helper()
	site := &tokenSite{t: t, failure: failure, requests: make(map[string]int)}
	site.ssoCalls = installSSOStub(t)
	if failure == "sso" {
		t.Setenv("RH_SSO_TEST_STATUS", "2")
	}
	server := httptest.NewServer(http.HandlerFunc(site.serveHTTP))
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	original := http.DefaultTransport
	transport := original.(*http.Transport).Clone()
	transport.Proxy = nil
	t.Cleanup(transport.CloseIdleConnections)
	route := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Hostname() != "auth.redhat.com" && !strings.HasSuffix(req.URL.Hostname(), ".example.test") {
			return nil, fmt.Errorf("unexpected external request to %s", req.URL.Hostname())
		}
		copy := req.Clone(req.Context())
		copy.Host = req.URL.Host
		copy.URL.Scheme, copy.URL.Host = target.Scheme, target.Host
		response, err := transport.RoundTrip(copy)
		if response != nil {
			response.Request = req
		}
		return response, err
	})
	http.DefaultTransport = &route
	t.Cleanup(func() { http.DefaultTransport = original })
	return site
}

func (s *tokenSite) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if s.onRequest != nil && s.onRequest(w, r) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests[r.Host+r.URL.Path]++
	if r.Host == "auth.redhat.com" {
		s.serveSSO(w, r)
		return
	}
	if strings.HasPrefix(r.Host, "api.") {
		if r.URL.Path != "/apis/user.openshift.io/v1/users/~" {
			s.t.Errorf("unexpected API request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if s.failure == "api" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		name := strings.Split(strings.TrimPrefix(r.Host, "api."), ".")[0]
		if r.Header.Get("Authorization") != "Bearer sha256~"+name+"-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"metadata":{"name":"test-user"}}`)
		return
	}
	if r.Header.Get("Authorization") != "" {
		s.t.Error("API bearer token leaked into OAuth flow")
	}
	if _, err := r.Cookie("sso"); err == nil {
		s.t.Error("SSO cookie leaked to a cluster domain")
	}
	switch r.URL.Path {
	case "/oauth/token/request":
		http.SetCookie(w, &http.Cookie{Name: "oauth", Value: "state", Path: "/", Secure: true, HttpOnly: true})
		http.Redirect(w, r, "/providers", http.StatusFound)
	case "/providers":
		provider := "RedHat_Internal_SSO"
		if strings.Contains(r.Host, ".empty.") {
			provider = "RedHat_Internal"
		}
		if s.failure == "provider" {
			fmt.Fprint(w, "<html>no providers</html>")
			return
		}
		fmt.Fprintf(w, `<body><main><a title="%s" href="/provider">Login</a></main></body>`, provider)
	case "/provider":
		if cookie, err := r.Cookie("oauth"); err != nil || cookie.Value != "state" {
			s.t.Error("missing OAuth cookie after redirect")
		}
		http.Redirect(w, r, "https://auth.redhat.com/authorize?return_to="+url.QueryEscape("https://"+r.Host+"/authorized"), http.StatusFound)
	case "/authorized":
		csrf := `<input name="csrf" value="csrf&amp;+value">`
		if s.failure == "csrf" {
			csrf = ""
		}
		fmt.Fprintf(w, `<form action="/display"><input name="code" value="code&amp;+value">%s</form>`, csrf)
	case "/display":
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			s.t.Error("display token must be a URL-encoded POST")
		}
		if err := r.ParseForm(); err != nil || r.PostForm.Get("code") != "code&+value" || r.PostForm.Get("csrf") != "csrf&+value" {
			s.t.Error("display-token fields were not preserved/encoded")
		}
		if s.failure == "display" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if s.failure == "token" {
			fmt.Fprint(w, "<code> </code>")
			return
		}
		name := strings.Split(strings.TrimPrefix(r.Host, "oauth-openshift.apps."), ".")[0]
		if name == "missing" {
			// Newer OAuth servers (including build02) populate pre#token with JavaScript.
			fmt.Fprintf(w, `<h2>Your API token is</h2><pre id="token"></pre><pre id="login"></pre><script>
codeSnippet(document.getElementById('token'), ['sha256~%s-token',]);
codeSnippet(document.getElementById('login'), ['oc login', '--token=sha256~%s-token',]);
</script>`, name, name)
			return
		}
		fmt.Fprintf(w, "<code> sha256~%s-token </code>", name)
	default:
		s.t.Errorf("unexpected OAuth request: %s", r.URL.Path)
		http.NotFound(w, r)
	}
}

func (s *tokenSite) serveSSO(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/authorize":
		if cookie, err := r.Cookie("sso"); err != nil || cookie.Value != "ready" {
			s.t.Error("cluster authentication did not send SSO cookies")
		}
		http.Redirect(w, r, r.URL.Query().Get("return_to"), http.StatusFound)
	default:
		s.t.Errorf("unexpected SSO request: %s", r.URL.Path)
		http.NotFound(w, r)
	}
}

func runTokenCommand(t *testing.T, dir, input string) (string, string, error) {
	t.Helper()
	var output, logs bytes.Buffer
	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.Lock(zapcore.AddSync(&logs)), zap.InfoLevel))
	cmd := tpfarmmgmt.NewCommand(logger)
	cmd.SetArgs([]string{"kubeconfig", "token", dir})
	cmd.SetIn(strings.NewReader(input))
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	err := cmd.ExecuteContext(t.Context())
	return output.String(), logs.String(), err
}

func writeSSOCookies(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("# Netscape HTTP Cookie File\n#HttpOnly_.redhat.com\tTRUE\t/\tTRUE\t0\tsso\tready\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestUserTokenRefresh(t *testing.T) {
	for _, tt := range []struct {
		name  string
		login bool
	}{
		{name: "existing session"},
		{name: "external login", login: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			login := tt.login
			site := newTokenSite(t, "")
			dir := t.TempDir()
			cookieFile := filepath.Join(t.TempDir(), "cookies.txt")
			t.Setenv("COOKIES", cookieFile)
			if login {
				home := t.TempDir()
				t.Setenv("HOME", home)
				t.Setenv("COOKIES", "")
				cookieFile = filepath.Join(home, ".kube", "cookies.txt")
			} else {
				writeSSOCookies(t, cookieFile)
			}
			var input strings.Builder
			for _, name := range []string{"valid", "expired", "missing", "empty"} {
				fmt.Fprintf(&input, "user,https://api.%s.example.test:6443,%s,ci\n", name, name)
			}
			if err := generate(t, input.String(), dir); err != nil {
				t.Fatal(err)
			}
			for name, value := range map[string]string{"valid": "sha256~valid-token", "expired": "expired-secret", "empty": "  \n"} {
				if err := os.WriteFile(filepath.Join(dir, name+".token"), []byte(value), 0440); err != nil {
					t.Fatal(err)
				}
			}
			// The command must ignore the ambient KUBECONFIG and preserve all YAML.
			t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "not-used"))
			before := make(map[string]string)
			paths, _ := filepath.Glob(filepath.Join(dir, "*.yaml"))
			for _, path := range paths {
				before[path] = string(readFile(t, path))
			}
			credentials := ""
			if login {
				credentials = "user+name\nPIN&+TOKEN\n"
			}
			output, logs, err := runTokenCommand(t, dir, credentials)
			if err != nil {
				t.Fatalf("refresh: %v\n%s\n%s", err, output, logs)
			}
			if login && strings.Count(output, "PIN + TOKEN:") != 1 || !login && strings.Contains(output, "PIN + TOKEN:") {
				t.Fatalf("unexpected prompts: %q", output)
			}
			for _, secret := range []string{"PIN&+TOKEN", "sha256~", "expired-secret"} {
				if strings.Contains(output+logs, secret) {
					t.Fatal("credential appeared in output")
				}
			}
			entries := readLogs(t, logs)
			if last := entries[len(entries)-1]; last.Message != "kubeconfig token refresh completed" || last.Contexts != 4 {
				t.Fatalf("unexpected completion: %#v", last)
			}
			for _, name := range []string{"valid", "expired", "missing", "empty"} {
				path := filepath.Join(dir, name+".token")
				want := "sha256~" + name + "-token"
				if name != "valid" {
					want += "\n"
					assertMode(t, path, 0600)
				} else {
					assertMode(t, path, 0440)
				}
				if got := string(readFile(t, path)); got != want {
					t.Fatalf("incorrect token contents for %s", name)
				}
			}
			assertMode(t, cookieFile, 0600)
			cookies := string(readFile(t, cookieFile))
			if !strings.Contains(cookies, "#HttpOnly_.redhat.com") || strings.Contains(cookies, "bootstrap") || strings.Contains(cookies, "stale") {
				t.Fatal("session cookies were not correctly persisted")
			}
			// A second invocation must reload the persisted SSO session and skip
			// all tokens, including the ones created during the first invocation.
			if output, _, err := runTokenCommand(t, dir, ""); err != nil || strings.Contains(output, "Kerberos ID:") {
				t.Fatalf("second refresh: %v, prompts %q", err, output)
			}
			for path, contents := range before {
				if string(readFile(t, path)) != contents {
					t.Fatalf("kubeconfig changed: %s", path)
				}
			}
			site.mu.Lock()
			defer site.mu.Unlock()
			for _, name := range []string{"expired", "missing", "empty"} {
				if got := site.requests["oauth-openshift.apps."+name+".example.test/display"]; got != 1 {
					t.Errorf("%s requested %d tokens; expected one despite duplicate contexts", name, got)
				}
			}
			if site.requests["oauth-openshift.apps.valid.example.test/oauth/token/request"] != 0 {
				t.Error("valid token was refreshed")
			}
			wantCalls := "status\nstatus\n"
			if login {
				wantCalls = "status\nlogin\nstatus\n"
			}
			if string(readFile(t, site.ssoCalls)) != wantCalls {
				t.Error("incorrect rh-sso subprocess sequence")
			}
		})
	}
}

func TestUserTokenRejectsFailedLogin(t *testing.T) {
	site := newTokenSite(t, "")
	t.Setenv("RH_SSO_TEST_LOGIN_EXIT", "2")
	dir := t.TempDir()
	t.Setenv("COOKIES", filepath.Join(t.TempDir(), "cookies.txt"))
	if err := generate(t, "user,https://api.missing.example.test:6443,missing,ci", dir); err != nil {
		t.Fatal(err)
	}
	output, logs, err := runTokenCommand(t, dir, "")
	if err == nil || !strings.Contains(err.Error(), "rh-sso login failed") || !strings.Contains(output, "rh-sso login failed") {
		t.Fatalf("expected login subprocess failure, got %v; output %q", err, output)
	}
	if strings.Contains(output+logs, "RH SSO authentication completed") {
		t.Fatal("incomplete login reported as successful")
	}
	if string(readFile(t, site.ssoCalls)) != "status\nlogin\n" {
		t.Fatal("incorrect rh-sso subprocess sequence")
	}
	if _, err := os.Stat(filepath.Join(dir, "missing.token")); !os.IsNotExist(err) {
		t.Fatalf("token created after failed login: %v", err)
	}
}

func TestUserTokenFailuresPreserveToken(t *testing.T) {
	for _, tt := range []struct{ stage, want string }{
		{"sso", "rh-sso status failed"},
		{"api", "check existing token: unexpected HTTP status 503"},
		{"provider", "read RH SSO provider link"},
		{"csrf", "missing code or csrf"},
		{"display", "unexpected HTTP status 500"},
		{"token", "nonempty token"},
	} {
		t.Run(tt.stage, func(t *testing.T) {
			newTokenSite(t, tt.stage)
			dir := t.TempDir()
			cookies := filepath.Join(t.TempDir(), "cookies.txt")
			t.Setenv("COOKIES", cookies)
			writeSSOCookies(t, cookies)
			if err := generate(t, "user,https://api.expired.example.test:6443,expired,ci", dir); err != nil {
				t.Fatal(err)
			}
			tokenFile := filepath.Join(dir, "expired.token")
			if err := os.WriteFile(tokenFile, []byte("expired-secret"), 0600); err != nil {
				t.Fatal(err)
			}
			output, logs, err := runTokenCommand(t, dir, "")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
			if string(readFile(t, tokenFile)) != "expired-secret" {
				t.Fatal("failed refresh changed the existing token")
			}
			if strings.Contains(output+logs+err.Error(), "expired-secret") {
				t.Fatal("credential appeared in output")
			}
		})
	}
}

func TestTokenCLIEmptyAndInvalidInputs(t *testing.T) {
	t.Setenv("COOKIES", filepath.Join(t.TempDir(), "cookies.txt"))
	for _, tt := range []struct{ name, contents, want string }{
		{"empty directory", "", ""},
		{"malformed config", "contexts: [", "load kubeconfig"},
		{"missing cluster", multipleContexts, "missing cluster"},
		{"missing tokenFile", "apiVersion: v1\nkind: Config\nclusters:\n- name: c\n  cluster: {server: 'https://api.example.test:6443'}\ncontexts:\n- name: c\n  context: {cluster: c, user: u}\nusers:\n- name: u\n  user: {}\n", "tokenFile"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.contents != "" {
				if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(tt.contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			result := runCLI(t, "", "kubeconfig", "token", dir)
			if result.stderr != "" {
				t.Fatalf("unexpected stderr: %s", result.stderr)
			}
			logs := readLogs(t, result.stdout)
			if tt.want == "" {
				if result.exitCode != 0 || len(logs) != 1 || logs[0].Contexts != 0 {
					t.Fatalf("unexpected empty-directory result: %#v", result)
				}
			} else if result.exitCode != 1 || len(logs) != 1 || !strings.Contains(logs[0].Error, tt.want) {
				t.Fatalf("expected error %q: %#v", tt.want, result)
			}
		})
	}
}
