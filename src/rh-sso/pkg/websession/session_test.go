package websession

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestForkIsolationAndPersistence(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/seed" {
			http.SetCookie(w, &http.Cookie{Name: "seed", Value: "ready", Path: "/"})
			return
		}
		if cookie, err := r.Cookie("seed"); err != nil || cookie.Value != "ready" {
			t.Error("fork did not inherit the authenticated session")
		}
		flow := r.URL.Query().Get("flow")
		switch r.URL.Path {
		case "/start":
			if _, err := r.Cookie("state"); err == nil {
				t.Error("fork inherited another flow's state")
			}
			http.SetCookie(w, &http.Cookie{Name: "state", Value: flow, Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "flow" + flow, Value: "saved", Path: "/"})
		case "/check":
			if cookie, err := r.Cookie("state"); err != nil || cookie.Value != flow {
				t.Error("concurrent flows shared browser state")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "cookies.txt")
	session, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Request(t.Context(), http.MethodGet, server.URL+"/seed", nil, "", http.StatusOK); err != nil {
		t.Fatal(err)
	}
	const flows = 8
	var wg sync.WaitGroup
	for i := range flows {
		fork, err := session.Fork()
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			for _, step := range []string{"start", "check"} {
				target := fmt.Sprintf("%s/%s?flow=%d", server.URL, step, i)
				if _, err := fork.Request(t.Context(), http.MethodGet, target, nil, "", http.StatusOK); err != nil {
					t.Errorf("flow %d: %v", i, err)
					return
				}
			}
		})
	}
	wg.Wait()
	origin, _ := url.Parse(server.URL)
	for _, cookie := range session.cookies.Cookies(origin) {
		if cookie.Name != "seed" {
			t.Errorf("fork changed the original session's %s cookie", cookie.Name)
		}
	}
	reloaded, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := 0
	for _, cookie := range reloaded.cookies.Cookies(origin) {
		if strings.HasPrefix(cookie.Name, "flow") && cookie.Value == "saved" {
			saved++
		}
	}
	if saved != flows {
		t.Fatalf("persisted %d flow cookies, want %d", saved, flows)
	}
}
