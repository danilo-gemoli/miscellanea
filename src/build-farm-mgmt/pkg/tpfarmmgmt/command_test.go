package tpfarmmgmt

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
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
		{[]string{"kubeconfig", "--help"}, "token"},
		{[]string{"kubeconfig", "token", "--help"}, "tp-farm-mgmt kubeconfig token KUBECONFIG_DIR"},
		{[]string{"kubeconfig", "token", "-h"}, "--from-sa"},
		{[]string{"help", "kubeconfig", "token"}, "NS/SERVICE_ACCOUNT@CLUSTER_NAME"},
		{[]string{"--help"}, "info"},
		{[]string{"info", "--help"}, "tp-farm-mgmt info [--kubeconfig KUBECONFIG] [--output FILE]"},
		{[]string{"info", "-h"}, "--output"},
		{[]string{"help", "info"}, "cloudid"},
		{[]string{"info", "--help"}, "$HOME/.kube/testplatform/test-platform-kubeconfig.yaml"},
		{[]string{"cli", "--help"}, "generate"},
		{[]string{"help", "cli", "generate"}, "tp-farm-mgmt cli generate --clusters-meta FILE"},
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
		{"token missing directory", []string{"kubeconfig", "token"}, "accepts 1 arg(s), received 0"},
		{"token empty directory", []string{"kubeconfig", "token", ""}, "kubeconfig directory must not be empty"},
		{"token extra argument", []string{"kubeconfig", "token", "dir", "extra"}, "accepts 1 arg(s), received 2"},
		{"token unknown flag", []string{"kubeconfig", "token", "--unknown"}, "unknown flag"},
		{"service account mode", []string{"kubeconfig", "token", "--from-sa=ci/builder@build01", "dir"}, "--from-sa is not implemented"},
		{"empty service account", []string{"kubeconfig", "token", "--from-sa=", "dir"}, "--from-sa is not implemented"},
		{"info empty kubeconfig", []string{"info", "--kubeconfig="}, "kubeconfig path must not be empty"},
		{"info whitespace kubeconfig", []string{"info", "--kubeconfig= "}, "kubeconfig path must not be empty"},
		{"info extra argument", []string{"info", "--kubeconfig=config", "extra"}, "unknown command"},
		{"info unknown flag", []string{"info", "--unknown"}, "unknown flag"},
		{"cli missing subcommand", []string{"cli"}, "expected a cli subcommand"},
		{"cli generate missing metadata", []string{"cli", "generate"}, `required flag(s) "clusters-meta" not set`},
		{"cli generate empty metadata", []string{"cli", "generate", "--clusters-meta="}, "--clusters-meta must name a file"},
		{"cli generate empty output", []string{"cli", "generate", "--clusters-meta=meta", "--output="}, "--output must name a file"},
		{"cli generate unsupported variant", []string{"cli", "generate", "--clusters-meta=meta", "--variant=zsh"}, "unsupported --variant"},
		{"cli generate positional arg", []string{"cli", "generate", "extra"}, "unknown command"},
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

func TestInfoWithoutHome(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("apiVersion: v1\nkind: Config\ncontexts: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", "")
	for _, tt := range []struct {
		name, wantError string
		args            []string
	}{
		{name: "default needs home", args: []string{"info"}, wantError: "resolve default kubeconfig"},
		{name: "explicit path needs no home", args: []string{"info", "--kubeconfig", path}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewCommand(zap.NewNop())
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			err := cmd.Execute()
			if tt.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected error containing %q, got %v", tt.wantError, err)
			}
		})
	}
}

func TestCLIGenerateWithoutSourceDirectory(t *testing.T) {
	dir := t.TempDir()
	meta := filepath.Join(dir, "clusters.yaml")
	if err := os.WriteFile(meta, []byte("clusters: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("src", "")
	for _, tt := range []struct {
		name, wantError string
		args            []string
	}{
		{name: "default needs src", wantError: "set src or pass --output"},
		{name: "explicit output needs no src", args: []string{"--output", filepath.Join(dir, "nested", "clusters.sh")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := NewCommand(zap.NewNop())
			cmd.SetArgs(append([]string{"cli", "generate", "--clusters-meta", meta}, tt.args...))
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			err := cmd.Execute()
			if tt.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(dir, "nested", "clusters.sh")); err != nil {
					t.Fatalf("missing generated output: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected %q, got %v", tt.wantError, err)
			}
		})
	}
}
