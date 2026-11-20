package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/danilo-gemoli/miscellanea/src/aws-mgmt/pkg/auth"
)

func TestLoginParallel(t *testing.T) {
	secondRole := "arn:aws:iam::123456789012:role/team/123456789012-readonly"
	unlistedRole := "arn:aws:iam::888888888888:role/888888888888-admin"
	assertion := assertionFor(roleA+","+providerA, providerA+","+secondRole,
		roleB+","+providerB, roleA+","+providerA,
		unlistedRole+",arn:aws:iam::888888888888:saml-provider/RedHatInternal")
	federation(t, assertion, accountHTML)
	expected := map[string]string{roleA: providerA, secondRole: providerA, roleB: providerB}
	requests := make(chan stsRequest, len(expected))
	var active, maxActive atomic.Int32
	ready := make(chan struct{})
	mockAWS(t, func(w http.ResponseWriter, r *http.Request) {
		request := decodeSTS(t, r)
		requests <- request
		if expected[request.RoleARN] != request.PrincipalARN || request.Assertion != assertion || request.Region != "us-east-1" {
			t.Errorf("incorrect role, principal, assertion, or region for %s", request.RoleARN)
		}
		count := active.Add(1)
		defer active.Add(-1)
		if count >= 2 && maxActive.CompareAndSwap(0, count) {
			close(ready)
		}
		select {
		case <-ready:
		case <-time.After(10 * time.Second):
			t.Error("STS requests were not made concurrently")
			http.Error(w, "parallelism timeout", http.StatusGatewayTimeout)
			return
		}
		fmt.Fprint(w, credentialJSON)
	})
	cookies, outputDir := cookieFile(t), filepath.Join(t.TempDir(), "tokens")
	originalCookies, err := os.ReadFile(cookies)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cookies, 0444); err != nil {
		t.Fatal(err)
	}
	logs, err := execute(t.Context(), "auth", "login", "--cookies", cookies, "--output-dir", outputDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != len(expected) || maxActive.Load() < 2 {
		t.Fatalf("requests=%d; concurrency=%d", len(requests), maxActive.Load())
	}
	for range len(expected) {
		request := <-requests
		if _, err := os.Stat(request.AssertionFile); !errors.Is(err, os.ErrNotExist) {
			t.Error("temporary assertion was not removed")
		}
	}
	expectedFiles := map[string]string{roleA: tokenA, roleB: tokenB, secondRole: "openshift-ci-infra-123456789012-readonly.token"}
	for role, filename := range expectedFiles {
		path := filepath.Join(outputDir, filename)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var credentials auth.Credentials
		if err := json.Unmarshal(data, &credentials); err != nil || credentials.Version != 1 || credentials.AccessKeyID != "FAKE_ACCESS_KEY" || credentials.SecretAccessKey != "FAKE_SECRET_KEY" || credentials.SessionToken != "FAKE_SESSION_TOKEN" || credentials.Expiration.Year() != 2099 {
			t.Fatalf("incorrect saved credentials for %s: %v", role, err)
		}
		for _, path := range []string{path, filepath.Dir(path), outputDir} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			want := os.FileMode(0600)
			if info.IsDir() {
				want = 0700
			}
			if info.Mode().Perm() != want {
				t.Errorf("%s: mode %o, want %o", path, info.Mode().Perm(), want)
			}
		}
	}
	entries, err := os.ReadDir(outputDir)
	if err != nil || len(entries) != len(expected) {
		t.Fatalf("expected exactly %d files in output directory, got %d: %v", len(expected), len(entries), err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			t.Errorf("token path unexpectedly created a directory: %s", entry.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(outputDir, "888888888888-admin.token")); !errors.Is(err, os.ErrNotExist) {
		t.Error("requested credentials for an account not listed by AWS")
	}
	cookieData, err := os.ReadFile(cookies)
	if err != nil || string(cookieData) != string(originalCookies) {
		t.Fatal("login modified its input cookie file")
	}
	if info, err := os.Stat(cookies); err != nil || info.Mode().Perm() != 0444 {
		t.Fatal("login changed the input cookie file permissions")
	}
	for _, secret := range []string{assertion, "FAKE_RH_COOKIE", "FAKE_NEW_COOKIE", "FAKE_SECRET_KEY", "FAKE_SESSION_TOKEN"} {
		if strings.Contains(logs, secret) {
			t.Error("logs exposed authentication data")
		}
	}
	if !strings.Contains(logs, `"saved":3`) || !strings.Contains(logs, "openshift-ci-infra") {
		t.Fatalf("missing summary/account logs: %s", logs)
	}

	// Configure the actual login output: both single- and multi-role accounts
	// must retain the full account-role filename as their AWS profile name.
	home := t.TempDir()
	t.Setenv("HOME", home)
	if _, err := execute(t.Context(), "auth", "config", "--credentials-dir", outputDir); err != nil {
		t.Fatal(err)
	}
	config := loadINI(t, filepath.Join(home, ".aws", "config"))
	credentials := loadINI(t, filepath.Join(home, ".aws", "credentials"))
	for _, filename := range expectedFiles {
		profileName := strings.TrimSuffix(filename, ".token")
		checkINIValue(t, config, "profile "+profileName, "region", "us-east-1")
		checkINIValue(t, credentials, profileName, "aws_access_key_id", "FAKE_ACCESS_KEY")
		checkINIValue(t, credentials, profileName, "aws_secret_access_key", "FAKE_SECRET_KEY")
		checkINIValue(t, credentials, profileName, "aws_session_token", "FAKE_SESSION_TOKEN")
	}
}

func TestLoginPartialFailures(t *testing.T) {
	for _, tt := range []struct {
		name, response, wantError string
		status                    int
	}{
		{name: "denied", response: "An error occurred (AccessDenied) SECRET_DIAGNOSTIC", status: 403, wantError: "AccessDenied"},
		{name: "malformed JSON", response: "SECRET_INVALID_JSON", status: 200, wantError: "invalid credential JSON"},
		{name: "missing session token", response: `{"AccessKeyId":"key","SecretAccessKey":"secret","Expiration":"2099-01-01T00:00:00Z"}`, status: 200, wantError: "incomplete or expired"},
		{name: "expired", response: strings.ReplaceAll(credentialJSON, "2099", "2000"), status: 200, wantError: "incomplete or expired"},
		{name: "invalid expiration", response: strings.ReplaceAll(credentialJSON, "2099-01-01T00:00:00+00:00", "invalid"), status: 200, wantError: "invalid credential JSON"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertion := assertionFor(roleA+","+providerA, roleB+","+providerB)
			federation(t, assertion, accountHTML)
			requests := make(chan stsRequest, 2)
			mockAWS(t, func(w http.ResponseWriter, r *http.Request) {
				request := decodeSTS(t, r)
				requests <- request
				if request.RoleARN == roleA {
					w.WriteHeader(tt.status)
					fmt.Fprint(w, tt.response)
				} else {
					fmt.Fprint(w, credentialJSON)
				}
			})
			outputDir := t.TempDir()
			oldToken := filepath.Join(outputDir, tokenA)
			writeFile(t, oldToken, "old credentials")
			logs, err := execute(t.Context(), "auth", "login", "--cookies", cookieFile(t), "--output-dir", outputDir)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected %q, got %v", tt.wantError, err)
			}
			if len(requests) != 2 || !strings.Contains(logs, `"saved":1`) || !strings.Contains(logs, `"failed":1`) {
				t.Fatal("partial failure prevented other roles from completing")
			}
			for range 2 {
				request := <-requests
				if _, err := os.Stat(request.AssertionFile); !errors.Is(err, os.ErrNotExist) {
					t.Error("assertion was not cleaned up after failure")
				}
			}
			data, readErr := os.ReadFile(oldToken)
			if readErr != nil || string(data) != "old credentials" {
				t.Error("failed STS request overwrote an existing token")
			}
			if _, err := os.Stat(filepath.Join(outputDir, tokenB)); err != nil {
				t.Fatal("successful role token was not saved")
			}
			if strings.Contains(logs+err.Error(), "SECRET_") || strings.Contains(logs, assertion) {
				t.Fatal("error diagnostics leaked authentication data")
			}
		})
	}
}

