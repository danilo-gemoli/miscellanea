// Package auth retrieves OpenShift user tokens using an authenticated web session.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/websession"
)

// Newer OAuth token pages render the token using this specific inline call.
// Match only a single bearer-token literal for the token element, not the login
// or curl command snippets, and never execute JavaScript from the response.
var tokenSnippet = regexp.MustCompile(
	`\bcodeSnippet\s*\(\s*document\.getElementById\s*\(\s*(?:'token'|"token")\s*\)\s*,\s*\[\s*` +
		`(?:'([A-Za-z0-9._~+/=-]+)'|"([A-Za-z0-9._~+/=-]+)")\s*,?\s*\]\s*\)`)

// OAuthEndpoint maps an OpenShift API URL to its default OAuth route, following
// the same api.<cluster>:6443 -> oauth-openshift.apps.<cluster> convention as login.sh.
func OAuthEndpoint(server string) (string, error) {
	u, err := url.Parse(server)
	if err != nil || u == nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.HasPrefix(u.Hostname(), "api.") {
		return "", errors.New("cannot derive OAuth endpoint: expected an HTTP(S) API URL with an api. hostname")
	}
	host := "oauth-openshift.apps." + strings.TrimPrefix(u.Hostname(), "api.")
	if port := u.Port(); port != "" && port != "6443" {
		host = net.JoinHostPort(host, port)
	}
	return (&url.URL{Scheme: u.Scheme, Host: host}).String(), nil
}

// UserToken obtains a token from the cluster UI using the current SSO cookies.
// Concurrent calls use independent browser sessions so OAuth/CSRF cookies on the
// same SSO or cluster host cannot overwrite another flow's in-flight state.
func UserToken(ctx context.Context, session *websession.Session, endpoint string) (string, error) {
	flow, err := session.Fork()
	if err != nil {
		return "", fmt.Errorf("create token session: %w", err)
	}
	p, err := flow.Request(ctx, http.MethodGet, strings.TrimRight(endpoint, "/")+"/oauth/token/request", nil, "", http.StatusOK)
	if err != nil {
		return "", fmt.Errorf("request cluster token: %w", err)
	}
	main := websession.Element(websession.Element(p.Node, "body", "", ""), "main", "", "")
	link := websession.Element(main, "a", "title", "RedHat_Internal_SSO")
	if link == nil {
		link = websession.Element(main, "a", "title", "RedHat_Internal")
	}
	login, err := p.Resolve(websession.Attribute(link, "href"))
	if err != nil {
		return "", fmt.Errorf("read RH SSO provider link: %w", err)
	}
	p, err = flow.Request(ctx, http.MethodGet, login, nil, "", http.StatusOK)
	if err != nil {
		return "", fmt.Errorf("select RH SSO provider: %w", err)
	}
	form := websession.Element(p.Node, "form", "", "")
	action, err := p.Resolve(websession.Attribute(form, "action"))
	if err != nil {
		return "", fmt.Errorf("read display-token form: %w", err)
	}
	code := websession.Attribute(websession.Element(form, "input", "name", "code"), "value")
	csrf := websession.Attribute(websession.Element(form, "input", "name", "csrf"), "value")
	if code == "" || csrf == "" {
		return "", errors.New("display-token form is missing code or csrf")
	}
	p, err = flow.Request(ctx, http.MethodPost, action, url.Values{"code": {code}, "csrf": {csrf}}, "application/x-www-form-urlencoded", http.StatusOK)
	if err != nil {
		return "", fmt.Errorf("display cluster token: %w", err)
	}
	return userToken(p)
}

func userToken(p *websession.Page) (string, error) {
	// Newer OpenShift OAuth pages identify the token explicitly; older pages
	// render it in a code element. Other pre elements contain shell commands.
	node := websession.Element(p.Node, "pre", "id", "token")
	token := strings.TrimSpace(websession.Text(node))
	if node == nil {
		token = strings.TrimSpace(websession.Text(websession.Element(p.Node, "code", "", "")))
	} else if token == "" {
		token = scriptToken(p)
	}
	if token == "" || len(strings.Fields(token)) != 1 {
		return "", errors.New("token response does not contain a nonempty token in pre#token, its codeSnippet, or code")
	}
	return token, nil
}

func scriptToken(p *websession.Page) string {
	for node := range p.Node.Descendants() {
		if node.Type != html.ElementNode || node.Data != "script" || websession.Attribute(node, "src") != "" {
			continue
		}
		if match := tokenSnippet.FindStringSubmatch(websession.Text(node)); match != nil {
			return match[1] + match[2] // Single-quoted or double-quoted literal.
		}
	}
	return ""
}
