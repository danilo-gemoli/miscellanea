package tests

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var binary string

func TestMain(m *testing.M) {
	if os.Getenv("AWS_MGMT_TEST_HELPER") == "1" {
		os.Exit(m.Run())
	}
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "aws-mgmt-tests-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	binary = filepath.Join(dir, "aws-mgmt")
	if output, err := exec.Command("go", "build", "-o", binary, "../cmd/aws-mgmt").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build CLI: %v\n%s", err, output)
		return 1
	}
	return m.Run()
}

func TestCLIHelpAndErrors(t *testing.T) {
	badCookies := filepath.Join(t.TempDir(), "bad-cookies.txt")
	writeFile(t, badCookies, "invalid cookie file")
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--help"}, 0, "auth"},
		{[]string{"auth", "--help"}, 0, "login"},
		{[]string{"auth", "login", "--help"}, 0, "/tmp/aws-test-platform-creds"},
		{[]string{"help", "auth", "login"}, 0, "--cookies"},
		{[]string{"auth", "config", "--help"}, 0, "/tmp/aws-test-platform-creds"},
		{[]string{"help", "auth", "config"}, 0, "--credentials-dir"},
		{nil, 1, "expected a command"},
		{[]string{"auth"}, 1, "expected an auth command"},
		{[]string{"unknown"}, 1, "unknown command"},
		{[]string{"auth", "login", "extra"}, 1, "unknown command"},
		{[]string{"auth", "login", "--unknown"}, 1, "unknown flag"},
		{[]string{"auth", "login", "--cookies", badCookies}, 1, "invalid cookies file"},
		{[]string{"auth", "config", "extra"}, 1, "unknown command"},
		{[]string{"auth", "config", "--unknown"}, 1, "unknown flag"},
		{[]string{"auth", "config", "--credentials-dir", filepath.Join(t.TempDir(), "missing")}, 1, "read credentials directory"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), binary, tt.args...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			code := 0
			if err := cmd.Run(); err != nil {
				var exitError *exec.ExitError
				if !errors.As(err, &exitError) {
					t.Fatal(err)
				}
				code = exitError.ExitCode()
			}
			if code != tt.code || stderr.Len() != 0 || !strings.Contains(stdout.String(), tt.want) {
				t.Fatalf("exit=%d, stdout=%q, stderr=%q; want exit %d containing %q", code, stdout.String(), stderr.String(), tt.code, tt.want)
			}
		})
	}
}
