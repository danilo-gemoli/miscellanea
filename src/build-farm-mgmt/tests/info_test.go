package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/yaml"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/clusterinfo"
)

type cloudResponse struct {
	Stdout, Stderr string
	ExitCode       int
}

func setupCloudID(t *testing.T, cli string, responses map[string]cloudResponse) string {
	t.Helper()
	return setupCloudIDAt(t, cli, responses, filepath.Join(t.TempDir(), "kube config.yaml"))
}

func setupCloudIDAt(t *testing.T, cli string, responses map[string]cloudResponse, path string) string {
	t.Helper()
	dir := t.TempDir()
	config := clientcmdapi.NewConfig()
	for name := range responses {
		config.Contexts[name] = &clientcmdapi.Context{Cluster: "shared", AuthInfo: "user"}
	}
	config.Clusters["shared"] = &clientcmdapi.Cluster{Server: "https://api.example.test:6443"}
	config.AuthInfos["user"] = &clientcmdapi.AuthInfo{Token: "sha256~DO_NOT_COPY_OR_LOG"}
	config.CurrentContext = "unused-current-context"
	if err := clientcmd.WriteToFile(*config, path); err != nil {
		t.Fatal(err)
	}
	fixture, err := json.Marshal(struct {
		Kubeconfig string
		CLI        string
		Responses  map[string]cloudResponse
	}{path, cli, responses})
	if err != nil {
		t.Fatal(err)
	}
	fixturePath := filepath.Join(dir, "fixture.json")
	if err := os.WriteFile(fixturePath, fixture, 0600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if cli != "" {
		if err := os.Symlink(cloudIDStub, filepath.Join(bin, cli)); err != nil {
			t.Fatal(err)
		}
	}
	if cli == "oc" {
		// When both are available, oc should be preferred.
		if err := os.Symlink(cloudIDStub, filepath.Join(bin, "kubectl")); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("TP_TEST_CLOUDID_FIXTURE", fixturePath)
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "missing-aws-config"))
	return path
}

func TestInfoCLI(t *testing.T) {
	for _, cli := range []string{"oc", "kubectl"} {
		for _, toFile := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/file=%t", cli, toFile), func(t *testing.T) {
				path := setupCloudID(t, cli, map[string]cloudResponse{
					"z-gcp": {Stdout: "gcp-project-id: openshift-ci-build-farm\n"},
					"a-aws": {Stdout: "aws-account-id: 012345670123\n"},
					"b-aws": {Stdout: "aws-account-id: 012345670123\n"},
				})
				original := string(readFile(t, path))
				awsPath := filepath.Join(t.TempDir(), "aws config")
				awsConfig := "[profile openshift-ci-infra-012345670123-poweruser]\nregion = us-east-1\n[profile openshift-ci-infra-012345670123-admin]\nregion = us-east-1\n"
				if err := os.WriteFile(awsPath, []byte(awsConfig), 0600); err != nil {
					t.Fatal(err)
				}
				t.Setenv("AWS_CONFIG_FILE", awsPath)
				// The explicit flag must win over the KUBECONFIG environment.
				t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "missing"))
				// It must also work without a kubeconfig at the default location.
				t.Setenv("HOME", t.TempDir())
				args := []string{"info", "--kubeconfig", path}
				outputPath := filepath.Join(t.TempDir(), "cluster info.yaml")
				if toFile {
					if err := os.WriteFile(outputPath, []byte("clusters: []\n"), 0600); err != nil {
						t.Fatal(err)
					}
					args = append(args, "--output", outputPath)
				}
				result := runCLI(t, "", args...)
				if result.exitCode != 0 || result.stderr != "" {
					t.Fatalf("info failed: %#v", result)
				}
				output := result.stdout
				if toFile {
					output = string(readFile(t, outputPath))
					logs := readLogs(t, result.stdout)
					if len(logs) != 1 || logs[0].Message != "cluster information written" || logs[0].Contexts != 3 || logs[0].Path != outputPath {
						t.Fatalf("unexpected events: %#v", logs)
					}
				}
				var info clusterinfo.Info
				if err := yaml.UnmarshalStrict([]byte(output), &info); err != nil {
					t.Fatalf("invalid YAML: %v\n%s", err, output)
				}
				aws := &clusterinfo.AWS{AccountID: "012345670123", CLI: clusterinfo.AWSCLI{Config: awsPath, Profile: "openshift-ci-infra-012345670123-admin"}}
				want := clusterinfo.Info{Clusters: []clusterinfo.Cluster{
					{Name: "a-aws", Kube: clusterinfo.Kube{Kubeconfig: path, Context: "a-aws"}, Cloud: clusterinfo.Cloud{AWS: aws}},
					{Name: "b-aws", Kube: clusterinfo.Kube{Kubeconfig: path, Context: "b-aws"}, Cloud: clusterinfo.Cloud{AWS: aws}},
					{Name: "z-gcp", Kube: clusterinfo.Kube{Kubeconfig: path, Context: "z-gcp"}, Cloud: clusterinfo.Cloud{GCP: &clusterinfo.GCP{ProjectID: "openshift-ci-build-farm"}}},
				}}
				if !reflect.DeepEqual(info, want) {
					t.Fatalf("unexpected cluster information:\n%s", output)
				}
				if strings.Contains(output+result.stdout, "sha256~") {
					t.Fatal("cluster information exposed credentials")
				}
				if string(readFile(t, path)) != original || string(readFile(t, awsPath)) != awsConfig {
					t.Fatal("input configuration was modified")
				}
			})
		}
	}
}