func TestLoginDiscoveryFailures(t *testing.T) {
	validAssertion := assertionFor(roleA + "," + providerA)
	for _, tt := range []struct {
		name, launchBody, accounts, wantError string
		launchStatus, signinStatus            int
	}{
		{name: "expired cookies", launchStatus: 401, wantError: "unexpected HTTP status 401"},
		{name: "login form", launchBody: `<form><input type="password"></form>`, wantError: "refresh RH SSO cookies"},
		{name: "invalid assertion", launchBody: `<input name="SAMLResponse" value="invalid!">`, wantError: "invalid base64"},
		{name: "AWS HTTP error", signinStatus: 503, wantError: "unexpected HTTP status 503"},
		{name: "missing accounts", accounts: "<html>no roles</html>", wantError: "no accounts found"},
		{name: "unmatched account", accounts: `<div class="saml-account-name">Account: other (777777777777)</div>`, wantError: "no SAML roles for account"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mockAWS(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("STS called after discovery failure")
				http.Error(w, "unexpected", 500)
			})
			mockFederation(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Host == "auth.redhat.com" {
					if tt.launchStatus != 0 {
						w.WriteHeader(tt.launchStatus)
					}
					if tt.launchBody != "" {
						fmt.Fprint(w, tt.launchBody)
					} else {
						fmt.Fprintf(w, `<input name="SAMLResponse" value="%s">`, validAssertion)
					}
					return
				}
				if tt.signinStatus != 0 {
					w.WriteHeader(tt.signinStatus)
				}
				fmt.Fprint(w, tt.accounts)
			})
			_, err := execute(t.Context(), "auth", "login", "--cookies", cookieFile(t), "--output-dir", t.TempDir())
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected %q, got %v", tt.wantError, err)
			}
		})
	}
}

