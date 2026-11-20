package tests

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/danilo-gemoli/miscellanea/src/aws-mgmt/pkg/cli"
)

const (
	roleA          = "arn:aws:iam::123456789012:role/123456789012-admin"
	roleB          = "arn:aws:iam::999999999999:role/team/999999999999-readonly"
	tokenA         = "openshift-ci-infra-123456789012-admin.token"
	tokenB         = "999999999999-999999999999-readonly.token"
	providerA      = "arn:aws:iam::123456789012:saml-provider/RedHatInternal"
	providerB      = "arn:aws:iam::999999999999:saml-provider/RedHatInternal"
	launchPath     = "/auth/realms/EmployeeIDP/protocol/saml/clients/itaws"
	credentialJSON = `{"AccessKeyId":"FAKE_ACCESS_KEY","SecretAccessKey":"FAKE_SECRET_KEY","SessionToken":"FAKE_SESSION_TOKEN","Expiration":"2099-01-01T00:00:00+00:00"}`
	accountHTML    = `<div class="saml-account-name">Account: openshift-ci-infra (123456789012)</div><div class="saml-account-name">Account: 999999999999</div>`
)

func assertionFor(pairs ...string) string {
	var values strings.Builder
	for _, pair := range pairs {
		fmt.Fprintf(&values, "<s:AttributeValue>%s</s:AttributeValue>", pair)
	}
	xml := `<p:Response xmlns:p="urn:oasis:names:tc:SAML:2.0:protocol" xmlns:s="urn:oasis:names:tc:SAML:2.0:assertion"><s:Assertion><s:AttributeStatement><s:Attribute Name="https://aws.amazon.com/SAML/Attributes/Role">` + values.String() + `</s:Attribute></s:AttributeStatement></s:Assertion></p:Response>`
	return base64.StdEncoding.EncodeToString([]byte(xml))
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func cookieFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cookies.txt")
	writeFile(t, path, "# Netscape HTTP Cookie File\n#HttpOnly_auth.redhat.com\tFALSE\t/\tTRUE\t0\tsso\tFAKE_RH_COOKIE\n")
	return path
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Route only the two federation hosts to a local server. Cookie handling still
// sees the original HTTPS URLs, so cross-domain scope is exercised normally.
func mockFederation(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	original := http.DefaultTransport
	transport := original.(*http.Transport).Clone()
	transport.Proxy = nil
	t.Cleanup(transport.CloseIdleConnections)
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "auth.redhat.com" && req.URL.Host != "signin.aws.amazon.com" {
			return nil, errors.New("unexpected external request")
		}
		copy := req.Clone(req.Context())
		copy.Host = req.URL.Host
		copy.URL.Scheme, copy.URL.Host = target.Scheme, target.Host
		response, err := transport.RoundTrip(copy)
		if response != nil {
			response.Request = req
		}
		return response, err
	})
	t.Cleanup(func() { http.DefaultTransport = original })
}

func federation(t *testing.T, assertion, accounts string) {
	t.Helper()
	mockFederation(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Host + r.URL.Path {
		case "auth.redhat.com" + launchPath:
			cookie, err := r.Cookie("sso")
			if r.Method != http.MethodGet || err != nil || cookie.Value != "FAKE_RH_COOKIE" {
				t.Error("launch request did not carry the saved RH session")
			}
			http.SetCookie(w, &http.Cookie{Name: "updated", Value: "FAKE_NEW_COOKIE", Secure: true, Path: "/"})
			http.Redirect(w, r, "/assertion", http.StatusFound)
		case "auth.redhat.com/assertion":
			if _, err := r.Cookie("updated"); err != nil {
				t.Error("redirect did not send the updated cookie")
			}
			fmt.Fprintf(w, `<html><form action="https://signin.aws.amazon.com/saml"><noscript><input type="hidden" name="SAMLResponse" value="%s"></noscript></form></html>`, assertion)
		case "signin.aws.amazon.com/saml":
			if r.Header.Get("Cookie") != "" {
				t.Error("RH cookies were sent to AWS")
			}
			if r.Method != http.MethodPost || r.ParseForm() != nil || r.PostForm.Get("SAMLResponse") != assertion {
				t.Error("incorrect SAML form submission")
			}
			fmt.Fprint(w, accounts)
		default:
			t.Errorf("unexpected federation request: %s%s", r.Host, r.URL.Path)
			http.NotFound(w, r)
		}
	})
}

type stsRequest struct {
	RoleARN, PrincipalARN, Region, Assertion, AssertionFile string
}

// A fake aws executable invokes this test binary, which forwards the invocation
// to a local STS fixture. The real os/exec and private assertion file are tested.
func mockAWS(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	path := filepath.Join(binDir, "aws")
	writeFile(t, path, "#!/bin/sh\nexec \"$AWS_MGMT_TEST_BINARY\" -test.run=^TestAWSHelper$ -- \"$@\"\n")
	if err := os.Chmod(path, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AWS_MGMT_TEST_BINARY", executable)
	t.Setenv("AWS_MGMT_TEST_HELPER", "1")
	t.Setenv("AWS_MGMT_TEST_STS", server.URL)
}

func TestAWSHelper(t *testing.T) {
	if os.Getenv("AWS_MGMT_TEST_HELPER") != "1" {
		return
	}
	fail := func(message string) {
		fmt.Fprintln(os.Stderr, message)
		os.Exit(1)
	}
	separator := slices.Index(os.Args, "--")
	if separator == -1 {
		fail("missing command arguments")
	}
	args := os.Args[separator+1:]
	if len(args) < 2 || args[0] != "sts" || args[1] != "assume-role-with-saml" {
		fail("incorrect AWS subcommand")
	}
	flags := make(map[string]string)
	for i := 2; i < len(args); i++ {
		if args[i] == "--no-sign-request" {
			flags[args[i]] = "true"
			continue
		}
		if i+1 == len(args) {
			fail("missing flag value")
		}
		flags[args[i]] = args[i+1]
		i++
	}
	if flags["--query"] != "Credentials" || flags["--output"] != "json" || flags["--no-sign-request"] != "true" || os.Getenv("AWS_PAGER") != "" || os.Getenv("AWS_CLI_AUTO_PROMPT") != "off" {
		fail("incorrect AWS CLI options or environment")
	}
	if !strings.HasPrefix(flags["--saml-assertion"], "file://") {
		fail("assertion must be passed through a file")
	}
	path := strings.TrimPrefix(flags["--saml-assertion"], "file://")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		fail("incorrect assertion file permissions")
	}
	assertion, err := os.ReadFile(path)
	if err != nil {
		fail("cannot read assertion")
	}
	request, _ := json.Marshal(stsRequest{RoleARN: flags["--role-arn"], PrincipalARN: flags["--principal-arn"], Region: flags["--region"], Assertion: string(assertion), AssertionFile: path})
	response, err := http.Post(os.Getenv("AWS_MGMT_TEST_STS"), "application/json", bytes.NewReader(request))
	if err != nil {
		fail("fixture request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(os.Stderr, response.Body)
		os.Exit(1)
	}
	_, _ = io.Copy(os.Stdout, response.Body)
	os.Exit(0)
}

func execute(ctx context.Context, args ...string) (string, error) {
	var logs bytes.Buffer
	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.Lock(zapcore.AddSync(&logs)), zap.InfoLevel))
	cmd := cli.NewCommand(logger)
	cmd.SetArgs(args)
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	err := cmd.ExecuteContext(ctx)
	return logs.String(), err
}

func decodeSTS(t *testing.T, r *http.Request) stsRequest {
	t.Helper()
	var request stsRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		t.Error(err)
	}
	return request
}
