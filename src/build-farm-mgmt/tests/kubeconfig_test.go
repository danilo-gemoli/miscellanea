package tests

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/yaml"
)

const exampleInput = "alice,https://api.example.com:6443,app.ci,ci\n" +
	"bob,https://api.build01.example.com:6443,build01,builds"

const unifiedFilename = "test-platform-kubeconfig.yaml"

func TestGenerateKubeconfigs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "output")
	if err := generate(t, exampleInput, dir); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{"app.ci.yaml", "build01.yaml", unifiedFilename}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
		assertMode(t, filepath.Join(dir, entry.Name()), 0600)
	}
	if !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("files = %v, want %v", names, wantNames)
	}
	assertMode(t, dir, 0700)

	unified, raw := readConfig(t, filepath.Join(dir, unifiedFilename))
	if raw["apiVersion"] != "v1" || raw["kind"] != "Config" {
		t.Fatalf("unexpected config type: %#v", raw)
	}
	if _, exists := raw["current-context"]; exists {
		t.Fatal("unified kubeconfig must omit current-context entirely")
	}
	if len(unified.Clusters) != 2 || len(unified.Contexts) != 2 || len(unified.AuthInfos) != 2 {
		t.Fatalf("expected two clusters, contexts, and users: %#v", unified)
	}
	wantRecords := []struct{ User, Server, Context, Namespace string }{
		{User: "alice", Server: "https://api.example.com:6443", Context: "app.ci", Namespace: "ci"},
		{User: "bob", Server: "https://api.build01.example.com:6443", Context: "build01", Namespace: "builds"},
	}
	for _, record := range wantRecords {
		wantContext := clientcmdapi.NewContext()
		wantContext.Cluster = record.Context
		wantContext.Namespace = record.Namespace
		wantContext.AuthInfo = record.User + "/" + record.Context
		if !reflect.DeepEqual(unified.Contexts[record.Context], wantContext) {
			t.Errorf("context = %#v, want %#v", unified.Contexts[record.Context], wantContext)
		}
		cluster := unified.Clusters[wantContext.Cluster]
		if cluster == nil || cluster.Server != record.Server {
			t.Fatalf("cluster does not match input: %#v", cluster)
		}
		user := unified.AuthInfos[wantContext.AuthInfo]
		if user == nil || user.TokenFile != record.Context+".token" {
			t.Fatalf("user does not match input: %#v", user)
		}
		individual, _ := readConfig(t, filepath.Join(dir, record.Context+".yaml"))
		if individual.CurrentContext != record.Context {
			t.Errorf("current-context = %q, want %q", individual.CurrentContext, record.Context)
		}
		if len(individual.Clusters) != 1 || len(individual.Contexts) != 1 || len(individual.AuthInfos) != 1 {
			t.Fatalf("expected one cluster, context, and user: %#v", individual)
		}
		if !reflect.DeepEqual(individual.Clusters[wantContext.Cluster], cluster) ||
			!reflect.DeepEqual(individual.Contexts[record.Context], wantContext) ||
			!reflect.DeepEqual(individual.AuthInfos[wantContext.AuthInfo], user) {
			t.Errorf("individual config does not match unified entries: %#v", individual)
		}
		if _, err := os.Lstat(filepath.Join(dir, user.TokenFile)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("token file must not be created, got %v", err)
		}
	}
}

func TestGenerateKubeconfigsLeavesTokensUntouched(t *testing.T) {
	dir := t.TempDir()
	for _, token := range []string{"app.ci.token", "build01.token"} {
		path := filepath.Join(dir, token)
		if err := os.WriteFile(path, []byte("sha256~existing-secret\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0440); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := generate(t, exampleInput, dir); err != nil {
			t.Fatal(err)
		}
	}
	for _, token := range []string{"app.ci.token", "build01.token"} {
		path := filepath.Join(dir, token)
		if got := string(readFile(t, path)); got != "sha256~existing-secret\n" {
			t.Fatalf("token was overwritten: %q", got)
		}
		assertMode(t, path, 0440)
	}
	for _, name := range []string{"app.ci.yaml", "build01.yaml", unifiedFilename} {
		if strings.Contains(string(readFile(t, filepath.Join(dir, name))), "existing-secret") {
			t.Fatalf("%s contains an inline credential", name)
		}
	}
}

func TestGenerateKubeconfigsIgnoresTokenPaths(t *testing.T) {
	for _, kind := range []string{"symlink", "directory"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "app.ci.token")
			if kind == "symlink" {
				if err := os.Symlink(filepath.Join(t.TempDir(), "missing.token"), path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			before, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := generate(t, exampleInput, dir); err != nil {
				t.Fatal(err)
			}
			after, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if !os.SameFile(before, after) || before.Mode() != after.Mode() || before.ModTime() != after.ModTime() {
				t.Fatal("token path was modified during generation")
			}
		})
	}
}

