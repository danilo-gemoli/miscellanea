// Package sso checks RH SSO sessions and performs interactive authentication.
package sso

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"

	"github.com/danilo-gemoli/miscellanea/src/rh-sso/pkg/websession"
)

const ssoURL = "https://rover.redhat.com/apps"

// Client authenticates a cookie session that other web clients can reuse.
// Complete authentication before forking Session for concurrent operations.
type Client struct {
	*websession.Session
}

// New loads a curl-compatible cookie file. An empty path uses ~/.kube/cookies.txt.
func New(cookieFile string) (*Client, error) {
	session, err := websession.New(cookieFile)
	if err != nil {
		return nil, err
	}
	return &Client{Session: session}, nil
}

// Prompt obtains a Kerberos ID and PIN + TOKEN, hiding the latter on terminals.
type Prompt func() (username, password string, err error)

// IsAuthenticated follows redirects and checks for the SSO login/continue form.
// A GET is required: HEAD cannot distinguish a login page returning HTTP 200.
func (c *Client) IsAuthenticated(ctx context.Context) (bool, error) {
	p, err := c.Request(ctx, http.MethodGet, ssoURL, nil, "", 0)
	if err != nil {
		return false, fmt.Errorf("check RH SSO authentication: %w", err)
	}
	if p.StatusCode == http.StatusUnauthorized {
		return false, nil
	}
	if p.StatusCode != http.StatusOK {
		return false, fmt.Errorf("check RH SSO authentication: unexpected HTTP status %d", p.StatusCode)
	}
	return !isLogin(p), nil
}

func isLogin(p *websession.Page) bool {
	return loginForm(p) != nil ||
		websession.Element(p.Node, "input", "type", "password") != nil ||
		websession.Element(p.Node, "input", "name", "continue") != nil ||
		strings.Contains(websession.Text(websession.Element(p.Node, "title", "", "")), "Red Hat Internal SSO")
}

func loginForm(p *websession.Page) *html.Node {
	for _, id := range []string{"login-form", "login_form"} {
		if form := websession.Element(p.Node, "form", "id", id); form != nil {
			return form
		}
	}
	return nil
}

// Authenticate starts a fresh session, submits credentials until accepted, and
// follows finishLoginLink when present. If redirects already completed login,
// it verifies the resulting SSO session instead of requiring a manual link.
func (c *Client) Authenticate(ctx context.Context, prompt Prompt) error {
	if prompt == nil {
		return errors.New("RH SSO authentication requires a credential prompt")
	}
	if err := c.Reset(); err != nil {
		return fmt.Errorf("reset cookies: %w", err)
	}
	p, err := c.Request(ctx, http.MethodGet, ssoURL, nil, "", http.StatusUnauthorized)
	if err != nil {
		return fmt.Errorf("start RH SSO login: %w", err)
	}
	continueInput := websession.Element(p.Node, "input", "name", "continue")
	form := continueInput
	for form != nil && (form.Type != html.ElementNode || form.Data != "form") {
		form = form.Parent
	}
	action, err := p.Resolve(websession.Attribute(form, "action"))
	if err != nil {
		return fmt.Errorf("read CONTINUE form: %w", err)
	}
	values := url.Values{"continue": {websession.Attribute(continueInput, "value")}}
	p, err = c.Request(ctx, http.MethodPost, action, values, "application/x-www-form-urlencoded", http.StatusOK)
	if err != nil {
		return fmt.Errorf("submit CONTINUE form: %w", err)
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		form = loginForm(p)
		action, err = p.Resolve(websession.Attribute(form, "action"))
		if err != nil {
			return fmt.Errorf("read login form: %w", err)
		}
		contentType := websession.Attribute(form, "enctype")
		if contentType == "" {
			contentType = "application/x-www-form-urlencoded"
		}
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || mediaType != "application/x-www-form-urlencoded" {
			return errors.New("unsupported login form encoding")
		}
		submit := websession.Element(form, "input", "name", "submit")
		if submit == nil {
			submit = websession.Element(form, "input", "id", "submit")
		}
		if submit == nil {
			return errors.New("read login form: missing submit input")
		}
		username, password, err := prompt()
		if err != nil {
			return fmt.Errorf("read RH SSO credentials: %w", err)
		}
		values = url.Values{"username": {username}, "password": {password},
			"submit": {websession.Attribute(submit, "value")}}
		p, err = c.Request(ctx, http.MethodPost, action, values, contentType, http.StatusOK)
		if err != nil {
			return fmt.Errorf("submit RH SSO credentials: %w", err)
		}
		if !isLogin(p) {
			break
		}
	}
	finishLink := websession.Attribute(websession.Element(p.Node, "a", "id", "finishLoginLink"), "href")
	if finishLink == "" {
		// A redirect may have taken us directly to the authenticated application.
		// Verify the session independently; an arbitrary HTTP 200 is not enough.
		authenticated, err := c.IsAuthenticated(ctx)
		if err != nil {
			return fmt.Errorf("verify RH SSO session after login: %w", err)
		}
		if authenticated {
			return nil
		}
		// Report enough of the unexpected page to diagnose a changed login flow,
		// omitting query parameters, cookies, and form values.
		location := (&url.URL{Scheme: p.URL.Scheme, Host: p.URL.Host, Path: p.URL.Path}).String()
		title := strings.Join(strings.Fields(websession.Text(websession.Element(p.Node, "title", "", ""))), " ")
		return fmt.Errorf("missing finishLoginLink and RH SSO session is not authenticated (HTTP %d, URL %s, title %.160q)", p.StatusCode, location, title)
	}
	finish, err := p.Resolve(finishLink)
	if err != nil {
		return fmt.Errorf("read finishLoginLink: %w", err)
	}
	p, err = c.Request(ctx, http.MethodGet, finish, nil, "", http.StatusOK)
	if err != nil {
		return fmt.Errorf("finish RH SSO login: %w", err)
	}
	if isLogin(p) {
		return errors.New("RH SSO returned a login form after finishing authentication")
	}
	return nil
}
