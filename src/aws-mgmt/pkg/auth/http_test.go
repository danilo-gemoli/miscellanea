package auth

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestReadCookies(t *testing.T) {
	future := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	for _, tt := range []struct {
		name, contents string
		want           map[string]string
	}{
		{
			name:     "HTTPOnly session cookie is host only and secure",
			contents: "# Netscape HTTP Cookie File\n\n#HttpOnly_auth.redhat.com\tFALSE\t/\tTRUE\t0\tsid\tfake\n",
			want: map[string]string{
				"https://auth.redhat.com/":           "sid=fake",
				"http://auth.redhat.com/":            "",
				"https://child.auth.redhat.com/":     "",
				"https://signin.aws.amazon.com/saml": "",
			},
		},
		{
			name:     "domain and path scope",
			contents: ".redhat.com\tTRUE\t/auth\tFALSE\t" + future + "\tsid\tfake\r\n",
			want: map[string]string{
				"https://auth.redhat.com/auth/login": "sid=fake",
				"http://redhat.com/auth":             "sid=fake",
				"https://auth.redhat.com/":           "",
				"https://auth.redhat.com/auth-other": "",
				"https://notredhat.com/auth":         "",
			},
		},
		{
			name:     "expired cookie omitted",
			contents: "auth.redhat.com\tFALSE\t/\tTRUE\t1\tsid\texpired\n",
			want:     map[string]string{"https://auth.redhat.com/": ""},
		},
		{
			name:     "empty cookie value",
			contents: "auth.redhat.com\tFALSE\t/\tTRUE\t0\tsid\t\n",
			want:     map[string]string{"https://auth.redhat.com/": "sid="},
		},
		{
			name:     "large session cookie",
			contents: "auth.redhat.com\tFALSE\t/\tTRUE\t0\tsid\t" + strings.Repeat("x", 100000) + "\n",
			want:     map[string]string{"https://auth.redhat.com/": "sid=" + strings.Repeat("x", 100000)},
		},
		{
			name: "empty file",
			want: map[string]string{"https://auth.redhat.com/": ""},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			jar, err := readCookies(strings.NewReader(tt.contents))
			if err != nil {
				t.Fatal(err)
			}
			for target, want := range tt.want {
				u, err := url.Parse(target)
				if err != nil {
					t.Fatal(err)
				}
				var sent []string
				for _, cookie := range jar.Cookies(u) {
					sent = append(sent, cookie.String())
				}
				if strings.Join(sent, "; ") != want {
					t.Errorf("incorrect cookies for %s", target)
				}
			}
		})
	}
}

func TestInvalidCookies(t *testing.T) {
	for _, tt := range []struct {
		name, contents, want string
	}{
		{"missing columns", "SECRET_COOKIE", "invalid cookies file"},
		{"invalid expiry", "auth.redhat.com\tFALSE\t/\tTRUE\tSECRET_COOKIE\tsid\tvalue", "invalid cookie expiry"},
		{"invalid subdomain flag", "auth.redhat.com\tinvalid\t/\tTRUE\t0\tsid\tSECRET_COOKIE", "invalid cookies file"},
		{"invalid secure flag", "auth.redhat.com\tFALSE\t/\tinvalid\t0\tsid\tSECRET_COOKIE", "invalid cookies file"},
		{"invalid name", "auth.redhat.com\tFALSE\t/\tTRUE\t0\tbad name\tSECRET_COOKIE", "invalid cookie"},
		{"invalid value", "auth.redhat.com\tFALSE\t/\tTRUE\t0\tsid\tSECRET_COOKIE\x00", "invalid cookie"},
		{"empty domain", "\tFALSE\t/\tTRUE\t0\tsid\tSECRET_COOKIE", "invalid cookies file"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := readCookies(strings.NewReader(tt.contents))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
			if strings.Contains(err.Error(), "SECRET_COOKIE") {
				t.Fatal("cookie contents appeared in an error")
			}
		})
	}
}

func TestMissingCookieFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-cookies.txt")
	_, err := newHTTPClient(path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing-file error, got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created an input cookie file")
	}
}
