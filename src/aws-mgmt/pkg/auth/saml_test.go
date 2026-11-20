package auth

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

const (
	testRole     = "arn:aws:iam::123456789012:role/team/admin"
	testProvider = "arn:aws:iam::123456789012:saml-provider/RedHatInternal"
)

func samlResponse(values ...string) string {
	var attributes strings.Builder
	for _, value := range values {
		fmt.Fprintf(&attributes, "<s:AttributeValue>%s</s:AttributeValue>", value)
	}
	return `<p:Response xmlns:p="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:s="urn:oasis:names:tc:SAML:2.0:assertion"><s:Assertion><s:AttributeStatement><s:Attribute Name="` + roleAttribute + `">` + attributes.String() + `</s:Attribute></s:AttributeStatement></s:Assertion></p:Response>`
}

func TestParseRoles(t *testing.T) {
	for _, tt := range []struct {
		name, xml, wantError string
		count                int
	}{
		{name: "role first", xml: samlResponse(testRole + "," + testProvider), count: 1},
		{name: "provider first with whitespace", xml: samlResponse(" " + testProvider + ",\n" + testRole + " "), count: 1},
		{name: "deduplicated", xml: samlResponse(testRole+","+testProvider, testProvider+","+testRole), count: 1},
		{name: "multiple roles", xml: samlResponse(testRole+","+testProvider, testRole+"-readonly,"+testProvider), count: 2},
		{name: "no roles", xml: samlResponse(), wantError: "no AWS roles"},
		{name: "unrelated attribute", xml: strings.ReplaceAll(samlResponse(testRole+","+testProvider), roleAttribute, "unrelated"), wantError: "no AWS roles"},
		{name: "wrong response namespace", xml: strings.ReplaceAll(samlResponse(testRole+","+testProvider), "urn:oasis:names:tc:SAML:2.0:protocol", "wrong"), wantError: "invalid XML"},
		{name: "malformed XML", xml: "<Response>", wantError: "invalid XML"},
		{name: "invalid pair", xml: samlResponse(testRole), wantError: "invalid SAML role/provider pair"},
		{name: "different accounts", xml: samlResponse(testRole + "," + strings.ReplaceAll(testProvider, "123456789012", "999999999999")), wantError: "mismatched"},
		{name: "different partitions", xml: samlResponse(testRole + "," + strings.ReplaceAll(testProvider, "arn:aws:", "arn:aws-cn:")), wantError: "mismatched"},
		{name: "two roles", xml: samlResponse(testRole + "," + testRole), wantError: "mismatched"},
		{name: "invalid account id", xml: samlResponse("arn:aws:iam::1:role/admin," + testProvider), wantError: "mismatched"},
		{name: "ambiguous provider", xml: samlResponse(testRole+","+testProvider, testRole+","+testProvider+"Other"), wantError: "multiple SAML providers"},
		{name: "parent path", xml: samlResponse("arn:aws:iam::123456789012:role/../../outside," + testProvider), wantError: "invalid path"},
		{name: "current path", xml: samlResponse("arn:aws:iam::123456789012:role/./admin," + testProvider), wantError: "invalid path"},
		{name: "empty path segment", xml: samlResponse("arn:aws:iam::123456789012:role/team//admin," + testProvider), wantError: "invalid path"},
		{name: "SAML failure", xml: `<p:Response xmlns:p="urn:oasis:names:tc:SAML:2.0:protocol"><p:Status><p:StatusCode Value="urn:oasis:names:tc:SAML:2.0:status:Responder"/></p:Status></p:Response>`, wantError: "unsuccessful"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			roles, err := parseRoles(base64.StdEncoding.EncodeToString([]byte(tt.xml)))
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("expected %q, got %v", tt.wantError, err)
				}
				return
			}
			if err != nil || len(roles) != tt.count {
				t.Fatalf("roles=%v, err=%v", roles, err)
			}
			if roles[0] != (role{AccountID: "123456789012", ARN: testRole, PrincipalARN: testProvider}) {
				t.Fatalf("incorrect role: %+v", roles[0])
			}
		})
	}
	if _, err := parseRoles("not-base64!"); err == nil || !strings.Contains(err.Error(), "base64") {
		t.Fatalf("expected base64 error, got %v", err)
	}
}

func TestParseAccounts(t *testing.T) {
	for _, tt := range []struct {
		name, html, wantError string
		want                  []account
	}{
		{name: "alias", html: `<div class="saml-account-name">Account: openshift-ci (123456789012)</div>`, want: []account{{ID: "123456789012", Name: "openshift-ci"}}},
		{name: "numeric", html: `<div class="saml-account-name">Account: 123456789012</div>`, want: []account{{ID: "123456789012", Name: "123456789012"}}},
		{name: "nested text and multiple classes", html: `<div class="selected saml-account-name"> Account: <b>CI &amp; Infra</b> (123456789012) </div>`, want: []account{{ID: "123456789012", Name: "CI & Infra"}}},
		{name: "nested accounts", html: `<div class="saml-account"><div class="saml-account-name">Account: first (123456789012)</div><div class="saml-account"><label>admin</label></div></div><div class="saml-account-name">Account: second (999999999999)</div>`, want: []account{{ID: "123456789012", Name: "first"}, {ID: "999999999999", Name: "second"}}},
		{name: "duplicate account", html: strings.Repeat(`<div class="saml-account-name">Account: first (123456789012)</div>`, 2), want: []account{{ID: "123456789012", Name: "first"}}},
		{name: "conflicting account", html: `<div class="saml-account-name">Account: first (123456789012)</div><div class="saml-account-name">Account: second (123456789012)</div>`, wantError: "conflicting"},
		{name: "bad ID", html: `<div class="saml-account-name">Account: first (123)</div>`, wantError: "unrecognized"},
		{name: "missing alias and ID", html: `<div class="saml-account-name">Account: </div>`, wantError: "unrecognized"},
		{name: "login page", html: `<form><input type="password"></form>`, wantError: "no accounts"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			node, err := html.Parse(strings.NewReader(tt.html))
			if err != nil {
				t.Fatal(err)
			}
			accounts, err := parseAccounts(node)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("expected %q, got %v", tt.wantError, err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(accounts, tt.want) {
				t.Fatalf("accounts=%v, err=%v; want %v", accounts, err, tt.want)
			}
		})
	}
}
