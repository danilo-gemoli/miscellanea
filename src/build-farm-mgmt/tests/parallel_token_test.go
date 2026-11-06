package tests

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUserTokensRunInParallel(t *testing.T) {
	for _, stage := range []string{"validation", "token request"} {
		t.Run(stage, func(t *testing.T) {
			site := newTokenSite(t, "")
			dir := parallelTokenConfigs(t, 12, stage == "validation")
			gate, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var arrivals atomic.Int32
			release := make(chan struct{})
			site.onRequest = func(w http.ResponseWriter, r *http.Request) bool {
				path := "/oauth/token/request"
				if stage == "validation" {
					path = "/apis/user.openshift.io/v1/users/~"
				}
				if r.URL.Path != path {
					return false
				}
				// Neither of the first two requests can finish until both arrive.
				// This proves overlap without measuring execution times.
				if arrivals.Add(1) == 2 {
					close(release)
				}
				select {
				case <-release:
					return false
				case <-gate.Done():
					http.Error(w, "requests did not overlap", http.StatusGatewayTimeout)
					return true
				}
			}
			output, logs, err := runTokenCommand(t, dir, "")
			if err != nil || strings.Contains(output, "Kerberos ID:") {
				t.Fatalf("parallel refresh failed: %v; output %q", err, output)
			}
			if arrivals.Load() != 12 {
				t.Fatalf("processed %d contexts, want 12", arrivals.Load())
			}
			entries := readLogs(t, logs)
			if last := entries[len(entries)-1]; last.Message != "kubeconfig token refresh completed" || last.Contexts != 12 {
				t.Fatalf("unexpected completion log: %#v", last)
			}
			site.mu.Lock()
			defer site.mu.Unlock()
			if calls := string(readFile(t, site.ssoCalls)); calls != "status\n" {
				t.Fatalf("rh-sso calls = %q, want one status check before parallel work", calls)
			}
			for i := range 12 {
				name := fmt.Sprintf("ctx%02d", i)
				if string(readFile(t, filepath.Join(dir, name+".token"))) != "sha256~"+name+"-token\n" {
					t.Fatalf("incorrect saved token for %s", name)
				}
				if site.requests["oauth-openshift.apps."+name+".example.test/display"] != 1 {
					t.Fatalf("context %s was not processed exactly once", name)
				}
			}
		})
	}
}

func TestUserTokensFinishOtherContextsAfterFailures(t *testing.T) {
	site := newTokenSite(t, "")
	dir := parallelTokenConfigs(t, 12, true)
	site.onRequest = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/apis/user.openshift.io/v1/users/~" && (r.Host == "api.ctx00.example.test:6443" || r.Host == "api.ctx10.example.test:6443") {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	}
	_, logs, err := runTokenCommand(t, dir, "")
	if err == nil || !strings.Contains(err.Error(), `context "ctx00"`) || !strings.Contains(err.Error(), `context "ctx10"`) {
		t.Fatalf("expected both context errors, got %v", err)
	}
	if strings.Contains(logs, "kubeconfig token refresh completed") {
		t.Fatal("failed refresh reported as successful")
	}
	for i := range 12 {
		name := fmt.Sprintf("ctx%02d", i)
		want := "sha256~" + name + "-token\n"
		if i == 0 || i == 10 {
			want = "expired-secret"
		}
		if string(readFile(t, filepath.Join(dir, name+".token"))) != want {
			t.Fatalf("unexpected token contents for %s", name)
		}
	}
}

func parallelTokenConfigs(t *testing.T, count int, existing bool) string {
	t.Helper()
	cookies := filepath.Join(t.TempDir(), "cookies.txt")
	t.Setenv("COOKIES", cookies)
	writeSSOCookies(t, cookies)
	dir := t.TempDir()
	var input strings.Builder
	for i := range count {
		name := fmt.Sprintf("ctx%02d", i)
		fmt.Fprintf(&input, "user,https://api.%s.example.test:6443,%s,ci\n", name, name)
		if existing {
			if err := os.WriteFile(filepath.Join(dir, name+".token"), []byte("expired-secret"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := generate(t, input.String(), dir); err != nil {
		t.Fatal(err)
	}
	return dir
}
