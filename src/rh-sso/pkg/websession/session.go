// Package websession provides persistent, forkable cookie sessions for web login flows.
package websession

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Session shares persistent cookies across HTTP requests. Fork creates isolated
// browser sessions whose cookie updates are merged into the same file.
type Session struct {
	http    *http.Client
	cookies *cookieJar
}

// New loads a curl-compatible cookie file. An empty path uses ~/.kube/cookies.txt.
func New(cookieFile string) (*Session, error) {
	if cookieFile == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find home directory: %w", err)
		}
		cookieFile = filepath.Join(home, ".kube", "cookies.txt")
	}
	jar, err := newCookieJar(cookieFile)
	if err != nil {
		return nil, err
	}
	return &Session{http: &http.Client{Jar: jar, Timeout: 30 * time.Second}, cookies: jar}, nil
}

// Fork snapshots the current cookies for an independent flow. Concurrent forks
// share the HTTP transport and synchronized on-disk cookie persistence.
func (c *Session) Fork() (*Session, error) {
	jar, err := c.cookies.fork()
	if err != nil {
		return nil, err
	}
	client := *c.http
	client.Jar = jar
	return &Session{http: &client, cookies: jar}, nil
}

// Reset starts a fresh cookie session. Call it before starting concurrent flows.
func (c *Session) Reset() error {
	return c.cookies.reset()
}

// Page is the parsed HTML and final URL/status after following HTTP redirects.
type Page struct {
	URL        *url.URL
	Node       *html.Node
	StatusCode int
}

// Request sends a request, persists response cookies, and parses HTML with
// scripting disabled. An expected status of zero accepts any HTTP status.
func (c *Session) Request(ctx context.Context, method, target string, values url.Values, contentType string, expected int) (*Page, error) {
	req, err := http.NewRequestWithContext(ctx, method, target, strings.NewReader(values.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create authentication request: %w", err)
	}
	if values != nil {
		req.Header.Set("Content-Type", contentType)
	}
	response, err := c.http.Do(req)
	if response != nil {
		defer response.Body.Close()
	}
	// Redirect responses can update cookies even if the final request fails.
	saveErr := c.cookies.save()
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err // Do not include form/authorization query parameters.
		}
		return nil, fmt.Errorf("authentication request failed: %w", errors.Join(err, saveErr))
	}
	if saveErr != nil {
		return nil, fmt.Errorf("save cookies: %w", saveErr)
	}
	if expected != 0 && response.StatusCode != expected {
		return nil, fmt.Errorf("unexpected HTTP status %d (expected %d)", response.StatusCode, expected)
	}
	// This client does not execute JavaScript. SSO pages put required controls
	// and fallback links inside <noscript>, which the default parser hides.
	node, err := html.ParseWithOptions(response.Body, html.ParseOptionEnableScripting(false))
	if err != nil {
		return nil, fmt.Errorf("read authentication page: %w", err)
	}
	return &Page{URL: response.Request.URL, Node: node, StatusCode: response.StatusCode}, nil
}

// Resolve resolves a nonempty form action or link against the response URL.
func (p *Page) Resolve(reference string) (string, error) {
	if strings.TrimSpace(reference) == "" {
		return "", errors.New("missing form action or link URL")
	}
	u, err := url.Parse(reference)
	if err != nil {
		return "", errors.New("invalid form action or link URL")
	}
	u = p.URL.ResolveReference(u)
	if u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("form action or link must be an HTTP URL")
	}
	return u.String(), nil
}

// Element finds the first matching element. A nonempty key matches value as a
// whitespace-separated attribute token, like the CSS [key~="value"] selector.
func Element(node *html.Node, tag, key, value string) *html.Node {
	if node == nil {
		return nil
	}
	if node.Type == html.ElementNode && node.Data == tag {
		if key == "" {
			return node
		}
		for _, field := range strings.Fields(Attribute(node, key)) {
			if field == value {
				return node
			}
		}
	}
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		if found := Element(child, tag, key, value); found != nil {
			return found
		}
	}
	return nil
}

// Attribute returns an element attribute, or an empty string for a missing node/key.
func Attribute(node *html.Node, key string) string {
	if node != nil {
		for _, attr := range node.Attr {
			if attr.Key == key {
				return attr.Val
			}
		}
	}
	return ""
}

// Text returns all descendant text, or an empty string for a missing node.
func Text(node *html.Node) string {
	if node == nil {
		return ""
	}
	if node.Type == html.TextNode {
		return node.Data
	}
	var result strings.Builder
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		result.WriteString(Text(child))
	}
	return result.String()
}
