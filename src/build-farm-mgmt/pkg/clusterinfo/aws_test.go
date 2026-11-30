package clusterinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAWSProfiles(t *testing.T) {
	const account = "012345670123"
	for _, tt := range []struct {
		name, config, want, wantError string
	}{
		{
			name:   "account in profile name",
			config: "[profile openshift-ci-infra-" + account + "-admin]\nregion = us-east-1\n",
			want:   "openshift-ci-infra-" + account + "-admin",
		},
		{name: "sso", config: "[profile team]\nsso_account_id = " + account, want: "team"},
		{name: "role arn", config: "[profile role]\nrole_arn = arn:aws:iam::" + account + ":role/admin", want: "role"},
		{name: "other partition", config: "[profile gov]\nrole_arn = arn:aws-us-gov:iam::" + account + ":role/admin", want: "gov"},
		{name: "default", config: "[default]\nsso_account_id = " + account, want: "default"},
		{
			name: "comments nested settings and non-profile sections",
			config: `# comment
[sso-session ignored-012345670123]
sso_region = us-east-1
[profile team.child]
SSO_ACCOUNT_ID = 012345670123
s3 =
    addressing_style = path
credential_process = helper --literal '#keep;this'
`,
			want: "team.child",
		},
		{name: "explicit account overrides name", config: "[profile team-" + account + "]\nsso_account_id = 999999999999", wantError: "no AWS CLI profile"},
		{name: "no dotted inheritance", config: "[profile parent]\nsso_account_id = " + account + "\n[profile parent.child]\nregion = us-east-1", want: "parent"},
		{name: "account must be complete", config: "[profile team-1" + account + "-admin]\nregion = us-east-1", wantError: "no AWS CLI profile"},
		{name: "unrelated", config: "[profile unrelated]\nregion = us-east-1", wantError: "no AWS CLI profile"},
		{name: "invalid role", config: "[profile team-" + account + "]\nrole_arn = not-an-arn", wantError: "no AWS CLI profile"},
		{name: "ambiguous", config: "[profile zeta]\nsso_account_id = " + account + "\n[profile alpha]\nsso_account_id = " + account, wantError: "alpha, zeta"},
		{
			name: "prefer configured SSO role over profile name",
			config: `[profile team-admin]
sso_account_id = 012345670123
sso_role_name = ReadOnlyAccess
[profile team-power]
sso_account_id = 012345670123
sso_role_name = PowerUserAccess`,
			want: "team-power",
		},
		{
			name: "rank IAM role by basename",
			config: `[profile first]
role_arn = arn:aws:iam::012345670123:role/admin/readonly
[profile second]
role_arn = arn:aws:iam::012345670123:role/team/AdministratorAccess`,
			want: "second",
		},
		{
			name: "only role suffix of a farm profile identifies privilege",
			config: `[profile ci-admin-team-012345670123-readonly]
[profile ci-012345670123-poweruser]
[profile ci-012345670123-nonadmin]`,
			want: "ci-012345670123-poweruser",
		},
		{
			name: "equal strongest roles are ambiguous",
			config: `[profile z-012345670123-admin]
[profile a-012345670123-admin]
[profile b-012345670123-poweruser]`,
			wantError: "a-012345670123-admin, z-012345670123-admin",
		},
		{name: "malformed", config: "[profile broken\nSECRET_MUST_NOT_LEAK", wantError: "invalid INI configuration"},
		{name: "unsectioned", config: "aws_secret_access_key = SECRET_MUST_NOT_LEAK", wantError: "invalid INI configuration"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "aws config")
			if err := os.WriteFile(path, []byte(tt.config), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("AWS_CONFIG_FILE", path)
			var profiles awsProfiles
			got, err := profiles.find(account)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) || strings.Contains(err.Error(), "SECRET_MUST_NOT_LEAK") {
					t.Fatalf("expected error containing %q, got %v", tt.wantError, err)
				}
				return
			}
			if err != nil || got != (AWSCLI{Config: path, Profile: tt.want}) {
				t.Fatalf("find() = %#v, %v; want profile %q", got, err, tt.want)
			}
			// Once loaded, other workers must use the same immutable snapshot.
			if err := os.WriteFile(path, []byte("broken ["), 0600); err != nil {
				t.Fatal(err)
			}
			if again, err := profiles.find(account); err != nil || again != got {
				t.Fatalf("cached find() = %#v, %v; want %#v", again, err, got)
			}
		})
	}
}

func TestAWSConfigDefaultAndMissing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AWS_CONFIG_FILE", "")
	path := filepath.Join(home, ".aws", "config")
	var missing awsProfiles
	if _, err := missing.find("320297955214"); err == nil || !strings.Contains(err.Error(), "read AWS config") {
		t.Fatalf("expected a missing config error, got %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[profile team-320297955214-admin]\nregion = us-east-1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var profiles awsProfiles
	if got, err := profiles.find("320297955214"); err != nil || got.Config != path || got.Profile != "team-320297955214-admin" {
		t.Fatalf("default config lookup = %#v, %v", got, err)
	}
}
