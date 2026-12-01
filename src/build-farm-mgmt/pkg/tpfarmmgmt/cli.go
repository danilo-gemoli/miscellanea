package tpfarmmgmt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/clustercli"
)

const bashOutput = "github.com/danilo-gemoli/miscellanea/config/bash/.bashrc.d/600-tp-clusters.generated.sh"

func newCLICommand(logger *zap.Logger) *cobra.Command {
	cli := &cobra.Command{
		Use: "cli", Short: "Manage shell functions for build-farm clusters", Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return errors.New("expected a cli subcommand; use tp-farm-mgmt cli --help")
		},
	}
	var meta, output, variant string
	generate := &cobra.Command{
		Use:   "generate --clusters-meta FILE [--output FILE] [--variant bash]",
		Short: "Generate exported Bash functions from cluster metadata",
		Long: `Read the YAML written by info. For each configured bash.oc-func,
bash.aws-func, or bash.gcloud-func, generate an exported function that forwards
its arguments to the corresponding command. Source the generated file to load
the functions.

The oc wrapper appends --kubeconfig and --context after all forwarded arguments.
The aws wrapper supplies --profile before the forwarded arguments and sets
AWS_CONFIG_FILE when the metadata specifies a CLI config file.
The gcloud wrapper sets CLOUDSDK_CORE_ACCOUNT to dgemoli@redhat.com and
CLOUDSDK_CORE_PROJECT to the cluster's cloud.gcp.project-id for that invocation.

Only the bash variant is supported. Empty function names are skipped; missing
kubeconfig/context, AWS profile, or GCP project ID skips that wrapper with a warning.
Function names must be unique and cannot be Bash keywords, command, or export.
The output is replaced atomically after validating all functions.

Without --output, resolve the default path using the src environment variable.
If src is unset, provide --output explicitly. No credentials are needed.`,
		Example: "  tp-farm-mgmt cli generate --clusters-meta clusters.yaml --output clusters.sh",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(meta) == "" {
				return errors.New("--clusters-meta must name a file")
			}
			if variant != "bash" {
				return fmt.Errorf("unsupported --variant %q (supported: bash)", variant)
			}
			path := output
			if !cmd.Flags().Changed("output") {
				src := os.Getenv("src")
				if src == "" {
					return errors.New("set src or pass --output to select the generated file")
				}
				path = filepath.Join(src, bashOutput)
			}
			if strings.TrimSpace(path) == "" {
				return errors.New("--output must name a file")
			}
			return clustercli.GenerateBash(meta, path, logger)
		},
	}
	generate.Flags().StringVar(&meta, "clusters-meta", "", "Cluster information file written by info (required)")
	_ = generate.MarkFlagRequired("clusters-meta")
	generate.Flags().StringVar(&output, "output", "", "Generated script path (default: ${src}/"+bashOutput+")")
	generate.Flags().StringVar(&variant, "variant", "bash", "Shell variant to generate")
	cli.AddCommand(generate)
	return cli
}
