# rh-sso

Standalone CLI and reusable Go packages for Red Hat SSO authentication.

## Install and test
- From this directory, run `make install` to install the `rh-sso` executable.
- Run `make test` to test the module, or `go test -race ./...` to include race detection.

## Commands
- `rh-sso status` checks the saved session without prompting for credentials:
    - Exit `0`: authenticated.
    - Exit `1`: not authenticated.
    - Exit `2`: the check failed.
- `rh-sso login` starts a fresh session and prompts for `Kerberos ID` and `PIN + TOKEN`. The latter is hidden on terminals. Exit `0` on success or `2` on failure.
- Both commands accept `--cookies <FILE>`. The default is the `COOKIES` environment variable, falling back to `$HOME/.kube/cookies.txt`.
- Cookies use curl's Netscape format and are saved atomically with `0600` permissions. Important events and authentication status are logged to stdout as JSON.

```sh
rh-sso login
rh-sso status
rh-sso --cookies "$HOME/.kube/cookies.txt" status
```

## Reuse from Go
- `pkg/sso` exposes `New(cookieFile)`, `Client.IsAuthenticated(ctx)`, `Client.Authenticate(ctx, prompt)`, and `CredentialPrompt(input, output)`.
- Pass `os.Getenv("COOKIES")` to `New` to use the environment setting; an empty path selects the default cookie file.
- After authentication, `client.Session` is available for authenticated HTTP requests. `Session.Fork()` creates isolated browser sessions for concurrent OAuth flows while merging cookie updates into the shared file.
- `pkg/websession` provides HTTP requests, HTML parsing with JavaScript disabled, and synchronized cookie persistence.
- `pkg/fileutil` provides private, atomic credential-file writes.

## Integration with build-farm-mgmt
- Install `rh-sso` on `PATH` before running `tp-farm-mgmt kubeconfig token`.
- The farm tool invokes `rh-sso status --cookies <FILE>`, then `rh-sso login --cookies <FILE>` only when status exits with `1`.
- The programs exchange authentication state through the cookie file. Login inherits the farm tool's stdin, stdout, and stderr.
- `build-farm-mgmt` depends on the executable at runtime and builds independently of this Go module.

## Procedures

### RH SSO check authentication status
- Implemented by `sso.Client.IsAuthenticated` and exposed as `rh-sso status`.
- Performs the following steps:
    - GET `https://auth.redhat.com`, sending the saved cookies and following redirects. Read the response body to detect the login form.
    - HTTP `401` or a login form page means the user is not authenticated.
    - An unexpected HTTP status or transport error causes the check to fail.

### RH SSO perform authentication
- Implemented by `sso.Client.Authenticate` and exposed as `rh-sso login`.
- All HTTP requests follow redirects and save response cookies. Requests after the initial GET also send the saved cookies.
- Parse pages with JavaScript disabled so controls and links inside `noscript` are available.
- Performs the following steps:
    - Empty the cookies file to start a fresh session.
    - GET `https://auth.redhat.com` and expect HTTP `401`.
    - Submit the `CONTINUE` form:
        - Read the form `action` and the input `value` from the response page.
        - POST `continue=<VALUE>` to the form action using `application/x-www-form-urlencoded` and expect HTTP `200`.
    - Submit the login form:
        - Read the `action` and `enctype` from the `login-form` (or `login_form`) form and the `value` from the `submit` input.
        - Prompt for `Kerberos ID` and `PIN + TOKEN`, hiding the latter while it is typed.
        - POST `username=<KERBEROS_ID>&password=<PIN_AND_TOKEN>&submit=<SUBMIT_VALUE>` to the form action, using its `enctype` as the content type, and expect HTTP `200`.
        - If the response is still a login page, read its updated form and prompt for credentials again.
    - Read the `href` from `finishLoginLink`, GET that URL and expect HTTP `200` to complete the login.
    - If `finishLoginLink` is absent, check the RH SSO authentication status again: redirects may have already completed the login. Report an error if the session is still unauthenticated.
    - Stop with an error if any response has an unexpected HTTP status code.
