package clusterinfo

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	for _, tt := range []struct {
		name, input, wantError string
		want                   *Info
	}{
		{
			name: "configured cluster with user fields",
			input: `owner: team
clusters:
- name: build01
  kube: {kubeconfig: /farm/config, context: build01, namespace: ci}
  cloud:
    aws:
      account-id: "012345670123"
      cli: {config: /team/aws, profile: admin}
  bash: {oc-func: b01, aws-func: aws-b01, custom: keep}
  notes: kept by info
`,
			want: &Info{Clusters: []Cluster{{
				Name: "build01", Kube: Kube{Kubeconfig: "/farm/config", Context: "build01"},
				Cloud: Cloud{AWS: &AWS{AccountID: "012345670123", CLI: AWSCLI{Config: "/team/aws", Profile: "admin"}}},
				Bash:  Bash{OCFunc: "b01", AWSFunc: "aws-b01"},
			}}},
		},
		{
			name: "partial metadata",
			input: `clusters:
- name: incomplete
  bash: null
- name: gcp
  cloud: {gcp: {project-id: farm}}
`,
			want: &Info{Clusters: []Cluster{{Name: "incomplete"}, {Name: "gcp", Cloud: Cloud{GCP: &GCP{ProjectID: "farm"}}}}},
		},
		{name: "empty clusters", input: "clusters: []", want: &Info{Clusters: []Cluster{}}},
		{name: "empty document", wantError: "must contain a clusters sequence"},
		{name: "comments only", input: "# metadata", wantError: "must contain a clusters sequence"},
		{name: "missing clusters", input: "owner: team", wantError: "must contain a clusters sequence"},
		{name: "null clusters", input: "clusters: null", wantError: "clusters must be a YAML sequence"},
		{name: "invalid kube", input: "clusters: [{name: a, kube: invalid}]", wantError: "decode cluster information"},
		{name: "invalid bash", input: "clusters: [{name: a, bash: []}]", wantError: "decode cluster information"},
		{name: "invalid function type", input: "clusters: [{name: a, bash: {oc-func: []}}]", wantError: "decode cluster information"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "clusters.yaml")
			if err := os.WriteFile(path, []byte(tt.input), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := Load(path)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("expected %q, got %v", tt.wantError, err)
				}
			} else if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Load() = %#v, %v; want %#v", got, err, tt.want)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != tt.input {
				t.Fatalf("metadata was changed: %q, %v", data, err)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing file error, got %v", err)
	}
}
