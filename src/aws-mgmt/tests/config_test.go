package tests

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/ini.v1"
)

func loadINI(t *testing.T, path string) *ini.File {
	t.Helper()
	file, err := ini.LoadSources(ini.LoadOptions{AllowNestedValues: true, IgnoreInlineComment: true, PreserveSurroundedQuote: true}, path)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func checkINIValue(t *testing.T, file *ini.File, section, key, want string) {
	t.Helper()
	gotSection, err := file.GetSection(section)
	if err != nil {
		t.Fatal(err)
	}
	// KeysHash inspects only this section, without INI's dotted-name inheritance.
	if got := gotSection.KeysHash()[key]; got != want {
		t.Errorf("[%s] %s = %q, want %q", section, key, got, want)
	}
}

func TestConfigCreatesProfiles(t *testing.T) {
	home, tokens := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	// The spec targets HOME/.aws regardless of AWS CLI path overrides.
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "unused-config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(t.TempDir(), "unused-credentials"))
	var names []string
	for i := range 12 {
		name := fmt.Sprintf("ci-infra-%012d-admin", i)
		names = append(names, name)
		data := strings.ReplaceAll(credentialJSON, "FAKE_ACCESS_KEY", fmt.Sprintf("FAKE_ACCESS_KEY_%d", i))
		writeFile(t, filepath.Join(tokens, name+".token"), data)
	}
	writeFile(t, filepath.Join(tokens, "ignored.txt"), "not JSON")
	writeFile(t, filepath.Join(tokens, "subdirectory", "ignored.token"), "not JSON")
	logs, err := execute(t.Context(), "auth", "config", "--credentials-dir", tokens)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(home, ".aws", "config")
	credentialsPath := filepath.Join(home, ".aws", "credentials")
	config, credentials := loadINI(t, configPath), loadINI(t, credentialsPath)
	for i, name := range names {
		checkINIValue(t, config, "profile "+name, "region", "us-east-1")
		checkINIValue(t, config, "profile "+name, "output", "json")
		checkINIValue(t, credentials, name, "aws_access_key_id", fmt.Sprintf("FAKE_ACCESS_KEY_%d", i))
		checkINIValue(t, credentials, name, "aws_secret_access_key", "FAKE_SECRET_KEY")
		checkINIValue(t, credentials, name, "aws_session_token", "FAKE_SESSION_TOKEN")
	}
	for _, path := range []string{configPath, credentialsPath} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("incorrect permissions for %s: %v", path, err)
		}
	}
	if info, err := os.Stat(filepath.Join(home, ".aws")); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("incorrect .aws directory permissions: %v", err)
	}
	for _, path := range []string{os.Getenv("AWS_CONFIG_FILE"), os.Getenv("AWS_SHARED_CREDENTIALS_FILE")} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("wrote outside HOME/.aws")
		}
	}
	if !strings.Contains(logs, `"configured":12`) || strings.Contains(logs, "FAKE_") {
		t.Fatal("incorrect configuration logging")
	}
}

func TestConfigUpsertsAndPreservesSettings(t *testing.T) {
	home, tokens := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	configPath := filepath.Join(home, ".aws", "config")
	credentialsPath := filepath.Join(home, ".aws", "credentials")
	writeFile(t, configPath, `# existing config
[default]
region = eu-central-1
output = text

[profile team]
region = eu-west-1
output = yaml
cli_pager = less
s3 =
    addressing_style = path
    max_concurrent_requests = 20

[profile unrelated]
region = ap-south-1
credential_process = helper --literal '#keep;this'

[sso-session example]
sso_start_url = https://example.awsapps.com/start
sso_region = eu-west-1
`)
	writeFile(t, credentialsPath, `# existing credentials
[default]
aws_access_key_id = OLD_DEFAULT_KEY

[team]
aws_access_key_id = OLD_KEY
aws_secret_access_key = OLD_SECRET
aws_session_token = OLD_TOKEN
custom = keep

[unrelated]
aws_access_key_id = KEEP_KEY
aws_secret_access_key = KEEP_SECRET
`)
	for _, name := range []string{"team", "team.child", "default"} {
		writeFile(t, filepath.Join(tokens, name+".token"), strings.ReplaceAll(credentialJSON, "FAKE_ACCESS_KEY", "KEY_"+name))
	}
	if _, err := execute(t.Context(), "auth", "config", "--credentials-dir", tokens); err != nil {
		t.Fatal(err)
	}
	config, credentials := loadINI(t, configPath), loadINI(t, credentialsPath)
	checkINIValue(t, config, "default", "region", "eu-central-1")
	checkINIValue(t, config, "default", "output", "text")
	checkINIValue(t, config, "profile team", "region", "eu-west-1")
	checkINIValue(t, config, "profile team", "output", "yaml")
	checkINIValue(t, config, "profile team", "cli_pager", "less")
	checkINIValue(t, config, "profile team.child", "region", "us-east-1")
	checkINIValue(t, config, "profile unrelated", "credential_process", "helper --literal '#keep;this'")
	checkINIValue(t, config, "sso-session example", "sso_region", "eu-west-1")
	if values := config.Section("profile team").Key("s3").NestedValues(); strings.Join(values, ",") != "addressing_style = path,max_concurrent_requests = 20" {
		t.Fatalf("nested AWS settings were changed: %v", values)
	}
	for _, name := range []string{"team", "team.child", "default"} {
		checkINIValue(t, credentials, name, "aws_access_key_id", "KEY_"+name)
		checkINIValue(t, credentials, name, "aws_secret_access_key", "FAKE_SECRET_KEY")
		checkINIValue(t, credentials, name, "aws_session_token", "FAKE_SESSION_TOKEN")
	}
	checkINIValue(t, credentials, "team", "custom", "keep")
	checkINIValue(t, credentials, "unrelated", "aws_access_key_id", "KEEP_KEY")
	checkINIValue(t, credentials, "unrelated", "aws_secret_access_key", "KEEP_SECRET")
	if config.HasSection("profile default") {
		t.Error("default profile should use [default]")
	}
	beforeConfig, _ := os.ReadFile(configPath)
	beforeCredentials, _ := os.ReadFile(credentialsPath)
	if _, err := execute(t.Context(), "auth", "config", "--credentials-dir", tokens); err != nil {
		t.Fatal(err)
	}
	afterConfig, _ := os.ReadFile(configPath)
	afterCredentials, _ := os.ReadFile(credentialsPath)
	if string(beforeConfig) != string(afterConfig) || string(beforeCredentials) != string(afterCredentials) {
		t.Error("repeating config changed or duplicated existing profile entries")
	}
	if !strings.Contains(string(afterConfig), "# existing config") || !strings.Contains(string(afterCredentials), "# existing credentials") {
		t.Error("lost existing comments")
	}
}

