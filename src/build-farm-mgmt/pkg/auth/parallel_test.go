package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/websession"
)

func TestParallelTokenFlowsIsolateCookies(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var flows atomic.Int32
	secondAtDisplay := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token/request":
			if cookie, err := r.Cookie("sso"); err != nil || cookie.Value != "ready" {
				t.Error("flow did not inherit the SSO session")
			}
			id := fmt.Sprint(flows.Add(1))
			http.SetCookie(w, &http.Cookie{Name: "flow", Value: id, Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "marker" + id, Value: "saved", Path: "/"})
			fmt.Fprintf(w, `<body><main><a title="RedHat_Internal_SSO" href="/provider?flow=%s">Login</a></main></body>`, id)
		case "/provider":
			id := r.URL.Query().Get("flow")
			if id == "1" {
				// The second flow overwrites the same cookie before the first flow
				// submits its form. A shared browser jar would send the wrong cookie.
				select {
				case <-secondAtDisplay:
				case <-ctx.Done():
					http.Error(w, "other flow did not complete", http.StatusGatewayTimeout)
					return
				}
			}
			fmt.Fprintf(w, `<form action="/display?flow=%s"><input name="code" value="code"><input name="csrf" value="csrf"></form>`, id)
		case "/display":
			id := r.URL.Query().Get("flow")
			if id == "2" {
				close(secondAtDisplay)
			}
			if cookie, err := r.Cookie("flow"); err != nil || cookie.Value != id {
				http.Error(w, "OAuth flow cookie was overwritten", http.StatusConflict)
				return
			}
			fmt.Fprintf(w, "<code>sha256~flow%s</code>", id)
		case "/check-base":
			if _, err := r.Cookie("flow"); err == nil {
				t.Error("per-flow cookies leaked back into the base session")
			}
		case "/check-persistence":
			for _, name := range []string{"sso", "marker1", "marker2"} {
				if _, err := r.Cookie(name); err != nil {
					t.Errorf("cookie %s was lost during concurrent persistence", name)
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "cookies.txt")
	origin, _ := url.Parse(server.URL)
	initialCookies := fmt.Sprintf("%s\tFALSE\t/\tFALSE\t0\tsso\tready\n", origin.Hostname())
	if err := os.WriteFile(path, []byte(initialCookies), 0600); err != nil {
		t.Fatal(err)
	}
	client, err := websession.New(path)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if token, err := UserToken(ctx, client, server.URL); err != nil || token == "" {
				t.Errorf("parallel token flow failed: %v", err)
			}
		})
	}
	wg.Wait()
	// Both flows' changes must reach the same on-disk cookie file, despite
	// independent in-memory sessions and concurrent atomic replacements.
	reloaded, err := websession.New(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reloaded.Request(ctx, http.MethodGet, server.URL+"/check-persistence", nil, "", http.StatusOK); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Request(ctx, http.MethodGet, server.URL+"/check-base", nil, "", http.StatusOK); err != nil {
		t.Fatal(err)
	}
}
