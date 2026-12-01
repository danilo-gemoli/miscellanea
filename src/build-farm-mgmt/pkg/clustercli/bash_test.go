package clustercli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/zap"
	"gopkg.in/yaml.v3"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/clusterinfo"
)

func TestValidFunctionName(t *testing.T) {
	for _, tt := range []struct {
		name  string
		valid bool
	}{
		{"b01", true}, {"aws-b01", true}, {"app.ci", true}, {"_cluster9", true},
		{"oc", true}, {"aws", true},
		{"", false}, {"1cluster", false}, {"two words", false}, {"a\nb", false},
		{"a;id", false}, {"$(id)", false}, {"a/b", false}, {"a\x00b", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := validFunctionName(tt.name); got != tt.valid {
				t.Fatalf("validFunctionName(%q) = %t, want %t", tt.name, got, tt.valid)
			}
		})
	}
	for _, name := range strings.Fields("case coproc do done elif else esac fi for function if in select then time until while command export") {
		t.Run(name, func(t *testing.T) {
			if validFunctionName(name) {
				t.Fatalf("reserved function name %q accepted", name)
			}
		})
	}
}

func TestGenerateBashArgumentOrder(t *testing.T) {
	meta := writeMetadata(t, []clusterinfo.Cluster{{
		Name: "build01", Kube: clusterinfo.Kube{Kubeconfig: "config", Context: "build01"},
		Cloud: clusterinfo.Cloud{AWS: &clusterinfo.AWS{CLI: clusterinfo.AWSCLI{Profile: "admin"}}},
		Bash:  clusterinfo.Bash{OCFunc: "b01", AWSFunc: "aws-b01"},
	}})
	output := filepath.Join(t.TempDir(), "functions.sh")
	if err := GenerateBash(meta, output, zap.NewNop()); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, invocation string }{
		{"oc", `command oc "$@" --kubeconfig 'config' --context 'build01'`},
		{"aws", `command aws --profile 'admin' "$@"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(string(script), "\n  "+tt.invocation+"\n") {
				t.Fatalf("missing invocation %q in generated script:\n%s", tt.invocation, script)
			}
		})
	}
}

func TestGenerateBashPreservesOutputOnError(t *testing.T) {
	for _, tt := range []struct {
		name, wantError string
		modify          func(*clusterinfo.Cluster)
	}{
		{"invalid oc name", "invalid Bash function name", func(c *clusterinfo.Cluster) { c.Bash.OCFunc = "bad;name" }},
		{"invalid aws name", "invalid Bash function name", func(c *clusterinfo.Cluster) { c.Bash.AWSFunc = "bad;name" }},
		{"Bash keyword", "invalid Bash function name", func(c *clusterinfo.Cluster) { c.Bash.OCFunc = "if" }},
		{"duplicate name", "duplicate Bash function", func(c *clusterinfo.Cluster) { c.Bash.AWSFunc = c.Bash.OCFunc }},
		{"NUL kubeconfig", "contains a NUL", func(c *clusterinfo.Cluster) { c.Kube.Kubeconfig += "\x00" }},
		{"NUL context", "contains a NUL", func(c *clusterinfo.Cluster) { c.Kube.Context += "\x00" }},
		{"NUL profile", "contains a NUL", func(c *clusterinfo.Cluster) { c.Cloud.AWS.CLI.Profile += "\x00" }},
		{"NUL config", "contains a NUL", func(c *clusterinfo.Cluster) { c.Cloud.AWS.CLI.Config += "\x00" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cluster := clusterinfo.Cluster{
				Name: "build01", Kube: clusterinfo.Kube{Kubeconfig: "config", Context: "build01"},
				Cloud: clusterinfo.Cloud{AWS: &clusterinfo.AWS{CLI: clusterinfo.AWSCLI{Profile: "admin"}}},
				Bash:  clusterinfo.Bash{OCFunc: "b01", AWSFunc: "aws-b01"},
			}
			tt.modify(&cluster)
			meta := writeMetadata(t, []clusterinfo.Cluster{cluster})
			output := filepath.Join(t.TempDir(), "functions.sh")
			const previous = "# previous output\n"
			if err := os.WriteFile(output, []byte(previous), 0600); err != nil {
				t.Fatal(err)
			}
			err := GenerateBash(meta, output, zap.NewNop())
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected %q, got %v", tt.wantError, err)
			}
			if got, err := os.ReadFile(output); err != nil || string(got) != previous {
				t.Fatalf("previous output was changed: %q, %v", got, err)
			}
		})
	}
}

func TestGenerateBashRejectsMetadataAsOutput(t *testing.T) {
	for _, tt := range []struct {
		name string
		link func(string, string) error
	}{
		{name: "same path"},
		{name: "symlink", link: os.Symlink},
		{name: "hard link", link: os.Link},
	} {
		t.Run(tt.name, func(t *testing.T) {
			meta := writeMetadata(t, []clusterinfo.Cluster{})
			before, err := os.ReadFile(meta)
			if err != nil {
				t.Fatal(err)
			}
			output := meta
			if tt.link != nil {
				output = filepath.Join(filepath.Dir(meta), "output.sh")
				if err := tt.link(meta, output); err != nil {
					t.Fatal(err)
				}
			}
			if err := GenerateBash(meta, output, zap.NewNop()); err == nil || !strings.Contains(err.Error(), "must differ") {
				t.Fatalf("expected metadata collision error, got %v", err)
			}
			for _, path := range []string{meta, output} {
				if got, err := os.ReadFile(path); err != nil || string(got) != string(before) {
					t.Fatalf("%q was changed: %q, %v", path, got, err)
				}
			}
		})
	}
}

func writeMetadata(t *testing.T, clusters []clusterinfo.Cluster) string {
	t.Helper()
	data, err := yaml.Marshal(&clusterinfo.Info{Clusters: clusters})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "clusters.yaml")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
