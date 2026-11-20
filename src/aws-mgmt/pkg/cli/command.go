// Package cli defines the aws-mgmt command-line application.
package cli

import (
	"errors"
	"os"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/aws-mgmt/pkg/auth"
)

// NewCommand builds a command with JSON event logging supplied by the caller.
func NewCommand(logger *zap.Logger) *cobra.Command {
	root := &cobra.Command{
		Use: "aws-mgmt", Short: "Manage test-platform AWS access",
		SilenceUsage: true, SilenceErrors: true, Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return errors.New("expected a command; use aws-mgmt --help")
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	authCommand := &cobra.Command{
		Use: "auth", Short: "Authenticate to AWS with Red Hat SSO cookies", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return errors.New("expected an auth command; use aws-mgmt auth --help")
		},
	}
	var options auth.Options
	login := &cobra.Command{
		Use: "login", Short: "Save temporary credentials for all accessible AWS roles",
		Long: `Use saved RH SSO cookies to obtain a SAML assertion and discover AWS accounts.
Run AWS STS AssumeRoleWithSAML for each role in parallel and save private token
files containing credentials and their expiration. Requires aws on PATH.
Refresh expired RH cookies separately with rh-sso login.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return auth.Login(cmd.Context(), options, logger)
		},
	}
	login.Flags().StringVar(&options.Cookies, "cookies", os.Getenv("COOKIES"), "Cookies file (COOKIES or ~/.kube/cookies.txt)")
	login.Flags().StringVar(&options.Region, "region", auth.DefaultRegion, "AWS STS region")
	login.Flags().StringVar(&options.OutputDir, "output-dir", auth.DefaultOutputDir, "Directory for <saml_account_name>-<role_name>.token files")
	var credentialsDir string
	config := &cobra.Command{
		Use: "config", Short: "Upsert AWS CLI profiles from saved role tokens",
		Long: `Read <saml_account_name>-<role_name>.token files in parallel and upsert matching profiles in
$HOME/.aws/config and $HOME/.aws/credentials. Existing settings are preserved;
new profiles default to region us-east-1 and JSON output.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return auth.Configure(cmd.Context(), credentialsDir, logger)
		},
	}
	config.Flags().StringVar(&credentialsDir, "credentials-dir", auth.DefaultOutputDir, "Directory containing <saml_account_name>-<role_name>.token files")
	authCommand.AddCommand(login, config)
	root.AddCommand(authCommand)
	return root
}
