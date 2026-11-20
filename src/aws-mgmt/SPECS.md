# aws-mgmt

## General
- You are a senior, seasoned Golang SWE. You write idiomatic Golang code and follow the k8s community best practices.
- `aws-mgmt` is a CLI application written in Golang.
- `aws-mgmt` implements several verbs invoked in this way `aws-mgmt <VERB>`.

## Vocabulary
- `role_name`: split `role_arn` like `arn:aws:iam::072097020128:role/072097020128-admin` by `/` and take the last part
- `saml_account_name`: human-readable AWS account name contained in the HTML returned by `https://signin.aws.amazon.com/saml`
- `saml_account_id`: numeric AWS account id contained in the HTML returned by `https://signin.aws.amazon.com/saml`
- `profile_name`: `<saml_account_name>-<role_name>`. Always include both the account name and role name, even when an account has only one role.

## `auth` Verb

### `login` Verb
- Invoked by using the following command `aws-mgmt auth login --cookies=<COOKIES_FILE>`.
- Visit the RedHat AWS application page `https://auth.redhat.com/auth/realms/EmployeeIDP/protocol/saml/clients/itaws` with the cookies.
    - Its HTML contains the base64-encoded SAMLResponse that a browser would normally POST to AWS
- Extract the SAML assertion that is base64 encoded.
- Post the SAML assertion to `https://signin.aws.amazon.com/saml`.
    - Its HTML contains a list of the AWS accounts the user has access to.
- Extract the `saml_account_name` and `saml_account_id` for each account.
- Match each `saml_account_id` with all of its `role_arn` and `principal_arn` pairs in the initial SAML assertion.
- For each matched role, perform the following work in parallel:
    - Run `aws sts assume-role-with-saml` to get temporary credentials
    - Use these as input: SAML assertion, `role_arn`, `principal_arn`, `us-east-1` as default region
    - Store the credentials in a temporary dir `/tmp/aws-test-platform-creds/<saml_account_name>-<role_name>.token`.
- Create one token per role. An account with multiple roles produces multiple token files; do not select only one role for that account.
- If distinct matched roles produce the same `profile_name`, report the filename conflict before requesting credentials or overwriting token files.

### `config` verb
- Invoked by using the following command `aws-mgmt auth config --credentials-dir=<CREDENTIALS_DIR>`.
    - The credentials dir defaults to `/tmp/aws-test-platform-creds/`.
- For each `<saml_account_name>-<role_name>.token` file perform the following work in parallel:
    - Use `<saml_account_name>-<role_name>` as profile name, upsert the profile stanza in `$HOME/.aws/config`.
    - Extract `aws_access_key_id`, `aws_secret_access_key` and `aws_session_token` and upsert `$HOME/.aws/credentials`.
