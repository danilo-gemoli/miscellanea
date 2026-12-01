// Package cli defines the standalone rh-sso command-line application.
package cli

import (
	"errors"
	"os"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/rh-sso/pkg/sso"
)

// ErrNotAuthenticated distinguishes an unauthenticated status from a failed check.
var ErrNotAuthenticated = errors.New("not authenticated with RH SSO")

// NewCommand returns the standalone SSO commands. The logger must be non-nil.
func NewCommand(logger *zap.Logger) *cobra.Command {
	var cookieFile string
	root := &cobra.Command{
		Use:           "rh-sso",
		Short:         "Check and establish Red Hat SSO sessions",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return errors.New("expected a command; use rh-sso --help")
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&cookieFile, "cookies", os.Getenv("COOKIES"), "Cookies file (COOKIES or ~/.kube/cookies.txt)")
	root.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Check whether the saved RH SSO session is authenticated",
		Long: `Follow redirects from https://rover.redhat.com/apps and check for a login form.
Exit 0 if authenticated, 1 if not authenticated, and 2 if the check fails.
The check does not prompt for credentials. Status is logged to stdout.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := sso.New(cookieFile)
			if err != nil {
				return err
			}
			authenticated, err := client.IsAuthenticated(cmd.Context())
			if err != nil {
				return err
			}
			logger.Info("RH SSO authentication status", zap.Bool("authenticated", authenticated))
			if !authenticated {
				return ErrNotAuthenticated
			}
			return nil
		},
	})
	root.AddCommand(&cobra.Command{
		Use:   "login",
		Short: "Authenticate with a Kerberos ID and PIN + TOKEN",
		Long: `Start a fresh RH SSO session, prompting for a Kerberos ID and PIN + TOKEN.
PIN + TOKEN is hidden on terminals. Retry when the login form is returned,
complete the login redirects, and save curl-compatible cookies.
Exit 0 on success and 2 on failure. Important events are logged to stdout.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := sso.New(cookieFile)
			if err != nil {
				return err
			}
			logger.Info("authenticating with RH SSO")
			if err := client.Authenticate(cmd.Context(), sso.CredentialPrompt(cmd.InOrStdin(), cmd.OutOrStdout())); err != nil {
				return err
			}
			logger.Info("RH SSO authentication completed")
			return nil
		},
	})
	return root
}
