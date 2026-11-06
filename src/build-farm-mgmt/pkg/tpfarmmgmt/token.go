package tpfarmmgmt

import (
	"errors"
	"os"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/auth"
	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/kubeconfig"
)

func newTokenCommand(logger *zap.Logger) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "token KUBECONFIG_DIR",
		Short: "Refresh user tokens using RH SSO and the cluster UI",
		Long: `Authenticate with RH SSO, then refresh missing or expired user tokens for
each unique context in the kubeconfigs in KUBECONFIG_DIR, with up to 8 contexts
processed concurrently after SSO authentication. All context jobs finish before
any failures are reported together.

Read .yaml, .yml, .json, and extensionless files directly in the directory.
Deduplicate contexts by name (the first file in alphabetical order wins).
Token files and subdirectories are ignored. Each user must define tokenFile;
relative paths are resolved against the kubeconfig containing them.

Requires the rh-sso executable on PATH. Run rh-sso status, then rh-sso login
if unauthenticated, passing COOKIES (default: ~/.kube/cookies.txt) to both.
The login subprocess prompts for Kerberos ID and PIN + TOKEN. Check existing
tokens against the OpenShift user API and skip valid tokens. Derive OAuth URLs
from api.<cluster>:6443 as oauth-openshift.apps.<cluster>. Save new tokens to
tokenFile with owner-only permissions. Important events are logged to stdout.

The --from-sa mode is not implemented yet.`,
		Example: "  tp-farm-mgmt kubeconfig token ~/.kube/testplatform",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			if args[0] == "" {
				return errors.New("kubeconfig directory must not be empty")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("from-sa") {
				return errors.New("--from-sa is not implemented yet")
			}
			return kubeconfig.RefreshTokens(cmd.Context(), args[0], auth.SSOOptions{
				CookieFile: os.Getenv("COOKIES"),
				Stdin:      cmd.InOrStdin(), Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr(),
			}, logger)
		},
	}
	cmd.Flags().String("from-sa", "", "Use NS/SERVICE_ACCOUNT@CLUSTER_NAME (not implemented yet)")
	return cmd
}
