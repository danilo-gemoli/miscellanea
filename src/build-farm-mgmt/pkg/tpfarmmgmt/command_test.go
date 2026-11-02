package tpfarmmgmt

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestCommandHelp(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--help"}, "kubeconfig"},
		{[]string{"-h"}, "kubeconfig"},
		{[]string{"help"}, "kubeconfig"},
		{[]string{"kubeconfig", "--help"}, "generate"},
		{[]string{"kubeconfig", "-h"}, "generate"},
		{[]string{"help", "kubeconfig"}, "generate"},
		{[]string{"kubeconfig", "generate", "--help"}, "tp-farm-mgmt kubeconfig generate KUBECONFIGS_OUTPUT_DIR"},
		{[]string{"kubeconfig", "generate", "-h"}, "tp-farm-mgmt kubeconfig generate KUBECONFIGS_OUTPUT_DIR"},
		{[]string{"help", "kubeconfig", "generate"}, "tp-farm-mgmt kubeconfig generate KUBECONFIGS_OUTPUT_DIR"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var output bytes.Buffer
			cmd := NewCommand(zap.NewNop())
			cmd.SetArgs(tt.args)
			cmd.SetOut(&output)
			if err := cmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.String(), "Usage:") || !strings.Contains(output.String(), tt.want) {
				t.Fatalf("expected usage, got %q", output.String())
			}
		})
	}
}

func TestCommandInvalidArguments(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"no command", []string{}, "expected a command"},
		{"unknown command", []string{"login"}, "unknown command"},
		{"top-level generate", []string{"generate", "out"}, "unknown command"},
		{"missing subcommand", []string{"kubeconfig"}, "expected a kubeconfig subcommand"},
		{"legacy invocation", []string{"kubeconfig", "out"}, "unknown command"},
		{"missing directory", []string{"kubeconfig", "generate"}, "accepts 1 arg(s), received 0"},
		{"empty directory", []string{"kubeconfig", "generate", ""}, "output directory must not be empty"},
		{"extra argument", []string{"kubeconfig", "generate", "out", "extra"}, "accepts 1 arg(s), received 2"},
		{"unknown parent flag", []string{"kubeconfig", "--unknown"}, "unknown flag"},
		{"unknown generate flag", []string{"kubeconfig", "generate", "--unknown"}, "unknown flag"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewCommand(zap.NewNop())
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
		})
	}
}
