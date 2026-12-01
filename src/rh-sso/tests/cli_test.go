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
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "rh-sso-tests-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	binary = filepath.Join(dir, "rh-sso")
	if output, err := exec.Command("go", "build", "-o", binary, "../cmd/rh-sso").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build CLI: %v\n%s", err, output)
		return 1
	}
	return m.Run()
}

func TestCLIHelpAndErrors(t *testing.T) {
	badCookies := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(badCookies, []byte("invalid cookie file"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--help"}, 0, "status"},
		{[]string{"status", "--help"}, 0, "Exit 0 if authenticated"},
		{[]string{"status", "--help"}, 0, "https://rover.redhat.com/apps"},
		{[]string{"login", "--help"}, 0, "PIN + TOKEN"},
		{[]string{"help", "login"}, 0, "--cookies"},
		{nil, 2, "expected a command"},
		{[]string{"unknown"}, 2, "unknown command"},
		{[]string{"status", "extra"}, 2, "unknown command"},
		{[]string{"login", "--unknown"}, 2, "unknown flag"},
		{[]string{"status", "--cookies", badCookies}, 2, "invalid cookies file"},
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