func TestInfoContextFailuresAreWarnings(t *testing.T) {
	for _, tt := range []struct {
		name, cli, want string
		responses       map[string]cloudResponse
	}{
		{name: "missing CLI", want: "requires oc or kubectl", responses: map[string]cloudResponse{"cluster": {Stdout: "gcp-project-id: project"}}},
		{name: "two subprocess failures", cli: "oc", want: "cluster-b", responses: map[string]cloudResponse{
			"cluster-a": {Stderr: "cluster-a unavailable", ExitCode: 7},
			"cluster-b": {Stderr: "cluster-b unavailable", ExitCode: 9},
		}},
		{name: "invalid output", cli: "oc", want: "parse cloudid output", responses: map[string]cloudResponse{"cluster": {Stdout: "unsupported-provider: x"}}},
		{name: "missing AWS config", cli: "oc", want: "read AWS config", responses: map[string]cloudResponse{"cluster": {Stdout: "aws-account-id: 320297955214"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := setupCloudID(t, tt.cli, tt.responses)
			outputPath := filepath.Join(t.TempDir(), "clusters.yaml")
			const original = "clusters:\n- name: retained\n  bash:\n    oc-func: keep\n"
			if err := os.WriteFile(outputPath, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			for _, toFile := range []bool{false, true} {
				args := []string{"info", "--kubeconfig", path}
				if toFile {
					args = append(args, "--output", outputPath)
				}
				result := runCLI(t, "", args...)
				if result.exitCode != 0 || result.stderr != "" {
					t.Fatalf("context failures should not fail info: %#v", result)
				}
				output := result.stdout
				if !strings.Contains(result.stdout, tt.want) || !strings.Contains(result.stdout, `"level":"warn"`) {
					t.Fatalf("missing context warning: %#v", result)
				}
				if tt.name == "two subprocess failures" && (!strings.Contains(result.stdout, "cluster-a unavailable") || !strings.Contains(result.stdout, "cluster-b unavailable")) {
					t.Fatalf("missing context warnings: %#v", result)
				}
				if toFile {
					output = string(readFile(t, outputPath))
					logs := readLogs(t, result.stdout)
					if len(logs) != len(tt.responses)+1 || logs[len(logs)-1].Message != "cluster information written" {
						t.Fatalf("unexpected logs: %#v", logs)
					}
				} else if !strings.HasPrefix(output, "# ") {
					t.Fatalf("stdout warnings must be YAML comments: %s", output)
				}
				var info clusterinfo.Info
				if err := yaml.UnmarshalStrict([]byte(output), &info); err != nil {
					t.Fatalf("warnings broke YAML output: %v\n%s", err, output)
				}
				wantCount := len(tt.responses)
				if toFile {
					wantCount++ // The existing entry must be retained.
				}
				if len(info.Clusters) != wantCount {
					t.Fatalf("expected %d entries, got %d", wantCount, len(info.Clusters))
				}
				for _, cluster := range info.Clusters {
					if cluster.Name == "retained" {
						if cluster.Bash.OCFunc != "keep" {
							t.Fatal("unrelated cluster settings were changed")
						}
						continue
					}
					if cluster.Kube != (clusterinfo.Kube{Kubeconfig: path, Context: cluster.Name}) {
						t.Fatalf("lost kube stanza for failed context: %#v", cluster)
					}
					if tt.name == "missing AWS config" && (cluster.Cloud.AWS == nil || cluster.Cloud.AWS.AccountID != "320297955214") {
						t.Fatalf("lost successfully discovered account: %#v", cluster)
					}
				}
			}
		})
	}
}

func TestInfoMergesSuccessfulAndIncompleteContexts(t *testing.T) {
	path := setupCloudID(t, "oc", map[string]cloudResponse{
		"good": {Stdout: "gcp-project-id: updated-project\n"},
		"bad":  {Stderr: "offline", ExitCode: 1},
		"aws":  {Stdout: "aws-account-id: 012345670123\n"},
		"new":  {Stdout: "gcp-project-id: new-project\n"},
	})
	outputPath := filepath.Join(t.TempDir(), "clusters.yaml")
	const original = `# maintained by hand
owner: build-team
clusters:
  - name: good
    bash:
      oc-func: custom-function
      gcloud-func: custom-gcloud
    cloud:
      gcp:
        project-id: stale-project
        region: keep-region
    labels:
      custom: keep-label
  - name: bad
    cloud:
      gcp:
        project-id: keep-offline-project
    bash:
      oc-func: offline-function
  - name: aws
    cloud:
      aws:
        account-id: old-account
        cli:
          config: keep-config
          profile: keep-profile
    bash:
      aws-func: aws-function
  - name: retired
    bash:
      oc-func: retired-function
`
	if err := os.WriteFile(outputPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	result := runCLI(t, "", "info", "--kubeconfig", path, "--output", outputPath)
	if result.exitCode != 0 || result.stderr != "" {
		t.Fatalf("partial update failed: %#v", result)
	}
	logs := readLogs(t, result.stdout)
	if len(logs) != 3 || logs[0].Level != "warn" || logs[1].Level != "warn" {
		t.Fatalf("expected two warnings and completion: %#v", logs)
	}
	data := readFile(t, outputPath)
	var document struct {
		Owner    string
		Clusters []struct {
			clusterinfo.Cluster
			Labels map[string]string
		}
	}
	// Check unknown fields separately: embedding Cluster in a sigs YAML/JSON
	// decoder flattens its exported fields while retaining extra metadata.
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	if document.Owner != "build-team" || len(document.Clusters) != 5 || !strings.Contains(string(data), "# maintained by hand") {
		t.Fatalf("lost user metadata:\n%s", data)
	}
	byName := make(map[string]clusterinfo.Cluster)
	for _, entry := range document.Clusters {
		byName[entry.Name] = entry.Cluster
		if entry.Name == "good" && entry.Labels["custom"] != "keep-label" {
			t.Fatal("lost unknown cluster fields")
		}
	}
	if byName["good"].Cloud.GCP.ProjectID != "updated-project" || byName["good"].Bash != (clusterinfo.Bash{OCFunc: "custom-function", GCloudFunc: "custom-gcloud"}) || !strings.Contains(string(data), "region: keep-region") {
		t.Fatalf("successful discovery clobbered user fields:\n%s", data)
	}
	if byName["bad"].Cloud.GCP.ProjectID != "keep-offline-project" || byName["bad"].Bash.OCFunc != "offline-function" {
		t.Fatalf("failed discovery erased old metadata:\n%s", data)
	}
	aws := byName["aws"].Cloud.AWS
	if aws.AccountID != "012345670123" || aws.CLI != (clusterinfo.AWSCLI{Config: "keep-config", Profile: "keep-profile"}) || byName["aws"].Bash.AWSFunc != "aws-function" {
		t.Fatalf("partial AWS discovery erased CLI metadata: %#v", aws)
	}
	if byName["retired"].Bash.OCFunc != "retired-function" || byName["new"].Cloud.GCP.ProjectID != "new-project" {
		t.Fatalf("lost existing or new cluster:\n%s", data)
	}
	for _, name := range []string{"good", "bad", "aws", "new"} {
		if byName[name].Kube != (clusterinfo.Kube{Kubeconfig: path, Context: name}) {
			t.Fatalf("missing kube stanza for %q", name)
		}
	}
}

func TestInfoMalformedOutputIsNotOverwritten(t *testing.T) {
	path := setupCloudID(t, "oc", map[string]cloudResponse{"good": {Stdout: "gcp-project-id: project"}})
	outputPath := filepath.Join(t.TempDir(), "clusters.yaml")
	const original = "clusters: [\n"
	if err := os.WriteFile(outputPath, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	result := runCLI(t, "", "info", "--kubeconfig", path, "--output", outputPath)
	if result.exitCode != 1 || result.stderr != "" || !strings.Contains(result.stdout, "parse cluster information") {
		t.Fatalf("expected a file parse error: %#v", result)
	}
	if string(readFile(t, outputPath)) != original {
		t.Fatal("malformed existing output was overwritten")
	}
}

func TestInfoGCPWithoutAWSConfig(t *testing.T) {
	path := setupCloudID(t, "oc", map[string]cloudResponse{"gcp": {Stdout: "gcp-project-id: project"}})
	result := runCLI(t, "", "info", "--kubeconfig", path)
	if result.exitCode != 0 || result.stderr != "" || !strings.Contains(result.stdout, "project-id: project") {
		t.Fatalf("GCP should not require AWS config: %#v", result)
	}
}

func TestInfoDefaultKubeconfig(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home with spaces")
	path := filepath.Join(home, ".kube", "testplatform", "test-platform-kubeconfig.yaml")
	setupCloudIDAt(t, "oc", map[string]cloudResponse{"gcp": {Stdout: "gcp-project-id: project"}}, path)
	t.Setenv("HOME", home)
	// The specified default is independent of the Kubernetes environment.
	t.Setenv("KUBECONFIG", filepath.Join(t.TempDir(), "unused-config"))
	result := runCLI(t, "", "info")
	if result.exitCode != 0 || result.stderr != "" {
		t.Fatalf("default kubeconfig failed: %#v", result)
	}
	var info clusterinfo.Info
	if err := yaml.UnmarshalStrict([]byte(result.stdout), &info); err != nil {
		t.Fatal(err)
	}
	if len(info.Clusters) != 1 || info.Clusters[0].Kube != (clusterinfo.Kube{Kubeconfig: path, Context: "gcp"}) {
		t.Fatalf("unexpected default kubeconfig metadata: %s", result.stdout)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	result = runCLI(t, "", "info")
	if result.exitCode != 1 || result.stderr != "" {
		t.Fatalf("expected a missing default kubeconfig error: %#v", result)
	}
	logs := readLogs(t, result.stdout)
	if len(logs) != 1 || !strings.Contains(logs[0].Error, "load kubeconfig") || !strings.Contains(logs[0].Error, path) {
		t.Fatalf("missing default path in error: %#v", logs)
	}
}