func TestCookieAndRegionOptions(t *testing.T) {
	for _, source := range []string{"default", "environment", "flag"} {
		t.Run(source, func(t *testing.T) {
			cookies := cookieFile(t)
			t.Setenv("COOKIES", "")
			args := []string{"auth", "login", "--output-dir", t.TempDir(), "--region", "eu-west-1"}
			switch source {
			case "default":
				t.Setenv("HOME", t.TempDir())
				data, err := os.ReadFile(cookies)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, filepath.Join(os.Getenv("HOME"), ".kube", "cookies.txt"), string(data))
			case "environment":
				t.Setenv("COOKIES", cookies)
			case "flag":
				t.Setenv("COOKIES", filepath.Join(t.TempDir(), "unused"))
				args = append(args, "--cookies", cookies)
			}
			federation(t, assertionFor(roleA+","+providerA), `<div class="saml-account-name">Account: openshift-ci-infra (123456789012)</div>`)
			mockAWS(t, func(w http.ResponseWriter, r *http.Request) {
				if request := decodeSTS(t, r); request.Region != "eu-west-1" {
					t.Errorf("region override not forwarded: %s", request.Region)
				}
				fmt.Fprint(w, credentialJSON)
			})
			if _, err := execute(t.Context(), args...); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCancellation(t *testing.T) {
	federation(t, assertionFor(roleA+","+providerA), `<div class="saml-account-name">Account: openshift-ci-infra (123456789012)</div>`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	mockAWS(t, func(w http.ResponseWriter, r *http.Request) {
		// Read the body so net/http can observe the disconnected subprocess.
		decodeSTS(t, r)
		cancel()
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("AWS subprocess did not terminate on cancellation")
		}
	})
	outputDir := t.TempDir()
	_, err := execute(ctx, "auth", "login", "--cookies", cookieFile(t), "--output-dir", outputDir)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(outputDir, tokenA)); !errors.Is(err, os.ErrNotExist) {
		t.Error("saved a token after cancellation")
	}
}

func TestCredentialWriteFailure(t *testing.T) {
	federation(t, assertionFor(roleA+","+providerA), `<div class="saml-account-name">Account: openshift-ci-infra (123456789012)</div>`)
	mockAWS(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, credentialJSON) })
	outputDir := filepath.Join(t.TempDir(), "not-a-directory")
	writeFile(t, outputDir, "existing file")
	_, err := execute(t.Context(), "auth", "login", "--cookies", cookieFile(t), "--output-dir", outputDir)
	if err == nil || !strings.Contains(err.Error(), "create parent directory") {
		t.Fatalf("expected write failure, got %v", err)
	}
}

