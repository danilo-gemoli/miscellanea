package tpfarmmgmt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/clusterinfo"
)

func newInfoCommand(logger *zap.Logger) *cobra.Command {
	var kubeconfigPath, outputPath string
	cmd := &cobra.Command{
		Use:   "info [--kubeconfig KUBECONFIG] [--output FILE]",
		Short: "Write cluster and cloud information for every kubeconfig context",
		Long: `Collect cluster information using oc cloudid (or kubectl cloudid when oc
is unavailable), with up to 8 contexts processed concurrently. Write YAML in
cluster-name order. Log context failures and continue without failing the command;
keep any metadata that was successfully discovered, including each kube stanza.

Read $HOME/.kube/testplatform/test-platform-kubeconfig.yaml by default.
Use --kubeconfig to select a different file; KUBECONFIG is not used.

For AWS, read AWS_CONFIG_FILE (default: ~/.aws/config) and match the account ID
against sso_account_id, role_arn, or a 12-digit account ID in the profile name.
When several profiles match, prefer an admin role, then a power-user role. Use
the configured role name when available, otherwise the profile name. A missing
match or a tie for strongest emits a warning and preserves existing CLI metadata.
GCP needs no local CLI configuration.

Without --output, write YAML to stdout, including warnings as YAML comments.
With --output, merge discovered fields into the existing file by cluster name,
preserving bash settings, unknown fields, and metadata that could not be refreshed.
New bash stanzas have empty oc-func, aws-func, and gcloud-func fields.
Keep clusters absent from the kubeconfig. Save updates atomically and log warnings
and completion to stdout. Malformed inputs, output errors, and cancellation are
still fatal.`,
		Example: "  tp-farm-mgmt info\n  tp-farm-mgmt info --kubeconfig other-config.yaml --output clusters.yaml",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := kubeconfigPath
			if !cmd.Flags().Changed("kubeconfig") {
				home, err := os.UserHomeDir()
				if err != nil {
					return fmt.Errorf("resolve default kubeconfig: %w", err)
				}
				path = filepath.Join(home, ".kube", "testplatform", "test-platform-kubeconfig.yaml")
			}
			if strings.TrimSpace(path) == "" {
				return errors.New("kubeconfig path must not be empty")
			}
			return clusterinfo.Generate(cmd.Context(), path, outputPath, cmd.OutOrStdout(), logger)
		},
	}
	cmd.Flags().StringVar(&kubeconfigPath, "kubeconfig", "", "Kubeconfig containing the contexts to inspect (default: $HOME/.kube/testplatform/test-platform-kubeconfig.yaml)")
	cmd.Flags().StringVar(&outputPath, "output", "", "Update this YAML file instead of writing to stdout")
	return cmd
}
