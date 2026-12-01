package tests

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIGenerateExportedFunctions(t *testing.T) {
	dir := t.TempDir()
	meta := filepath.Join(dir, "clusters.yaml")
	const metadata = `# output from info with user-defined function names
clusters:
  - name: build01
    kube: { kubeconfig: "/farm's configs/$(printf injected)", context: "build $one\nnext" }
    cloud:
      aws:
        cli: { config: "/team's aws/config", profile: "team's $profile; $(printf injected)" }
    bash: { oc-func: b01, aws-func: aws-b01 }
  - name: build02
    kube: { kubeconfig: relative-config, context: build02 }
    cloud: { aws: { cli: { profile: second } } }
    bash: { oc-func: app.ci, aws-func: aws-b02, gcloud-func: no-gcp }
  - name: overrides
    kube: { kubeconfig: override-config, context: overrides }
    cloud: { aws: { cli: { profile: override-profile } } }
    bash: { oc-func: oc, aws-func: aws }
  - name: build03
    cloud: { gcp: { project-id: "farm's $(printf injected)" } }
    bash: { aws-func: no-profile, oc-func: no-context, gcloud-func: gcloud-b03 }
  - name: missing-project
    cloud: { gcp: {} }
    bash: { gcloud-func: no-project }
  - name: unconfigured
    extra-field: retained by info
    bash: { oc-func: "", aws-func: "" }
`
	if err := os.WriteFile(meta, []byte(metadata), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("src", dir)
	result := runCLI(t, "", "cli", "generate", "--clusters-meta", meta)
	if result.exitCode != 0 || result.stderr != "" {
		t.Fatalf("cli generate: %#v", result)
	}
	script := filepath.Join(dir, "github.com/danilo-gemoli/miscellanea/config/bash/.bashrc.d/600-tp-clusters.generated.sh")
	t.Setenv("src", "")
	override := filepath.Join(dir, "explicit output.sh")
	result = runCLI(t, "", "cli", "generate", "--clusters-meta", meta, "--output", override, "--variant", "bash")
	if result.exitCode != 0 || string(readFile(t, script)) != string(readFile(t, override)) {
		t.Fatalf("explicit output or variant changed generation: %#v", result)
	}

	// Stub executables report their environment and argv as NUL-delimited fields.
	const stub = `#!/bin/sh
case "${0##*/}" in
  gcloud) printf '%s\0' gcloud "$CLOUDSDK_CORE_ACCOUNT" "$CLOUDSDK_CORE_PROJECT" "$@" ;;
  *) printf '%s\0' "${0##*/}" "$AWS_CONFIG_FILE" "$@" ;;
esac
exit "${STUB_STATUS:-0}"
`
	for _, tool := range []string{"oc", "aws", "gcloud"} {
		if err := os.WriteFile(filepath.Join(dir, tool), []byte(stub), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BASH_ENV", "")
	t.Setenv("AWS_CONFIG_FILE", "ambient")
	t.Setenv("CLOUDSDK_CORE_ACCOUNT", "ambient-account")
	t.Setenv("CLOUDSDK_CORE_PROJECT", "ambient-project")
	t.Setenv("STUB_STATUS", "0")
	// A fresh Bash must inherit the functions; sourcing only in the parent also
	// catches scripts that define but forget to export them.
	cmd := exec.CommandContext(t.Context(), "bash", "-ec", `source "$1"; exec bash -ec '
for name in no-profile no-context no-gcp no-project; do
  if declare -F "$name"; then exit 1; fi
done
b01 get "two words" "" "*"
b01 get pods --kubeconfig caller-config --context caller-context
b01
aws-b01 sts get-caller-identity
aws-b02 --version
app.ci get pods
oc version
aws --version
gcloud-b03 projects list "two words" "" "*"
[[ $CLOUDSDK_CORE_ACCOUNT == ambient-account && $CLOUDSDK_CORE_PROJECT == ambient-project ]]
'`, "bash", script)
	got, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("invoke generated functions: %v\n%s", err, got)
	}
	want := []string{
		"oc", "ambient", "get", "two words", "", "*", "--kubeconfig", "/farm's configs/$(printf injected)", "--context", "build $one\nnext",
		"oc", "ambient", "get", "pods", "--kubeconfig", "caller-config", "--context", "caller-context", "--kubeconfig", "/farm's configs/$(printf injected)", "--context", "build $one\nnext",
		"oc", "ambient", "--kubeconfig", "/farm's configs/$(printf injected)", "--context", "build $one\nnext",
		"aws", "/team's aws/config", "--profile", "team's $profile; $(printf injected)", "sts", "get-caller-identity",
		"aws", "ambient", "--profile", "second", "--version",
		"oc", "ambient", "get", "pods", "--kubeconfig", "relative-config", "--context", "build02",
		"oc", "ambient", "version", "--kubeconfig", "override-config", "--context", "overrides",
		"aws", "ambient", "--profile", "override-profile", "--version",
		"gcloud", "dgemoli@redhat.com", "farm's $(printf injected)", "projects", "list", "two words", "", "*",
	}
	if string(got) != strings.Join(want, "\x00")+"\x00" {
		t.Fatalf("unexpected environment or arguments: %q", got)
	}
	t.Setenv("STUB_STATUS", "23")
	for _, name := range []string{"b01", "aws-b01", "app.ci", "oc", "aws", "gcloud-b03"} {
		t.Run(name+" exit status", func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), "bash", "-c", `source "$1"; "$2" fail`, "bash", script, name)
			output, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 23 {
				t.Fatalf("wrapper did not forward exit status 23: %v\n%s", err, output)
			}
		})
	}
}

func TestCLIGenerateRejectsInvalidInputsBeforeWriting(t *testing.T) {
	for _, tt := range []struct{ name, metadata, wantError string }{
		{"malformed YAML", "clusters: [", "parse cluster information"},
		{"missing clusters", "notes: example", "clusters sequence"},
		{"additional document", "clusters: []\n---\nclusters: []", "single YAML document"},
		{"invalid function name", "clusters: [{name: a, bash: {oc-func: 'not a name'}, kube: {context: a, kubeconfig: c}}]", "invalid Bash function name"},
		{"reserved function name", "clusters: [{name: a, bash: {oc-func: if}, kube: {context: a, kubeconfig: c}}]", "invalid Bash function name"},
		{"duplicate across tools", `clusters:
- name: a
  kube: {context: a, kubeconfig: c}
  bash: {oc-func: shared}
- name: b
  cloud: {aws: {cli: {profile: p}}}
  bash: {aws-func: shared}
`, "duplicate Bash function"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			meta, output := filepath.Join(dir, "meta"), filepath.Join(dir, "script")
			if err := os.WriteFile(meta, []byte(tt.metadata), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(output, []byte("previous script"), 0600); err != nil {
				t.Fatal(err)
			}
			result := runCLI(t, "", "cli", "generate", "--clusters-meta", meta, "--output", output)
			if result.exitCode == 0 || !strings.Contains(result.stdout, tt.wantError) || string(readFile(t, output)) != "previous script" {
				t.Fatalf("expected %q and intact output, got %#v", tt.wantError, result)
			}
		})
	}
}
