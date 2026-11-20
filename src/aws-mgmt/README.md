## Install and run

From this directory:

```sh
make install
rh-sso login --cookies "$HOME/.kube/cookies.txt"
aws-mgmt auth login --cookies "$HOME/.kube/cookies.txt"
aws-mgmt auth config
aws --profile openshift-ci-infra-123456789012-admin sts get-caller-identity
```

- Requires the AWS CLI (`aws`) on `PATH`. Existing AWS access keys are not needed.
- Builds independently. The interface with `rh-sso` is its curl-compatible Netscape cookie file, which `aws-mgmt` reads. Cookies received during login are held in memory for redirects and subsequent requests; the input file is read-only.
- `--cookies` defaults to `COOKIES`, then `$HOME/.kube/cookies.txt`. Refresh expired RH sessions with `rh-sso login` before retrying.
- `--region` defaults to `us-east-1`.
- `--output-dir` defaults to `/tmp/aws-test-platform-creds`.
- Retrieves credentials for **every role** belonging to the accounts listed by AWS, with up to four concurrent AWS CLI processes. Duplicate roles are requested once.
- Successful tokens are retained if other roles fail. Login exits nonzero on any failure and logs JSON events to stdout, including account names, role ARNs, output paths, and expiration times.

## Token files

Token files are written atomically with `0600` permissions. Newly created directories use `0700`. Each token contains `Version: 1`, `AccessKeyId`, `SecretAccessKey`, `SessionToken`, and the RFC 3339 `Expiration` timestamp.

Token filenames always include both the SAML account name and the last `/`-separated component of the role ARN: `<saml_account_name>-<role_name>.token`. For example, role `arn:aws:iam::123456789012:role/123456789012-admin` in account `openshift-ci-infra` is saved as:

```text
/tmp/aws-test-platform-creds/openshift-ci-infra-123456789012-admin.token
```

This rule also applies to single-role accounts. An account with multiple roles gets a separate token for every role. Accounts shown without a human-readable name use the account ID. Role paths are omitted; if different discovered roles produce the same combined filename, login reports the conflict before requesting credentials.

An AWS CLI profile can consume a token directly via `credential_process`:

```ini
[profile openshift-ci-infra-123456789012-admin]
region = us-east-1
credential_process = cat /tmp/aws-test-platform-creds/openshift-ci-infra-123456789012-admin.token
```

Rerun `aws-mgmt auth login` to replace expired STS credentials. STS credentials have no refresh token.

## Configure AWS CLI profiles

```sh
aws-mgmt auth config --credentials-dir /tmp/aws-test-platform-creds
```

- `--credentials-dir` defaults to `/tmp/aws-test-platform-creds`. Reads the directory's `<saml_account_name>-<role_name>.token` files in parallel; the full filename without `.token` becomes the AWS CLI profile name.
- Upserts `[profile <saml_account_name>-<role_name>]` in `$HOME/.aws/config`, adding `region = us-east-1` and `output = json` when absent. Existing regions, output preferences, nested settings, and unrelated profiles are preserved. The `default` profile uses `[default]`.
- Upserts `[<saml_account_name>-<role_name>]` in `$HOME/.aws/credentials` with `aws_access_key_id`, `aws_secret_access_key`, and `aws_session_token` from the token JSON.
- Merges all successful profiles before writing each shared file once. Files are replaced atomically with `0600` permissions; a newly created `.aws` directory uses `0700`.
- Invalid tokens are reported without their contents, while valid tokens are configured. An invalid existing AWS configuration file causes the command to fail before writing either file. An empty token directory is a no-op.
- After refreshing tokens, rerun `aws-mgmt auth config` to update the stored credentials. This command uses `$HOME/.aws` directly and does not require the AWS CLI executable.

## Verification

```sh
make test
make test-integration
go test -race ./...
go vet ./...
```

Tests use synthetic SAML responses, local HTTP servers, and a fake AWS CLI. They exercise cookie reuse, role/account parsing, parallel requests, partial failures, cancellation, token permissions, profile upserts, preservation of existing AWS settings, and CLI behavior without live AWS access.
