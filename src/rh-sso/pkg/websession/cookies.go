package websession

import (
	"bufio"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/danilo-gemoli/miscellanea/src/rh-sso/pkg/fileutil"
)

// cookieJar retains the attributes that net/http/cookiejar omits from Cookies,
// allowing sessions to be shared with curl's Netscape-format cookie files.
type cookieJar struct {
	jar     *cookiejar.Jar
	mu      sync.Mutex
	cookies map[string]http.Cookie
	store   *cookieStore
}

// Browser sessions are isolated, but all response cookies are merged into one
// store. Holding its lock through each atomic write prevents lost updates.
type cookieStore struct {
	mu      sync.Mutex
	path    string
	cookies map[string]http.Cookie
}

func newCookieJar(path string) (*cookieJar, error) {
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, err
	}
	j := &cookieJar{
		jar: jar, cookies: make(map[string]http.Cookie),
		store: &cookieStore{path: path, cookies: make(map[string]http.Cookie)},
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return j, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read cookies file: %w", err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for line := 1; scanner.Scan(); line++ {
		text := scanner.Text()
		httpOnly := strings.HasPrefix(text, "#HttpOnly_")
		if text == "" || strings.HasPrefix(text, "#") && !httpOnly {
			continue
		}
		fields := strings.SplitN(strings.TrimPrefix(text, "#HttpOnly_"), "\t", 7)
		if len(fields) != 7 {
			return nil, fmt.Errorf("invalid cookies file at line %d", line)
		}
		expires, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid cookie expiry at line %d", line)
		}
		cookie := &http.Cookie{Name: fields[5], Value: fields[6], Path: fields[2], Secure: fields[3] == "TRUE", HttpOnly: httpOnly}
		if fields[1] == "TRUE" {
			cookie.Domain = fields[0]
		}
		if expires != 0 {
			cookie.Expires = time.Unix(expires, 0)
		}
		u := &url.URL{Scheme: "https", Host: strings.TrimPrefix(fields[0], "."), Path: "/"}
		j.SetCookies(u, []*http.Cookie{cookie})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read cookies file: %w", err)
	}
	return j, nil
}

func (j *cookieJar) Cookies(u *url.URL) []*http.Cookie {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.jar.Cookies(u)
}

func (j *cookieJar) fork() (*cookieJar, error) {
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	cookies := maps.Clone(j.cookies)
	j.mu.Unlock()
	for _, cookie := range cookies {
		u := &url.URL{Scheme: "https", Host: strings.TrimPrefix(cookie.Domain, "."), Path: cookie.Path}
		if !strings.HasPrefix(cookie.Domain, ".") {
			cookie.Domain = "" // Retain host-only scope.
		}
		cookie.MaxAge = 0 // Expires already records the original absolute expiry.
		jar.SetCookies(u, []*http.Cookie{&cookie})
	}
	return &cookieJar{jar: jar, cookies: cookies, store: j.store}, nil
}

func (j *cookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.jar.SetCookies(u, cookies)
	j.store.mu.Lock()
	defer j.store.mu.Unlock()
	for _, cookie := range cookies {
		c := *cookie
		host := strings.ToLower(u.Hostname())
		domain := strings.ToLower(strings.TrimPrefix(c.Domain, "."))
		if domain != "" {
			if host != domain && !strings.HasSuffix(host, "."+domain) {
				continue
			}
			if suffix, _ := publicsuffix.PublicSuffix(domain); suffix == domain && host != domain {
				continue
			}
			c.Domain = "." + domain
		} else {
			c.Domain = host
		}
		if !strings.HasPrefix(c.Path, "/") {
			c.Path = "/"
			if index := strings.LastIndex(u.Path, "/"); index > 0 {
				c.Path = u.Path[:index]
			}
		}
		key := strings.TrimPrefix(c.Domain, ".") + "\t" + c.Path + "\t" + c.Name
		if c.MaxAge < 0 || !c.Expires.IsZero() && !c.Expires.After(time.Now()) && c.MaxAge <= 0 {
			delete(j.cookies, key)
			delete(j.store.cookies, key)
			continue
		}
		if c.MaxAge > 0 {
			c.Expires = time.Now().Add(time.Duration(c.MaxAge) * time.Second)
		}
		if c.Valid() == nil {
			j.cookies[key] = c
			j.store.cookies[key] = c
		}
	}
}

func (j *cookieJar) save() error {
	return j.store.save()
}

func (s *cookieStore) save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *cookieStore) saveLocked() error {
	var data strings.Builder
	data.WriteString("# Netscape HTTP Cookie File\n")
	for _, key := range slices.Sorted(maps.Keys(s.cookies)) {
		c := s.cookies[key]
		if !c.Expires.IsZero() && !c.Expires.After(time.Now()) {
			continue
		}
		domain := c.Domain
		if c.HttpOnly {
			domain = "#HttpOnly_" + domain
		}
		var expires int64
		if !c.Expires.IsZero() {
			expires = c.Expires.Unix()
		}
		fmt.Fprintf(&data, "%s\t%s\t%s\t%s\t%d\t%s\t%s\n", domain,
			strings.ToUpper(strconv.FormatBool(strings.HasPrefix(c.Domain, "."))), c.Path,
			strings.ToUpper(strconv.FormatBool(c.Secure)), expires, c.Name, c.Value)
	}
	return fileutil.WritePrivate(s.path, []byte(data.String()))
}

func (j *cookieJar) reset() error {
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.jar = jar
	j.cookies = make(map[string]http.Cookie)
	j.store.mu.Lock()
	defer j.store.mu.Unlock()
	j.store.cookies = make(map[string]http.Cookie)
	return j.store.saveLocked()
}
