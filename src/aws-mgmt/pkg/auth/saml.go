package auth

import (
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

const roleAttribute = "https://aws.amazon.com/SAML/Attributes/Role"

type role struct {
	AccountID, ARN, PrincipalARN string
}

type account struct {
	ID, Name string
}

var (
	iamARNPattern         = regexp.MustCompile(`^arn:(aws(?:-[a-z0-9-]+)?):iam::([0-9]{12}):(role|saml-provider)/([!-~]+)$`)
	accountPattern        = regexp.MustCompile(`^Account:\s*(.*?)\s*\(([0-9]{12})\)$`)
	unnamedAccountPattern = regexp.MustCompile(`^Account:\s*([0-9]{12})$`)
)

func parseRoles(assertion string) ([]role, error) {
	data, err := base64.StdEncoding.DecodeString(assertion)
	if err != nil {
		return nil, errors.New("invalid base64 SAMLResponse")
	}
	var response struct {
		XMLName xml.Name `xml:"urn:oasis:names:tc:SAML:2.0:protocol Response"`
		Status  struct {
			Code struct {
				Value string `xml:"Value,attr"`
			} `xml:"StatusCode"`
		} `xml:"Status"`
		Assertions []struct {
			Attributes []struct {
				Name   string   `xml:"Name,attr"`
				Values []string `xml:"AttributeValue"`
			} `xml:"AttributeStatement>Attribute"`
		} `xml:"urn:oasis:names:tc:SAML:2.0:assertion Assertion"`
	}
	if err := xml.Unmarshal(data, &response); err != nil {
		return nil, errors.New("invalid XML SAMLResponse")
	}
	if code := response.Status.Code.Value; code != "" && code != "urn:oasis:names:tc:SAML:2.0:status:Success" {
		return nil, errors.New("identity provider returned an unsuccessful SAML response")
	}
	var roles []role
	seen := make(map[string]string)
	for _, assertion := range response.Assertions {
		for _, attribute := range assertion.Attributes {
			if attribute.Name != roleAttribute {
				continue
			}
			for _, value := range attribute.Values {
				parsed, err := parseRole(value)
				if err != nil {
					return nil, err
				}
				if provider, ok := seen[parsed.ARN]; ok {
					if provider != parsed.PrincipalARN {
						return nil, fmt.Errorf("multiple SAML providers for role %s", parsed.ARN)
					}
					continue
				}
				seen[parsed.ARN] = parsed.PrincipalARN
				roles = append(roles, parsed)
			}
		}
	}
	if len(roles) == 0 {
		return nil, errors.New("no AWS roles in SAMLResponse (an encrypted assertion is not supported)")
	}
	slices.SortFunc(roles, func(a, b role) int { return strings.Compare(a.ARN, b.ARN) })
	return roles, nil
}

func parseRole(value string) (role, error) {
	parts := strings.Split(value, ",")
	if len(parts) != 2 {
		return role{}, errors.New("invalid SAML role/provider pair")
	}
	parts[0], parts[1] = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if strings.Contains(parts[0], ":saml-provider/") {
		parts[0], parts[1] = parts[1], parts[0]
	}
	r, p := iamARNPattern.FindStringSubmatch(parts[0]), iamARNPattern.FindStringSubmatch(parts[1])
	if r == nil || p == nil || r[3] != "role" || p[3] != "saml-provider" || r[1] != p[1] || r[2] != p[2] {
		return role{}, errors.New("invalid or mismatched SAML role/provider ARNs")
	}
	// Reject empty or relative ARN path components before deriving token names.
	for _, segment := range strings.Split(r[4], "/") {
		if segment == "" || segment == "." || segment == ".." {
			return role{}, errors.New("invalid path in SAML role ARN")
		}
	}
	return role{AccountID: r[2], ARN: parts[0], PrincipalARN: parts[1]}, nil
}

func parseAccounts(node *html.Node) ([]account, error) {
	var accounts []account
	seen := make(map[string]string)
	var parseErr error
	walk(node, func(node *html.Node) {
		if node.Type != html.ElementNode || !slices.Contains(strings.Fields(attribute(node, "class")), "saml-account-name") {
			return
		}
		text := strings.Join(strings.Fields(nodeText(node)), " ")
		var parsed account
		if match := accountPattern.FindStringSubmatch(text); match != nil && match[1] != "" {
			parsed = account{ID: match[2], Name: match[1]}
		} else if match := unnamedAccountPattern.FindStringSubmatch(text); match != nil {
			parsed = account{ID: match[1], Name: match[1]}
		} else {
			parseErr = errors.New("unrecognized AWS account heading")
			return
		}
		if name, ok := seen[parsed.ID]; ok {
			if name != parsed.Name {
				parseErr = fmt.Errorf("conflicting names for AWS account %s", parsed.ID)
			}
			return
		}
		seen[parsed.ID] = parsed.Name
		accounts = append(accounts, parsed)
	})
	if parseErr != nil {
		return nil, parseErr
	}
	if len(accounts) == 0 {
		return nil, errors.New("no accounts found on the AWS role-selection page")
	}
	return accounts, nil
}

func samlAssertion(node *html.Node) string {
	var value string
	walk(node, func(node *html.Node) {
		if value == "" && node.Type == html.ElementNode && node.Data == "input" && attribute(node, "name") == "SAMLResponse" {
			value = attribute(node, "value")
		}
	})
	return strings.Join(strings.Fields(value), "")
}

func attribute(node *html.Node, name string) string {
	for _, attr := range node.Attr {
		if attr.Key == name {
			return attr.Val
		}
	}
	return ""
}

func nodeText(node *html.Node) string {
	var text strings.Builder
	walk(node, func(node *html.Node) {
		if node.Type == html.TextNode {
			text.WriteString(node.Data)
		}
	})
	return text.String()
}

func walk(node *html.Node, visit func(*html.Node)) {
	if node == nil {
		return
	}
	visit(node)
	for child := node.FirstChild; child != nil; child = child.NextSibling {
		walk(child, visit)
	}
}
