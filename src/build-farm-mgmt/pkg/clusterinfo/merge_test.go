package clusterinfo

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestUpdateDocument(t *testing.T) {
	const emptyBash = "  bash:\n    oc-func: \"\"\n    aws-func: \"\"\n    gcloud-func: \"\"\n"
	for _, tt := range []struct {
		name, existing, want string
		cloud                Cloud
	}{
		{
			name: "preserve custom fields and bash settings",
			existing: `# maintained by hand
owner: build-team
clusters:
  - name: cluster
    kube:
      context: old
      namespace: keep
    cloud:
      gcp:
        project-id: old
        region: keep
    bash:
      function: custom
      aliases: [keep]
    custom: 012345670123 # keep this literal
`,
			cloud: Cloud{GCP: &GCP{ProjectID: "new"}},
			want: `# maintained by hand
owner: build-team
clusters:
  - name: cluster
    kube:
      kubeconfig: new-config
      context: cluster
      namespace: keep
    cloud:
      gcp:
        project-id: new
        region: keep
    bash:
      function: custom
      aliases: [keep]
    custom: 012345670123 # keep this literal
`,
		},
		{
			name:     "keep unknown cloud after discovery failure",
			existing: "clusters:\n- name: cluster\n  cloud:\n    azure:\n      subscription: keep\n",
			want:     "clusters:\n- name: cluster\n  kube:\n    kubeconfig: new-config\n    context: cluster\n  cloud:\n    azure:\n      subscription: keep\n" + emptyBash,
		},
		{
			name:     "keep CLI stanza after profile failure",
			existing: "clusters:\n- name: cluster\n  cloud:\n    aws:\n      account-id: old\n      cli:\n        config: keep-config\n        profile: keep-profile\n",
			cloud:    Cloud{AWS: &AWS{AccountID: "012345670123"}},
			want:     "clusters:\n- name: cluster\n  kube:\n    kubeconfig: new-config\n    context: cluster\n  cloud:\n    aws:\n      account-id: \"012345670123\"\n      cli:\n        config: keep-config\n        profile: keep-profile\n" + emptyBash,
		},
		{
			name:     "switch cloud provider without stale accounts",
			existing: "clusters:\n- name: cluster\n  cloud:\n    aws:\n      account-id: old\n    azure:\n      subscription: old\n",
			cloud:    Cloud{GCP: &GCP{ProjectID: "new"}},
			want:     "clusters:\n- name: cluster\n  kube:\n    kubeconfig: new-config\n    context: cluster\n  cloud:\n    gcp:\n      project-id: new\n" + emptyBash,
		},
		{
			name:     "retain other clusters and add incomplete context",
			existing: "clusters:\n- name: z-retained\n  bash:\n    function: keep\n",
			want:     "clusters:\n- name: cluster\n  kube:\n    kubeconfig: new-config\n    context: cluster\n" + emptyBash + "- name: z-retained\n  bash:\n    function: keep\n",
		},
		{
			name: "create new document",
			want: "clusters:\n- name: cluster\n  kube:\n    kubeconfig: new-config\n    context: cluster\n" + emptyBash,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "info.yaml")
			if err := os.WriteFile(path, []byte(tt.existing), 0600); err != nil {
				t.Fatal(err)
			}
			document, err := readDocument(path)
			if err != nil {
				t.Fatal(err)
			}
			info := &Info{Clusters: []Cluster{{Name: "cluster", Kube: Kube{Kubeconfig: "new-config", Context: "cluster"}, Cloud: tt.cloud}}}
			got, err := updateDocument(document, info)
			if err != nil {
				t.Fatal(err)
			}
			var gotValue, wantValue any
			if err := yaml.Unmarshal(got, &gotValue); err != nil {
				t.Fatal(err)
			}
			if err := yaml.Unmarshal([]byte(tt.want), &wantValue); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotValue, wantValue) {
				t.Fatalf("unexpected update:\n%s\nwant:\n%s", got, tt.want)
			}
			if strings.Contains(tt.existing, "# maintained by hand") && (!strings.Contains(string(got), "# maintained by hand") || !strings.Contains(string(got), "012345670123 # keep this literal")) {
				t.Fatalf("lost comments or scalar spelling:\n%s", got)
			}
			// Reapplying the same update should not accumulate or erase entries.
			again, err := updateDocument(document, info)
			if err != nil || string(again) != string(got) {
				t.Fatalf("update is not idempotent: %v\n%s", err, again)
			}
		})
	}
}

func TestReadDocumentErrors(t *testing.T) {
	for _, tt := range []struct {
		name, input, wantError string
	}{
		{"malformed", "clusters: [", "parse cluster information"},
		{"scalar", "do not overwrite", "must be a YAML mapping"},
		{"multiple documents", "clusters: []\n---\nclusters: []", "single YAML document"},
		{"duplicate key", "clusters: []\nclusters: []", "already defined"},
		{"invalid clusters", "clusters: {}", "clusters must be a YAML sequence"},
		{"invalid entry", "clusters: [value]", "each cluster must be a YAML mapping"},
		{"missing name", "clusters: [{kube: {}}]", "non-empty string name"},
		{"numeric name", "clusters: [{name: 123}]", "non-empty string name"},
		{"duplicate name", "clusters: [{name: cluster}, {name: cluster}]", "duplicate cluster name"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "info.yaml")
			if err := os.WriteFile(path, []byte(tt.input), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := readDocument(path); err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("expected %q, got %v", tt.wantError, err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != tt.input {
				t.Fatalf("invalid input was changed: %v", err)
			}
		})
	}
}
