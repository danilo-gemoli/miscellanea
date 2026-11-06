package tests

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/auth"
)

func installSSOStub(t *testing.T) string {
	t.Helper()
	calls := filepath.Join(t.TempDir(), "rh-sso-calls")
	if err := os.WriteFile(calls, nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", ssoStubDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("RH_SSO_TEST_CALLS", calls)
	for _, key := range []string{"STATUS", "LOGIN_EXIT", "WAIT", "REWRITE_STATUS", "COOKIES"} {
		t.Setenv("RH_SSO_TEST_"+key, "")
	}
	return calls
}

func TestSSOBinaryContract(t *testing.T) {
	for _, tt := range []struct {
		name, status, loginExit, calls, wantError, wantStderr string
		login, useDefault, rewrite, missing                   bool
	}{
		{name: "authenticated", calls: "status\n"},
		{name: "login and piped credentials", login: true, calls: "status\nlogin\n"},
		{name: "default cookies path", useDefault: true, login: true, calls: "status\nlogin\n"},
		{name: "load cookies after status", rewrite: true, status: "0", calls: "status\n"},
		{name: "status error is not unauthenticated", status: "2", calls: "status\n", wantError: "rh-sso status failed", wantStderr: "rh-sso status unavailable"},
		{name: "unexpected status exit", status: "42", calls: "status\n", wantError: "exit status 42", wantStderr: "rh-sso status unavailable"},
		{name: "login failure", login: true, loginExit: "2", calls: "status\nlogin\n", wantError: "rh-sso login failed", wantStderr: "rh-sso login failed"},
		{name: "executable missing", missing: true, wantError: "find rh-sso in PATH"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := installSSOStub(t)
			t.Setenv("RH_SSO_TEST_STATUS", tt.status)
			t.Setenv("RH_SSO_TEST_LOGIN_EXIT", tt.loginExit)
			path := filepath.Join(t.TempDir(), "cookies with spaces;quoted.txt")
			optionPath := path
			if tt.useDefault {
				home := t.TempDir()
				t.Setenv("HOME", home)
				path = filepath.Join(home, ".kube", "cookies.txt")
				optionPath = ""
			}
			t.Setenv("RH_SSO_TEST_COOKIES", path)
			if !tt.login {
				writeSSOCookies(t, path)
			}
			if tt.rewrite {
				// Loading before the binary runs would fail on this stale file.
				if err := os.WriteFile(path, []byte("stale invalid cookies"), 0600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("RH_SSO_TEST_REWRITE_STATUS", "1")
			}
			if tt.missing {
				t.Setenv("PATH", t.TempDir())
			}
			var stdout, stderr bytes.Buffer
			session, err := auth.EnsureSSO(t.Context(), auth.SSOOptions{
				CookieFile: optionPath, Stdin: strings.NewReader("user+name\nPIN&+TOKEN\n"),
				Stdout: &stdout, Stderr: &stderr,
			})
			if tt.wantError == "" {
				if err != nil || session == nil {
					t.Fatalf("SSO handoff failed: %v; stderr %q", err, stderr.String())
				}
				if tt.login && !strings.Contains(stdout.String(), "PIN + TOKEN:") {
					t.Fatal("login prompt was not forwarded")
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantError) || session != nil {
				t.Fatalf("expected %q, got %v", tt.wantError, err)
			}
			if tt.wantStderr != "" && !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Fatalf("child stderr not forwarded: %q", stderr.String())
			}
			if got := string(readFile(t, calls)); got != tt.calls {
				t.Fatalf("rh-sso calls = %q, want %q", got, tt.calls)
			}
			if strings.Contains(stdout.String()+stderr.String(), "PIN&+TOKEN") {
				t.Fatal("credentials appeared in subprocess output")
			}
		})
	}
}

type cancelOnWrite struct {
	cancel context.CancelFunc
	once   sync.Once
}

func (w *cancelOnWrite) Write(p []byte) (int, error) {
	w.once.Do(w.cancel)
	return len(p), nil
}

func TestSSOSubprocessCancellation(t *testing.T) {
	calls := installSSOStub(t)
	t.Setenv("RH_SSO_TEST_WAIT", "status")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err := auth.EnsureSSO(ctx, auth.SSOOptions{
		CookieFile: filepath.Join(t.TempDir(), "cookies.txt"),
		Stdout:     &cancelOnWrite{cancel: cancel}, Stderr: io.Discard,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected subprocess cancellation, got %v", err)
	}
	if string(readFile(t, calls)) != "status\n" {
		t.Fatal("canceled status check must not start login")
	}
}
