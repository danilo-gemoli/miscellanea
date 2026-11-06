package tests

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/danilo-gemoli/miscellanea/src/rh-sso/pkg/cli"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f *roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return (*f)(r) }

func mockSSO(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	original := http.DefaultTransport
	transport := original.(*http.Transport).Clone()
	transport.Proxy = nil
	t.Cleanup(transport.CloseIdleConnections)
	route := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "auth.redhat.com" {
			return nil, errors.New("unexpected external request")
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
}

func runCommand(t *testing.T, input string, args ...string) (string, string, error) {
	t.Helper()
	var output, logs bytes.Buffer
	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.Lock(zapcore.AddSync(&logs)), zap.InfoLevel))
	cmd := cli.NewCommand(logger)
	cmd.SetArgs(args)
	cmd.SetIn(strings.NewReader(input))
	cmd.SetOut(&output)
	cmd.SetErr(&output)
	err := cmd.ExecuteContext(t.Context())
	return output.String(), logs.String(), err
}

func TestStatus(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		status     int
		want       error
		wantError  string
	}{
		{name: "authenticated", status: 200, body: "<title>Account</title>"},
		{name: "unauthorized", status: 401, want: cli.ErrNotAuthenticated},
		{name: "login form with 200", status: 200, body: `<form id="login-form"><input type="password"></form>`, want: cli.ErrNotAuthenticated},
		{name: "noscript continue form", status: 200, body: `<noscript><input name="continue"></noscript>`, want: cli.ErrNotAuthenticated},
		{name: "server failure", status: 503, wantError: "unexpected HTTP status 503"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("COOKIES", filepath.Join(t.TempDir(), "cookies.txt"))
			mockSSO(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("status sent %s instead of GET", r.Method)
				}
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			})
			output, logs, err := runCommand(t, "", "status")
			if output != "" {
				t.Fatalf("status unexpectedly prompted: %q", output)
			}
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("expected %q, got %v", tt.wantError, err)
				}
			} else if !errors.Is(err, tt.want) || !strings.Contains(logs, fmt.Sprintf(`"authenticated":%t`, tt.want == nil)) {
				t.Fatalf("status returned %v, logs %q", err, logs)
			}
		})
	}
}

func TestCookiePathSelection(t *testing.T) {
	for _, source := range []string{"default", "environment", "flag"} {
		t.Run(source, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("COOKIES", "")
			path := filepath.Join(home, ".kube", "cookies.txt")
			args := []string{"status"}
			if source != "default" {
				path = filepath.Join(t.TempDir(), "custom-cookies.txt")
				t.Setenv("COOKIES", path)
			}
			if source == "flag" {
				t.Setenv("COOKIES", filepath.Join(t.TempDir(), "unused"))
				args = append(args, "--cookies", path)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			data := "#HttpOnly_auth.redhat.com\tFALSE\t/\tTRUE\t0\tsso\tready\n"
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			mockSSO(t, func(w http.ResponseWriter, r *http.Request) {
				if cookie, err := r.Cookie("sso"); err != nil || cookie.Value != "ready" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				fmt.Fprint(w, "<title>Account</title>")
			})
			if _, _, err := runCommand(t, "", args...); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLoginAndReusePersistedSession(t *testing.T) {
	for _, completion := range []string{"manual", "noscript", "redirect"} {
		t.Run(completion, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cookies.txt")
			t.Setenv("COOKIES", path)
			if err := os.WriteFile(path, []byte("auth.redhat.com\tFALSE\t/\tTRUE\t0\tstale\tdiscard\n"), 0600); err != nil {
				t.Fatal(err)
			}
			var attempts atomic.Int32
			mockSSO(t, func(w http.ResponseWriter, r *http.Request) {
				loginForm := func(action, submit string) {
					fmt.Fprintf(w, `<title>Red Hat Internal SSO</title><form id="login_form" action="%s"><input type="password"><input id="submit" value="%s"></form>`, action, submit)
				}
				switch r.URL.Path {
				case "/":
					if _, err := r.Cookie("stale"); err == nil {
						t.Error("login retained stale session cookies")
					}
					if cookie, err := r.Cookie("sso"); err == nil && cookie.Value == "ready" {
						fmt.Fprint(w, "<title>Account</title>")
						return
					}
					http.SetCookie(w, &http.Cookie{Name: "bootstrap", Value: "yes", Path: "/", Secure: true})
					w.WriteHeader(http.StatusUnauthorized)
					fmt.Fprint(w, `<form action="/continue"><noscript><input name="continue" value="CONTINUE"></noscript></form>`)
				case "/continue":
					if r.Method != http.MethodPost || r.ParseForm() != nil || r.PostForm.Get("continue") != "CONTINUE" {
						t.Error("incorrect CONTINUE submission")
					}
					if _, err := r.Cookie("bootstrap"); err != nil {
						t.Error("missing bootstrap cookie")
					}
					loginForm("/credentials", "initial")
				case "/credentials", "/retry":
					if r.Method != http.MethodPost || r.ParseForm() != nil || r.PostForm.Get("username") != "user+name" || r.PostForm.Get("password") != "PIN&+TOKEN" {
						t.Error("incorrect credential submission")
					}
					if attempts.Add(1) == 1 {
						loginForm("/retry", "retry")
						return
					}
					if r.URL.Path != "/retry" || r.PostForm.Get("submit") != "retry" {
						t.Error("retry did not use the updated form")
					}
					switch completion {
					case "redirect":
						http.Redirect(w, r, "/finish", http.StatusSeeOther)
					case "noscript":
						fmt.Fprint(w, `<noscript><a id="finishLoginLink" href="/finish">Finish</a></noscript>`)
					default:
						fmt.Fprint(w, `<a id="finishLoginLink" href="/finish">Finish</a>`)
					}
				case "/finish":
					http.SetCookie(w, &http.Cookie{Name: "sso", Value: "ready", Domain: ".redhat.com", Path: "/", Secure: true, HttpOnly: true})
					fmt.Fprint(w, "<title>Account</title>")
				default:
					t.Errorf("unexpected request: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			})
			output, logs, err := runCommand(t, "user+name\nPIN&+TOKEN\nuser+name\nPIN&+TOKEN\n", "login")
			if err != nil || attempts.Load() != 2 || strings.Count(output, "PIN + TOKEN:") != 2 {
				t.Fatalf("login failed: %v, attempts %d", err, attempts.Load())
			}
			if !strings.Contains(logs, "RH SSO authentication completed") || strings.Contains(output+logs, "PIN&+TOKEN") {
				t.Fatal("incorrect authentication logging")
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatalf("incorrect cookie permissions: %v", err)
			}
			if _, logs, err := runCommand(t, "", "status"); err != nil || !strings.Contains(logs, `"authenticated":true`) {
				t.Fatalf("persisted session was not reused: %v", err)
			}
		})
	}
}