func TestGenerateKubeconfigsSharedServer(t *testing.T) {
	dir := t.TempDir()
	input := "alice,https://api.example.com,first,ci\nalice,https://api.example.com,second,ci"
	if err := generate(t, input, dir); err != nil {
		t.Fatal(err)
	}
	config, _ := readConfig(t, filepath.Join(dir, unifiedFilename))
	first, second := config.Contexts["first"].AuthInfo, config.Contexts["second"].AuthInfo
	if first == second || config.AuthInfos[first].TokenFile == config.AuthInfos[second].TokenFile {
		t.Fatal("contexts on the same server must retain distinct credentials")
	}
}

func TestGenerateKubeconfigsClientGoLoading(t *testing.T) {
	dir := t.TempDir()
	if err := generate(t, exampleInput, dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{unifiedFilename, "app.ci.yaml", "build01.yaml"} {
		t.Run(name, func(t *testing.T) {
			rules := &clientcmd.ClientConfigLoadingRules{ExplicitPath: filepath.Join(dir, name)}
			config, err := rules.Load()
			if err != nil {
				t.Fatal(err)
			}
			for contextName, context := range config.Contexts {
				if err := clientcmd.ConfirmUsable(*config, contextName); err != nil {
					t.Fatalf("context %s is not usable: %v", contextName, err)
				}
				want := filepath.Join(dir, contextName+".token")
				if got := config.AuthInfos[context.AuthInfo].TokenFile; got != want {
					t.Errorf("resolved tokenFile = %q, want %q", got, want)
				}
			}
			if name == unifiedFilename {
				if err := clientcmd.ConfirmUsable(*config, ""); !errors.Is(err, clientcmd.ErrNoContext) {
					t.Fatalf("unified config must require an explicit context, got %v", err)
				}
			} else if err := clientcmd.ConfirmUsable(*config, ""); err != nil {
				t.Fatalf("individual config must have a usable default context: %v", err)
			}
		})
	}
}

func TestGenerateKubeconfigsValidatesBeforeWriting(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprintf("existing=%t", existing), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "output")
			path := filepath.Join(dir, "app.ci.yaml")
			if existing {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("original config"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := generate(t, exampleInput+"\ninvalid", dir)
			if err == nil {
				t.Fatal("expected invalid input to fail")
			}
			if existing {
				if got := string(readFile(t, path)); got != "original config" {
					t.Fatalf("config modified on input error: %q", got)
				}
				entries, err := os.ReadDir(dir)
				if err != nil || len(entries) != 1 {
					t.Fatalf("unexpected output after input error: %v, %v", entries, err)
				}
			} else if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("output directory created on input error: %v", err)
			}
		})
	}
}

func TestGenerateKubeconfigsReplacesConfig(t *testing.T) {
	dir := t.TempDir()
	input := "alice,https://api.example.com,app.ci,new-namespace"
	path := filepath.Join(dir, "app.ci.yaml")
	if err := os.WriteFile(path, []byte("stale contents that should be replaced"), 0444); err != nil {
		t.Fatal(err)
	}
	if err := generate(t, input, dir); err != nil {
		t.Fatal(err)
	}
	config, _ := readConfig(t, path)
	if config.Contexts["app.ci"].Namespace != "new-namespace" {
		t.Fatalf("config was not replaced: %#v", config)
	}
	assertMode(t, path, 0600)
}

func TestGenerateKubeconfigsRejectsNonRegularFiles(t *testing.T) {
	for _, name := range []string{"app.ci.yaml", unifiedFilename} {
		for _, symlink := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/symlink=%t", name, symlink), func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, name)
				outside := filepath.Join(t.TempDir(), "untouched")
				if err := os.WriteFile(outside, []byte("do not overwrite"), 0600); err != nil {
					t.Fatal(err)
				}
				if symlink {
					if err := os.Symlink(outside, path); err != nil {
						t.Fatal(err)
					}
				} else if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
				err := generate(t, exampleInput, dir)
				if err == nil || !strings.Contains(err.Error(), "not a regular file") {
					t.Fatalf("expected non-regular file error, got %v", err)
				}
				if got := string(readFile(t, outside)); got != "do not overwrite" {
					t.Fatalf("file outside output directory was modified: %q", got)
				}
			})
		}
	}
}

func TestGenerateKubeconfigsInvalidOutputDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	err := generate(t, exampleInput, path)
	if err == nil || !strings.Contains(err.Error(), "create output directory") {
		t.Fatalf("expected output directory error, got %v", err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readConfig(t *testing.T, path string) (*clientcmdapi.Config, map[string]any) {
	t.Helper()
	data := readFile(t, path)
	config, err := clientcmd.Load(data)
	if err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	if err := clientcmd.Validate(*config); err != nil {
		t.Fatalf("invalid kubeconfig %s: %v", path, err)
	}
	var raw map[string]any
	if err := yaml.UnmarshalStrict(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, user := range raw["users"].([]any) {
		auth := user.(map[string]any)["user"].(map[string]any)
		if _, exists := auth["token"]; exists {
			t.Fatalf("%s contains an inline token", path)
		}
	}
	return config, raw
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s: mode %04o, want %04o", path, got, want)
	}
}
