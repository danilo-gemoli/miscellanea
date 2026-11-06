package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/websession"
)

// SSOOptions configures the rh-sso subprocess and the cookie-file handoff.
type SSOOptions struct {
	CookieFile string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
}

// EnsureSSO invokes rh-sso from PATH. Only status exit 1 triggers login; other
// failures abort. The cookie file is loaded after the subprocesses complete.
func EnsureSSO(ctx context.Context, options SSOOptions) (*websession.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cookieFile := options.CookieFile
	if cookieFile == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("find home directory: %w", err)
		}
		cookieFile = filepath.Join(home, ".kube", "cookies.txt")
	}
	binary, err := exec.LookPath("rh-sso")
	if err != nil {
		return nil, fmt.Errorf("find rh-sso in PATH (install the rh-sso executable): %w", err)
	}
	run := func(verb string) error {
		cmd := exec.CommandContext(ctx, binary, verb, "--cookies", cookieFile)
		cmd.Stdout, cmd.Stderr = options.Stdout, options.Stderr
		if verb == "login" {
			// Passing a terminal file directly preserves hidden password input.
			// Status must not consume piped credentials intended for login.
			cmd.Stdin = options.Stdin
		}
		if err := cmd.Run(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		return nil
	}
	if err := run("status"); err != nil {
		var exitError *exec.ExitError
		if !errors.As(err, &exitError) || exitError.ExitCode() != 1 {
			return nil, fmt.Errorf("rh-sso status failed: %w", err)
		}
		if err := run("login"); err != nil {
			return nil, fmt.Errorf("rh-sso login failed: %w", err)
		}
	}
	session, err := websession.New(cookieFile)
	if err != nil {
		return nil, fmt.Errorf("load RH SSO cookies: %w", err)
	}
	return session, nil
}
