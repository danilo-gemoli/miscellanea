package clusterinfo

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

func contextConfig(t *testing.T, names ...string) string {
	t.Helper()
	config := clientcmdapi.NewConfig()
	for _, name := range names {
		config.Contexts[name] = &clientcmdapi.Context{}
	}
	path := filepath.Join(t.TempDir(), "contexts.yaml")
	if err := clientcmd.WriteToFile(*config, path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCollectParallel(t *testing.T) {
	const count = workers*2 + 3
	names := make([]string, count)
	for i := range names {
		names[i] = fmt.Sprintf("context-%02d", count-i-1)
	}
	path := contextConfig(t, names...)
	// GCP contexts must not attempt to read AWS config.
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "missing"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started, release := make(chan string, count), make(chan struct{})
	var active, calls atomic.Int32
	lookup := func(ctx context.Context, gotPath, name string) (Cloud, error) {
		calls.Add(1)
		if gotPath != path {
			return Cloud{}, fmt.Errorf("path = %q, want %q", gotPath, path)
		}
		n := active.Add(1)
		defer active.Add(-1)
		if n > workers {
			return Cloud{}, fmt.Errorf("too many workers: %d", n)
		}
		started <- name
		select {
		case <-release:
			return Cloud{GCP: &GCP{ProjectID: "project-" + name}}, nil
		case <-ctx.Done():
			return Cloud{}, ctx.Err()
		}
	}
	type result struct {
		info *Info
		err  error
	}
	done := make(chan result, 1)
	go func() {
		info, err := collect(ctx, path, lookup)
		done <- result{info, err}
	}()
	for range workers {
		select {
		case <-started:
		case got := <-done:
			t.Fatalf("collection stopped before all workers started: %v", got.err)
		case <-ctx.Done():
			t.Fatal("contexts were not processed concurrently")
		}
	}
	close(release)
	got := <-done
	if got.err != nil || got.info == nil {
		t.Fatalf("collect() failed: %v", got.err)
	}
	if calls.Load() != count || len(got.info.Clusters) != count {
		t.Fatalf("processed %d calls and %d clusters; want %d", calls.Load(), len(got.info.Clusters), count)
	}
	for i, cluster := range got.info.Clusters {
		name := fmt.Sprintf("context-%02d", i)
		if cluster.Name != name || cluster.Kube != (Kube{Kubeconfig: path, Context: name}) || cluster.Bash != (Bash{}) {
			t.Fatalf("unexpected cluster: %#v", cluster)
		}
		if cluster.Cloud.AWS != nil || cluster.Cloud.GCP == nil || cluster.Cloud.GCP.ProjectID != "project-"+name {
			t.Fatalf("unexpected cloud: %#v", cluster.Cloud)
		}
	}
}

func TestCollectContinuesAfterErrors(t *testing.T) {
	path := contextConfig(t, "zeta", "beta", "alpha")
	var calls atomic.Int32
	info, err := collect(t.Context(), path, func(_ context.Context, _, name string) (Cloud, error) {
		calls.Add(1)
		if name != "beta" {
			return Cloud{}, fmt.Errorf("failed %s", name)
		}
		return Cloud{GCP: &GCP{ProjectID: "project"}}, nil
	})
	if info == nil || calls.Load() != 3 || err != nil {
		t.Fatalf("collect() = %#v, %v; calls = %d", info, err, calls.Load())
	}
	if len(info.Clusters) != 3 || len(info.Warnings) != 2 {
		t.Fatalf("expected all three contexts and two warnings: %#v", info)
	}
	for i, name := range []string{"alpha", "beta", "zeta"} {
		if info.Clusters[i].Name != name || info.Clusters[i].Kube.Context != name {
			t.Fatalf("missing metadata for context %q", name)
		}
	}
	if want := "context \"alpha\": failed alpha\ncontext \"zeta\": failed zeta"; errors.Join(info.Warnings...).Error() != want {
		t.Fatalf("warnings = %v, want %q", info.Warnings, want)
	}
	if info.Clusters[0].Cloud != (Cloud{}) || info.Clusters[1].Cloud.GCP == nil || info.Clusters[2].Cloud != (Cloud{}) {
		t.Fatalf("unexpected cloud metadata: %#v", info.Clusters)
	}
}

func TestCollectKeepsAWSAccountWhenProfileFails(t *testing.T) {
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(t.TempDir(), "missing"))
	info, err := collect(t.Context(), contextConfig(t, "aws"), func(context.Context, string, string) (Cloud, error) {
		return Cloud{AWS: &AWS{AccountID: "012345670123"}}, nil
	})
	if err != nil || info == nil {
		t.Fatalf("collect() failed: %v", err)
	}
	if len(info.Warnings) != 1 || !strings.Contains(info.Warnings[0].Error(), "read AWS config") {
		t.Fatalf("expected profile warning, got %v", info.Warnings)
	}
	cloud := info.Clusters[0].Cloud
	if cloud.AWS == nil || cloud.AWS.AccountID != "012345670123" || cloud.AWS.CLI != (AWSCLI{}) {
		t.Fatalf("AWS account was discarded: %#v", cloud)
	}
}

func TestCollectInputErrors(t *testing.T) {
	_, err := Collect(t.Context(), filepath.Join(t.TempDir(), "missing"))
	if err == nil || !strings.Contains(err.Error(), "load kubeconfig") {
		t.Fatalf("expected load error, got %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Collect(ctx, "unused"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	info, err := Collect(t.Context(), contextConfig(t))
	if err != nil || info.Clusters == nil || len(info.Clusters) != 0 {
		t.Fatalf("empty kubeconfig = %#v, %v", info, err)
	}
}
