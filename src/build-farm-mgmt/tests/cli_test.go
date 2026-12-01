package tests

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var binary string
var ssoStubDir string
var cloudIDStub string

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "tp-farm-mgmt-tests-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	binary = filepath.Join(dir, "tp-farm-mgmt")
	build := exec.Command("go", "build", "-o", binary, "../cmd/tp-farm-mgmt")
	if output, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build CLI: %v\n%s", err, output)
		return 1
	}
	ssoStubDir = filepath.Join(dir, "sso-bin")
	if err := os.Mkdir(ssoStubDir, 0700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	build = exec.Command("go", "build", "-o", filepath.Join(ssoStubDir, "rh-sso"), "./testdata/rh-sso")
	if output, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build rh-sso test executable: %v\n%s", err, output)
		return 1
	}
	cloudIDStub = filepath.Join(dir, "cloudid-cli")
	build = exec.Command("go", "build", "-o", cloudIDStub, "./testdata/cloudid")
	if output, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build cloudid test executable: %v\n%s", err, output)
		return 1
	}
	return m.Run()
}

type cliResult struct {
	stdout   string
	stderr   string
	exitCode int
}

func runCLI(t *testing.T, input string, args ...string) cliResult {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), binary, args...)
	cmd.Stdin = strings.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	exitCode := 0
	if err := cmd.Run(); err != nil {
		var exitError *exec.ExitError
		if !errors.As(err, &exitError) {
			t.Fatalf("execute CLI: %v", err)
		}
		exitCode = exitError.ExitCode()
	}
	return cliResult{stdout: stdout.String(), stderr: stderr.String(), exitCode: exitCode}
}

func generate(t *testing.T, input, dir string) error {
	t.Helper()
	result := runCLI(t, input, "kubeconfig", "generate", dir)
	if result.exitCode != 0 {
		return fmt.Errorf("exit status %d\nstdout: %s\nstderr: %s", result.exitCode, result.stdout, result.stderr)
	}
	return nil
}

type logEntry struct {
	Level     string `json:"level"`
	Message   string `json:"msg"`
	Error     string `json:"error"`
	Contexts  int    `json:"contexts"`
	OutputDir string `json:"output_dir"`
	Path      string `json:"path"`
}

func readLogs(t *testing.T, output string) []logEntry {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(output))
	var entries []logEntry
	for {
		var entry logEntry
		if err := decoder.Decode(&entry); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("stdout is not structured JSON logging: %v\n%s", err, output)
		}
		if entry.Level == "" || entry.Message == "" {
			t.Fatalf("incomplete log entry: %#v", entry)
		}
		entries = append(entries, entry)
	}
	return entries
}

func TestCLIHelp(t *testing.T) {
	for _, args := range [][]string{
		{"--help"}, {"-h"}, {"help"},
		{"kubeconfig", "--help"}, {"help", "kubeconfig"},
		{"kubeconfig", "generate", "--help"}, {"kubeconfig", "generate", "-h"}, {"help", "kubeconfig", "generate"},
		{"kubeconfig", "token", "--help"}, {"kubeconfig", "token", "-h"}, {"help", "kubeconfig", "token"},
		{"info", "--help"}, {"info", "-h"}, {"help", "info"},
		{"cli", "--help"}, {"cli", "-h"}, {"help", "cli"},
		{"cli", "generate", "--help"}, {"cli", "generate", "-h"}, {"help", "cli", "generate"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			result := runCLI(t, "", args...)
			if result.exitCode != 0 || result.stderr != "" {
				t.Fatalf("help failed: %#v", result)
			}
			if !strings.Contains(result.stdout, "Usage:") || !strings.Contains(result.stdout, "tp-farm-mgmt") {
				t.Fatalf("missing Cobra help: %s", result.stdout)
			}
			if strings.Contains(result.stdout, `"level":`) {
				t.Fatalf("help should not log generation events: %s", result.stdout)
			}
			if strings.Contains(strings.Join(args, " "), "kubeconfig generate") {
				for _, want := range []string{"tp-farm-mgmt kubeconfig generate KUBECONFIGS_OUTPUT_DIR", "CONTEXT.token", "not created or modified"} {
					if !strings.Contains(result.stdout, want) {
						t.Fatalf("generate help does not contain %q: %s", want, result.stdout)
					}
				}
			}
			if strings.Contains(strings.Join(args, " "), "cli generate") {
				for _, want := range []string{"--clusters-meta", "--output", "--variant", "600-tp-clusters.generated.sh", "Source the"} {
					if !strings.Contains(result.stdout, want) {
						t.Fatalf("cli generate help does not contain %q: %s", want, result.stdout)
					}
				}
			}
			if strings.Contains(strings.Join(args, " "), "token") {
				for _, want := range []string{"tp-farm-mgmt kubeconfig token KUBECONFIG_DIR", "--from-sa", "not implemented yet"} {
					if !strings.Contains(result.stdout, want) {
						t.Fatalf("token help does not contain %q: %s", want, result.stdout)
					}
				}
			}
			if strings.Contains(strings.Join(args, " "), "info") {
				for _, want := range []string{"info [--kubeconfig KUBECONFIG]", "$HOME/.kube/testplatform/test-platform-kubeconfig.yaml"} {
					if !strings.Contains(result.stdout, want) {
						t.Fatalf("info help does not contain %q: %s", want, result.stdout)
					}
				}
			}
		})
	}
}