func TestConfigBadTokens(t *testing.T) {
	for _, tt := range []struct {
		name, filename, data, want string
	}{
		{"malformed JSON", "bad.token", "SECRET_MALFORMED", "invalid credential JSON"},
		{"missing secret", "bad.token", `{"AccessKeyId":"key","SessionToken":"token"}`, "missing or invalid AWS credentials"},
		{"null JSON", "bad.token", "null", "missing or invalid AWS credentials"},
		{"invalid profile", "bad[name].token", credentialJSON, "invalid or reserved AWS profile"},
		{"empty profile", ".token", credentialJSON, "invalid or reserved AWS profile"},
		{"reserved profile", "DEFAULT.token", credentialJSON, "invalid or reserved AWS profile"},
		{"multiline secret", "bad.token", strings.ReplaceAll(credentialJSON, "FAKE_SECRET_KEY", `SECRET_INJECTION\n[other]`), "missing or invalid AWS credentials"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home, tokens := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			writeFile(t, filepath.Join(tokens, "good.token"), credentialJSON)
			writeFile(t, filepath.Join(tokens, tt.filename), tt.data)
			credentialsPath := filepath.Join(home, ".aws", "credentials")
			writeFile(t, credentialsPath, "[bad]\naws_access_key_id = OLD_KEY\n")
			logs, err := execute(t.Context(), "auth", "config", "--credentials-dir", tokens)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected %q, got %v", tt.want, err)
			}
			if strings.Contains(logs+err.Error(), "SECRET_") || strings.Contains(logs, "FAKE_") {
				t.Error("error exposed credential contents")
			}
			credentials := loadINI(t, credentialsPath)
			checkINIValue(t, credentials, "bad", "aws_access_key_id", "OLD_KEY")
			checkINIValue(t, credentials, "good", "aws_access_key_id", "FAKE_ACCESS_KEY")
		})
	}
}

func TestConfigRejectsMalformedExistingFiles(t *testing.T) {
	for _, filename := range []string{"config", "credentials"} {
		t.Run(filename, func(t *testing.T) {
			home, tokens := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			writeFile(t, filepath.Join(tokens, "good.token"), credentialJSON)
			configPath, credentialsPath := filepath.Join(home, ".aws", "config"), filepath.Join(home, ".aws", "credentials")
			writeFile(t, configPath, "[profile existing]\nregion = eu-west-1\n")
			writeFile(t, credentialsPath, "[existing]\naws_access_key_id = OLD_KEY\n")
			writeFile(t, filepath.Join(home, ".aws", filename), "[SECRET_INVALID_SECTION\n")
			beforeConfig, _ := os.ReadFile(configPath)
			beforeCredentials, _ := os.ReadFile(credentialsPath)
			logs, err := execute(t.Context(), "auth", "config", "--credentials-dir", tokens)
			if err == nil || !strings.Contains(err.Error(), "invalid AWS INI") {
				t.Fatalf("expected INI parse failure, got %v", err)
			}
			if strings.Contains(logs+err.Error(), "SECRET_INVALID_SECTION") {
				t.Error("INI parse error exposed file contents")
			}
			afterConfig, _ := os.ReadFile(configPath)
			afterCredentials, _ := os.ReadFile(credentialsPath)
			if string(beforeConfig) != string(afterConfig) || string(beforeCredentials) != string(afterCredentials) {
				t.Error("parse failure modified existing AWS files")
			}
		})
	}
}

func TestConfigEmptyMissingAndCanceled(t *testing.T) {
	for _, mode := range []string{"empty", "missing", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			home, tokens := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			ctx := t.Context()
			switch mode {
			case "missing":
				tokens = filepath.Join(tokens, "missing")
			case "canceled":
				writeFile(t, filepath.Join(tokens, "good.token"), credentialJSON)
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			_, err := execute(ctx, "auth", "config", "--credentials-dir", tokens)
			if mode == "empty" && err != nil || mode == "missing" && !errors.Is(err, os.ErrNotExist) || mode == "canceled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("unexpected result for %s: %v", mode, err)
			}
			if _, err := os.Stat(filepath.Join(home, ".aws")); !errors.Is(err, os.ErrNotExist) {
				t.Error("created AWS files without any profiles to configure")
			}
		})
	}
}
