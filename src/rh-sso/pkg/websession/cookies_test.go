package websession

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCookiePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.txt")
	jar, err := newCookieJar(path)
	if err != nil {
		t.Fatal(err)
	}
	origin, _ := url.Parse("https://auth.example.com/login/step")
	jar.SetCookies(origin, []*http.Cookie{
		{Name: "session", Value: "host-only", Secure: true, HttpOnly: true},
		{Name: "shared", Value: "domain", Domain: ".example.com", Path: "/", Secure: true, MaxAge: 300},
		{Name: "expired", Value: "discard", Path: "/", Expires: time.Now().Add(-time.Hour)},
		{Name: "deleted", Value: "discard", Path: "/"},
		{Name: "foreign", Value: "discard", Domain: ".other.com", Path: "/"},
	})
	jar.SetCookies(origin, []*http.Cookie{{Name: "deleted", Path: "/", MaxAge: -1}})
	if err := jar.save(); err != nil {
		t.Fatal(err)
	}
	jar, err = newCookieJar(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		url  string
		want map[string]string
	}{
		{"https://auth.example.com/login/step", map[string]string{"session": "host-only", "shared": "domain"}},
		{"https://auth.example.com/", map[string]string{"shared": "domain"}},
		{"https://other.example.com/login/step", map[string]string{"shared": "domain"}},
		{"http://auth.example.com/login/step", map[string]string{}},
		{"https://other.com/", map[string]string{}},
	} {
		t.Run(tt.url, func(t *testing.T) {
			u, _ := url.Parse(tt.url)
			cookies := jar.Cookies(u)
			if len(cookies) != len(tt.want) {
				t.Fatalf("got %d cookies, want %d", len(cookies), len(tt.want))
			}
			for _, cookie := range cookies {
				if cookie.Value != tt.want[cookie.Name] {
					t.Errorf("unexpected cookie %s", cookie.Name)
				}
			}
		})
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "#HttpOnly_auth.example.com\tFALSE\t/login\tTRUE\t0\tsession") || strings.Contains(string(data), "discard") {
		t.Fatal("cookie attributes or deletions were not persisted correctly")
	}
}