func TestCLIInvalidArguments(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want string
	}{
		{"no command", nil, "expected a command"},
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
		{"cli missing metadata", []string{"cli", "generate"}, `required flag(s) "clusters-meta" not set`},
		{"cli empty metadata", []string{"cli", "generate", "--clusters-meta="}, "--clusters-meta must name a file"},
		{"cli whitespace metadata", []string{"cli", "generate", "--clusters-meta= "}, "--clusters-meta must name a file"},
		{"cli empty output", []string{"cli", "generate", "--clusters-meta=meta", "--output="}, "--output must name a file"},
		{"cli whitespace output", []string{"cli", "generate", "--clusters-meta=meta", "--output= "}, "--output must name a file"},
		{"cli unsupported variant", []string{"cli", "generate", "--clusters-meta=meta", "--variant=zsh"}, "unsupported --variant"},
		{"cli positional argument", []string{"cli", "generate", "extra"}, "unknown command"},
		{"cli unknown flag", []string{"cli", "generate", "--unknown"}, "unknown flag"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := runCLI(t, "", tt.args...)
			if result.exitCode != 1 || result.stderr != "" {
				t.Fatalf("expected exit 1 and errors logged to stdout: %#v", result)
			}
			entries := readLogs(t, result.stdout)
			if len(entries) != 1 || entries[0].Level != "error" || !strings.Contains(entries[0].Error, tt.want) {
				t.Fatalf("expected error containing %q, got %#v", tt.want, entries)
			}
		})
	}
}

func TestCLIEventLogging(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "output with spaces")
	for range 2 {
		result := runCLI(t, exampleInput, "kubeconfig", "generate", dir)
		if result.exitCode != 0 || result.stderr != "" {
			t.Fatalf("generation failed: %#v", result)
		}
		entries := readLogs(t, result.stdout)
		if len(entries) != 4 {
			t.Fatalf("expected start, two config events, and completion: %#v", entries)
		}
		if entries[0].Message != "generating kubeconfigs" || entries[0].Contexts != 2 || entries[0].OutputDir != dir {
			t.Fatalf("unexpected start event: %#v", entries[0])
		}
		for _, entry := range entries[1:3] {
			if entry.Message != "kubeconfig written" {
				t.Fatalf("unexpected output event: %#v", entry)
			}
		}
		last := entries[len(entries)-1]
		if last.Message != "kubeconfig generation completed" || last.Contexts != 2 || last.Path != filepath.Join(dir, unifiedFilename) {
			t.Fatalf("unexpected completion event: %#v", last)
		}
		const secret = "sha256~never-log-this-token"
		if strings.Contains(result.stdout+result.stderr, secret) {
			t.Fatal("logs contain an authentication token")
		}
		if err := os.WriteFile(filepath.Join(dir, "app.ci.token"), []byte(secret), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRepositoryClusterList(t *testing.T) {
	input := readFile(t, "../../../hack/farms/scripts/cluster-list")
	records, err := csv.NewReader(bytes.NewReader(input)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := generate(t, string(input), dir); err != nil {
		t.Fatal(err)
	}
	unified, _ := readConfig(t, filepath.Join(dir, unifiedFilename))
	if len(unified.Contexts) != len(records) {
		t.Fatalf("generated %d contexts for %d input records", len(unified.Contexts), len(records))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(records)+1 {
		t.Fatalf("expected only %d kubeconfigs, got %d files", len(records)+1, len(entries))
	}
	for _, record := range records {
		context := unified.Contexts[record[2]]
		if context == nil || context.Namespace != record[3] || unified.Clusters[context.Cluster].Server != record[1] {
			t.Fatalf("context does not match input: %v", record)
		}
		if user := unified.AuthInfos[context.AuthInfo]; user == nil || user.TokenFile != record[2]+".token" {
			t.Fatalf("token reference does not match context: %v", record)
		}
		individual, _ := readConfig(t, filepath.Join(dir, record[2]+".yaml"))
		if individual.CurrentContext != record[2] {
			t.Fatalf("current-context = %q, want %q", individual.CurrentContext, record[2])
		}
	}
}
