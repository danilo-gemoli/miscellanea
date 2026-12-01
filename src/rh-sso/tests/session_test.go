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
		if req.URL.Host != "rover.redhat.com" && req.URL.Host != "auth.redhat.com" {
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
		{name: "legacy login form", status: 200, body: `<form id="login_form"></form>`, want: cli.ErrNotAuthenticated},
		{name: "password input", status: 200, body: `<input type="password">`, want: cli.ErrNotAuthenticated},
		{name: "SSO title", status: 200, body: `<title>Red Hat Internal SSO</title>`, want: cli.ErrNotAuthenticated},
		{name: "noscript continue form", status: 200, body: `<noscript><input name="continue"></noscript>`, want: cli.ErrNotAuthenticated},
		{name: "server failure", status: 503, wantError: "unexpected HTTP status 503"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("COOKIES", filepath.Join(t.TempDir(), "cookies.txt"))
			mockSSO(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.Host != "rover.redhat.com" || r.URL.Path != "/apps" {
					t.Errorf("unexpected status request: %s %s", r.Method, r.URL)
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

func TestStatusRedirectsAndCookiePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.txt")
	t.Setenv("COOKIES", path)
	if err := os.WriteFile(path, []byte("rover.redhat.com\tFALSE\t/apps\tTRUE\t0\tapp\tsaved\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var checks atomic.Int32
	mockSSO(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "rover.redhat.com/apps":
			if cookie, err := r.Cookie("app"); err != nil || cookie.Value != "saved" {
				t.Error("status did not send the saved Rover cookie")
			}
			http.SetCookie(w, &http.Cookie{Name: "redirect", Value: "ready", Domain: ".redhat.com", Path: "/", Secure: true})
			http.Redirect(w, r, "https://auth.redhat.com/check", http.StatusFound)
		case "auth.redhat.com/check":
			if cookie, err := r.Cookie("redirect"); err != nil || cookie.Value != "ready" {
				t.Error("status did not send the redirect cookie")
			}
			if checks.Add(1) == 2 {
				if cookie, err := r.Cookie("auth"); err != nil || cookie.Value != "accepted" {
					t.Error("status did not persist the final response cookie")
				}
			}
			http.SetCookie(w, &http.Cookie{Name: "auth", Value: "accepted", Path: "/", Secure: true, HttpOnly: true})
			fmt.Fprint(w, "<title>Account</title>")
		default:
			t.Errorf("unexpected request: %s", r.URL)
			http.NotFound(w, r)
		}
	})
	for range 2 {
		if output, _, err := runCommand(t, "", "status"); err != nil || output != "" {
			t.Fatalf("status failed or prompted: %v, %q", err, output)
		}
	}
	if checks.Load() != 2 {
		t.Fatalf("got %d redirected checks, want 2", checks.Load())
	}
}

func TestStatusTransportFailure(t *testing.T) {
	t.Setenv("COOKIES", filepath.Join(t.TempDir(), "cookies.txt"))
	original := http.DefaultTransport
	route := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network unavailable")
	})
	http.DefaultTransport = &route
	t.Cleanup(func() { http.DefaultTransport = original })
	output, _, err := runCommand(t, "", "status")
	if err == nil || !strings.Contains(err.Error(), "network unavailable") || errors.Is(err, cli.ErrNotAuthenticated) || output != "" {
		t.Fatalf("transport failure was not reported without prompting: %v, %q", err, output)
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
			data := "#HttpOnly_rover.redhat.com\tFALSE\t/apps\tTRUE\t0\tsso\tready\n"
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
	for _, tt := range []struct {
		completion, formID, submitAttr string
	}{
		{"manual", "login_form", `id="submit"`},
		{"noscript", "login-form", `name="submit"`},
		{"redirect", "login_form", `id="submit" name="submit"`},
	} {
		t.Run(tt.completion, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cookies.txt")
			t.Setenv("COOKIES", path)
			if err := os.WriteFile(path, []byte(".redhat.com\tTRUE\t/\tTRUE\t0\tstale\tdiscard\n"), 0600); err != nil {
				t.Fatal(err)
			}
			var attempts atomic.Int32
			mockSSO(t, func(w http.ResponseWriter, r *http.Request) {
				loginForm := func(action, submit string) {
					fmt.Fprintf(w, `<title>Red Hat Internal SSO</title><input id="submit" name="submit" value="wrong"><form id="%s" action="%s" enctype="application/x-www-form-urlencoded; charset=UTF-8"><input type="password"><input %s value="%s"></form>`, tt.formID, action, tt.submitAttr, submit)
				}
				if _, err := r.Cookie("stale"); err == nil {
					t.Error("login retained stale session cookies")
				}
				switch r.URL.Path {
				case "/apps":
					if r.Method != http.MethodGet || r.Host != "rover.redhat.com" {
						t.Errorf("unexpected Rover request: %s %s", r.Method, r.URL)
					}
					if cookie, err := r.Cookie("sso"); err == nil && cookie.Value == "ready" {
						fmt.Fprint(w, "<title>Account</title>")
						return
					}
					http.Redirect(w, r, "https://auth.redhat.com/", http.StatusFound)
				case "/":
					http.SetCookie(w, &http.Cookie{Name: "bootstrap", Value: "yes", Path: "/", Secure: true})
					w.WriteHeader(http.StatusUnauthorized)
					fmt.Fprint(w, `<form action="/unrelated"><input value="wrong"></form><form action="/continue"><input type="hidden" value="wrong"><noscript><input name="continue" value="CONTINUE"></noscript></form>`)
				case "/continue":
					if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" || r.ParseForm() != nil || len(r.PostForm) != 1 || r.PostForm.Get("continue") != "CONTINUE" {
						t.Error("incorrect CONTINUE submission")
					}
					if _, err := r.Cookie("bootstrap"); err != nil {
						t.Error("missing bootstrap cookie")
					}
					loginForm("/credentials", "initial")
				case "/credentials", "/retry":
					if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded; charset=UTF-8" || r.ParseForm() != nil || len(r.PostForm) != 3 || r.PostForm.Get("username") != "user+name" || r.PostForm.Get("password") != "PIN&+TOKEN" {
						t.Error("incorrect credential submission")
					}
					if _, err := r.Cookie("bootstrap"); err != nil {
						t.Error("missing saved login cookie")
					}
					if attempts.Add(1) == 1 {
						if r.PostForm.Get("submit") != "initial" {
							t.Error("incorrect initial submit value")
						}
						loginForm("/retry", "retry")
						return
					}
					if r.URL.Path != "/retry" || r.PostForm.Get("submit") != "retry" {
						t.Error("retry did not use the updated form")
					}
					switch tt.completion {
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

func TestLoginFailures(t *testing.T) {
	for _, tt := range []struct {
		name, path, body, wantError   string
		status, requests              int
		afterCredentials, promptFails bool
	}{
		{name: "initial status", path: "/apps", status: 200, requests: 1, wantError: "start RH SSO login: unexpected HTTP status 200"},
		{name: "CONTINUE status", path: "/continue", status: 403, requests: 2, wantError: "submit CONTINUE form: unexpected HTTP status 403"},
		{name: "credentials status", path: "/credentials", status: 401, requests: 3, wantError: "submit RH SSO credentials: unexpected HTTP status 401"},
		{name: "finish status", path: "/finish", status: 500, requests: 4, wantError: "finish RH SSO login: unexpected HTTP status 500"},
		{name: "missing CONTINUE form", path: "/apps", status: 401, requests: 1, wantError: "read CONTINUE form"},
		{name: "missing CONTINUE control", path: "/apps", status: 401, body: `<form action="/continue"><input value="wrong"></form>`, requests: 1, wantError: "read CONTINUE form"},
		{name: "missing login form", path: "/continue", status: 200, requests: 2, wantError: "read login form"},
		{name: "unsupported encoding", path: "/continue", status: 200, body: `<form id="login-form" action="/credentials" enctype="multipart/form-data"><input name="submit"></form>`, requests: 2, wantError: "unsupported login form encoding"},
		{name: "missing submit input", path: "/continue", status: 200, body: `<form id="login-form" action="/credentials"></form>`, requests: 2, wantError: "missing submit input"},
		{name: "credential prompt failure", promptFails: true, requests: 2, wantError: "read RH SSO credentials: EOF"},
		{name: "missing finish link unauthenticated", path: "/credentials", status: 200, body: `<title>Unexpected page</title>`, requests: 4, wantError: "missing finishLoginLink and RH SSO session is not authenticated"},
		{name: "verification failure", path: "/apps", afterCredentials: true, status: 503, requests: 4, wantError: "verify RH SSO session after login"},
		{name: "finish returned login page", path: "/finish", status: 200, body: `<form id="login-form"></form>`, requests: 4, wantError: "RH SSO returned a login form after finishing authentication"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("COOKIES", filepath.Join(t.TempDir(), "cookies.txt"))
			var requests atomic.Int32
			var submitted atomic.Bool
			mockSSO(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				status, body := http.StatusOK, ""
				switch r.URL.Path {
				case "/apps":
					status = http.StatusUnauthorized
					body = `<form action="/continue"><input name="continue" value="CONTINUE"></form>`
				case "/continue":
					body = `<form id="login-form" action="/credentials"><input name="submit" value="Log in"></form>`
				case "/credentials":
					submitted.Store(true)
					body = `<a id="finishLoginLink" href="/finish">Finish</a>`
					if tt.afterCredentials {
						body = "<title>Unexpected page</title>"
					}
				case "/finish":
					body = "<title>Account</title>"
				default:
					t.Errorf("unexpected request: %s", r.URL)
					status = http.StatusNotFound
				}
				if r.URL.Path == tt.path && (!tt.afterCredentials || submitted.Load()) {
					status, body = tt.status, tt.body
				}
				w.WriteHeader(status)
				fmt.Fprint(w, body)
			})
			input := "user+name\nPIN&+TOKEN\n"
			if tt.promptFails {
				input = ""
			}
			output, logs, err := runCommand(t, input, "login")
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected %q, got %v", tt.wantError, err)
			}
			if got := requests.Load(); got != int32(tt.requests) {
				t.Errorf("sent %d requests, want %d", got, tt.requests)
			}
			if strings.Contains(logs, "authentication completed") || strings.Contains(output+logs+err.Error(), "PIN&+TOKEN") {
				t.Fatal("failed login was logged as successful or exposed credentials")
			}
		})
	}
}
