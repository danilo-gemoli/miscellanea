# rh-sso
Standalone CLI to log into the Red Hat SSO

Args:
- `--cookies`: file path where the cookies are stored.

## `status` Verb
Check authentication status

### Procedure
- Implemented by `sso.Client.IsAuthenticated` and exposed as `rh-sso status`.
- Performs the following steps:
    - GET `https://rover.redhat.com/apps`, sending the saved cookies and following redirects. Read the response body to detect the login form.
    - HTTP `401` or a login form page means the user is not authenticated.
    - An unexpected HTTP status or transport error causes the check to fail.

## `login` Verb 
Perform authentication

### Procedure
- Implemented by `sso.Client.Authenticate` and exposed as `rh-sso login`.
- All HTTP requests follow redirects and save response cookies. Requests after the initial GET also send the saved cookies.
- Parse pages with JavaScript disabled so controls and links inside `noscript` are available.
- Performs the following steps:
    - Empty the cookies file to start a fresh session.
    - GET `https://rover.redhat.com/apps` and expect HTTP `401`.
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
