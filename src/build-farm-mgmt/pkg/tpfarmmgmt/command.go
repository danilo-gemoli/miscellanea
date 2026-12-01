// Package tpfarmmgmt defines the tp-farm-mgmt command-line application.
package tpfarmmgmt

import (
	"errors"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/kubeconfig"
)

// NewCommand returns the root command with all supported verbs registered.
// The logger must be non-nil; use zap.NewNop to disable event logging.
func NewCommand(logger *zap.Logger) *cobra.Command {
	root := &cobra.Command{
		Use:           "tp-farm-mgmt",
		Short:         "Manage test-platform build farms",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return errors.New("expected a command; use tp-farm-mgmt --help")
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	kubeconfigCommand := &cobra.Command{
		Use:   "kubeconfig",
		Short: "Manage test-platform kubeconfigs",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return errors.New("expected a kubeconfig subcommand; use tp-farm-mgmt kubeconfig --help")
		},
	}
	kubeconfigCommand.AddCommand(&cobra.Command{
		Use:   "generate KUBECONFIGS_OUTPUT_DIR",
		Short: "Generate unified and per-context kubeconfigs from stdin",
		Long: `Read CSV records from stdin: USER,SERVER,CONTEXT,NAMESPACE

Write test-platform-kubeconfig.yaml without a current-context, plus one
CONTEXT.yaml with its current-context set for each record. Both configs use
the same CONTEXT.token file. Token files are not created or modified and do not
need to exist during generation. Supply them separately before using the configs.`,
		Example: "  tp-farm-mgmt kubeconfig generate ~/.kube/testplatform < cluster-list",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			if args[0] == "" {
				return errors.New("output directory must not be empty")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return kubeconfig.Generate(cmd.InOrStdin(), args[0], logger)
		},
	})
	kubeconfigCommand.AddCommand(newTokenCommand(logger))
	root.AddCommand(kubeconfigCommand, newInfoCommand(logger), newCLICommand(logger))
	return root
}
