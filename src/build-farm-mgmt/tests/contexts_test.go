package tests

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/kubeconfig"
)

const multipleContexts = `apiVersion: v1
kind: Config
current-context: zeta
contexts:
- name: zeta
  context: {}
- name: alpha
  context: {}
`

func TestListContexts(t *testing.T) {
	for _, tt := range []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name: "empty directory",
		},
		{
			name:  "all contexts rather than just current context",
			files: map[string]string{"contexts.yaml": multipleContexts},
			want:  []string{"alpha", "zeta"},
		},
		{
			name: "deduplicate and sort names across formats and files",
			files: map[string]string{
				"a.yml":  multipleContexts,
				"b.json": `{"apiVersion":"v1","kind":"Config","contexts":[{"name":"json-context","context":{}}]}`,
				"c.YAML": multipleContexts,
				"config": multipleContexts,
			},
			want: []string{"alpha", "json-context", "zeta"},
		},
		{
			name: "deduplicate by name despite different context settings",
			files: map[string]string{
				"a.yaml": multipleContexts,
				"b.json": `{"apiVersion":"v1","kind":"Config","contexts":[{"name":"alpha","context":{"cluster":"other","namespace":"other"}}]}`,
			},
			want: []string{"alpha", "zeta"},
		},
		{
			name: "ignore token files unrelated files and subdirectories",
			files: map[string]string{
				"contexts.yaml":       multipleContexts,
				"alpha.token":         "sha256~do-not-print-this-token",
				"README.md":           "not a kubeconfig",
				"nested/ignored.yaml": multipleContexts,
			},
			want: []string{"alpha", "zeta"},
		},
		{
			name:  "config without contexts",
			files: map[string]string{"empty.yaml": "apiVersion: v1\nkind: Config\ncontexts: []\n"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "configs with spaces")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			for name, contents := range tt.files {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
					t.Fatal(err)
				}
			}
			assertContexts(t, dir, tt.want)
		})
	}
}

func TestListGeneratedContexts(t *testing.T) {
	dir := t.TempDir()
	if err := generate(t, exampleInput, dir); err != nil {
		t.Fatal(err)
	}
	const secret = "sha256~existing-token"
	tokenPath := filepath.Join(dir, "app.ci.token")
	if err := os.WriteFile(tokenPath, []byte(secret), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tokenPath, 0440); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	original := make(map[string]string)
	for _, entry := range entries {
		original[entry.Name()] = string(readFile(t, filepath.Join(dir, entry.Name())))
	}
	// Only the supplied directory should be read, regardless of the environment.
	other := filepath.Join(t.TempDir(), "other.yaml")
	if err := os.WriteFile(other, []byte(multipleContexts), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBECONFIG", other)
	assertContexts(t, dir, []string{"app.ci", "build01"})
	after, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(original) {
		t.Fatal("files were created or removed")
	}
	for _, entry := range after {
		want, exists := original[entry.Name()]
		if !exists || string(readFile(t, filepath.Join(dir, entry.Name()))) != want {
			t.Fatalf("file %s changed", entry.Name())
		}
	}
	assertMode(t, tokenPath, 0440)
}

func TestListSymlinkedContexts(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(target, []byte(multipleContexts), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "linked.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "directory.yaml")); err != nil {
		t.Fatal(err)
	}
	assertContexts(t, dir, []string{"alpha", "zeta"})
}

func TestListContextsInputErrors(t *testing.T) {
	for _, tt := range []struct {
		name string
		want string
	}{
		{"missing directory", "read kubeconfig directory"},
		{"file instead of directory", "read kubeconfig directory"},
		{"malformed kubeconfig", "broken.yaml"},
		{"broken symlink", "inspect kubeconfig"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			switch tt.name {
			case "missing directory":
				dir = filepath.Join(dir, "missing")
			case "file instead of directory":
				dir = filepath.Join(dir, "file")
				if err := os.WriteFile(dir, nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "malformed kubeconfig":
				// A later parse error must not leave partial context output.
				if err := os.WriteFile(filepath.Join(dir, "a.yaml"), []byte(multipleContexts), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "broken.yaml"), []byte("contexts: ["), 0600); err != nil {
					t.Fatal(err)
				}
			case "broken symlink":
				if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "broken.yaml")); err != nil {
					t.Fatal(err)
				}
			}
			_, err := kubeconfig.ListContexts(dir)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
		})
	}
}

func assertContexts(t *testing.T, dir string, want []string) {
	t.Helper()
	got, err := kubeconfig.ListContexts(dir)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("contexts = %v, %v; want %v", got, err, want)
	}
}