func TestConflictingTokenFilenames(t *testing.T) {
	for _, tt := range []struct {
		name, otherRole, provider, accounts string
	}{
		{"same account and role names", "arn:aws:iam::999999999999:role/123456789012-admin", providerB,
			strings.ReplaceAll(accountHTML, "Account: 999999999999", "Account: openshift-ci-infra (999999999999)")},
		{"different role paths", "arn:aws:iam::123456789012:role/team/123456789012-admin", providerA, accountHTML},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assertion := assertionFor(roleA+","+providerA, tt.otherRole+","+tt.provider)
			federation(t, assertion, tt.accounts)
			mockAWS(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("requested credentials despite conflicting token filenames")
				fmt.Fprint(w, credentialJSON)
			})
			outputDir := t.TempDir()
			existing := filepath.Join(outputDir, tokenA)
			writeFile(t, existing, "old credentials")
			_, err := execute(t.Context(), "auth", "login", "--cookies", cookieFile(t), "--output-dir", outputDir)
			if err == nil || !strings.Contains(err.Error(), "token filename") || !strings.Contains(err.Error(), tokenA) {
				t.Fatalf("expected filename conflict, got %v", err)
			}
			data, err := os.ReadFile(existing)
			if err != nil || string(data) != "old credentials" {
				t.Fatal("filename conflict overwrote an existing token")
			}
		})
	}
}

func TestSameRoleNameAcrossAccounts(t *testing.T) {
	otherRole := "arn:aws:iam::999999999999:role/123456789012-admin"
	federation(t, assertionFor(roleA+","+providerA, otherRole+","+providerB), accountHTML)
	mockAWS(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, credentialJSON) })
	outputDir := t.TempDir()
	if _, err := execute(t.Context(), "auth", "login", "--cookies", cookieFile(t), "--output-dir", outputDir); err != nil {
		t.Fatal(err)
	}
	for _, filename := range []string{tokenA, "999999999999-123456789012-admin.token"} {
		if _, err := os.Stat(filepath.Join(outputDir, filename)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInvalidAccountTokenName(t *testing.T) {
	for _, accountName := range []string{"../outside", "nested/account", "bad[name]"} {
		t.Run(accountName, func(t *testing.T) {
			accounts := fmt.Sprintf(`<div class="saml-account-name">Account: %s (123456789012)</div>`, accountName)
			federation(t, assertionFor(roleA+","+providerA), accounts)
			mockAWS(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("requested credentials despite an invalid account-derived filename")
				fmt.Fprint(w, credentialJSON)
			})
			outputDir := t.TempDir()
			_, err := execute(t.Context(), "auth", "login", "--cookies", cookieFile(t), "--output-dir", outputDir)
			if err == nil || !strings.Contains(err.Error(), "invalid AWS profile name") {
				t.Fatalf("expected invalid filename error, got %v", err)
			}
			if entries, err := os.ReadDir(outputDir); err != nil || len(entries) != 0 {
				t.Fatal("wrote credentials for an invalid filename")
			}
		})
	}
}
