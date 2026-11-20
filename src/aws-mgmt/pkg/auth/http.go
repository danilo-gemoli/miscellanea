package auth

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/publicsuffix"
)

// newHTTPClient consumes a Netscape-format cookie file. Response cookies stay
// in this client's jar for redirects and subsequent requests during login.
func newHTTPClient(cookieFile string) (*http.Client, error) {
	if cookieFile == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find home directory: %w", err)
		}
		cookieFile = filepath.Join(home, ".kube", "cookies.txt")
	}
	file, err := os.Open(cookieFile)
	if err != nil {
		return nil, fmt.Errorf("read cookies file: %w", err)
	}
	defer file.Close()
	jar, err := readCookies(file)
	if err != nil {
		return nil, err
	}
	return &http.Client{Jar: jar, Timeout: 30 * time.Second}, nil
}

func readCookies(input io.Reader) (*cookiejar.Jar, error) {
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, err
	}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for line := 1; scanner.Scan(); line++ {
		text := scanner.Text()
		httpOnly := strings.HasPrefix(text, "#HttpOnly_")
		if text == "" || strings.HasPrefix(text, "#") && !httpOnly {
			continue
		}
		fields := strings.SplitN(strings.TrimPrefix(text, "#HttpOnly_"), "\t", 7)
		if len(fields) != 7 || fields[0] == "" ||
			(fields[1] != "TRUE" && fields[1] != "FALSE") ||
			(fields[3] != "TRUE" && fields[3] != "FALSE") {
			return nil, fmt.Errorf("invalid cookies file at line %d", line)
		}
		expires, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid cookie expiry at line %d", line)
		}
		cookie := &http.Cookie{
			Name: fields[5], Value: fields[6], Path: fields[2],
			Secure: fields[3] == "TRUE", HttpOnly: httpOnly,
		}
		if fields[1] == "TRUE" {
			cookie.Domain = fields[0]
		}
		// Expiry zero represents a session cookie, not January 1970.
		if expires != 0 {
			cookie.Expires = time.Unix(expires, 0)
		}
		if cookie.Valid() != nil {
			return nil, fmt.Errorf("invalid cookie at line %d", line)
		}
		origin := &url.URL{Scheme: "https", Host: strings.TrimPrefix(fields[0], "."), Path: "/"}
		jar.SetCookies(origin, []*http.Cookie{cookie})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read cookies file: %w", err)
	}
	return jar, nil
}

func requestPage(ctx context.Context, client *http.Client, method, target string, values url.Values) (*html.Node, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create authentication request: %w", err)
	}
	if values != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	response, err := client.Do(req)
	if response != nil {
		defer response.Body.Close()
	}
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // Redirect query parameters can contain authentication data.
		}
		return nil, fmt.Errorf("authentication request failed: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %d (expected %d)", response.StatusCode, http.StatusOK)
	}
	// Include form controls inside noscript; this client does not run JavaScript.
	node, err := html.ParseWithOptions(response.Body, html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, fmt.Errorf("read authentication page: %w", err)
	}
	return node, nil
}
