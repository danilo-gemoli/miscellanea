// Package clusterinfo collects build-farm cluster and cloud metadata.
package clusterinfo

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/fileutil"
)

// Info is a cluster information document.
type Info struct {
	Clusters []Cluster `json:"clusters" yaml:"clusters"`
	// Warnings describe individual context failures, not fatal collection errors.
	Warnings []error `json:"-" yaml:"-"`
}

// Cluster describes a kubeconfig context and its hosting cloud account.
type Cluster struct {
	Name  string `json:"name" yaml:"name"`
	Kube  Kube   `json:"kube" yaml:"kube"`
	Cloud Cloud  `json:"cloud,omitzero" yaml:"cloud,omitempty"`
	Bash  Bash   `json:"bash" yaml:"bash"`
}

// Kube identifies the original kubeconfig and context, without credentials.
type Kube struct {
	Kubeconfig string `json:"kubeconfig" yaml:"kubeconfig"`
	Context    string `json:"context" yaml:"context"`
}

// Cloud contains at most one supported provider; it is empty if discovery fails.
type Cloud struct {
	AWS *AWS `json:"aws,omitempty" yaml:"aws,omitempty"`
	GCP *GCP `json:"gcp,omitempty" yaml:"gcp,omitempty"`
}

// AWS describes an account and the local AWS CLI profile used to access it.
type AWS struct {
	AccountID string `json:"account-id" yaml:"account-id"`
	CLI       AWSCLI `json:"cli,omitzero" yaml:"cli,omitempty"`
}

// AWSCLI identifies a profile in an AWS CLI configuration file.
type AWSCLI struct {
	Config  string `json:"config" yaml:"config"`
	Profile string `json:"profile" yaml:"profile"`
}

// GCP identifies the project hosting a cluster.
type GCP struct {
	ProjectID string `json:"project-id" yaml:"project-id"`
}

// Bash reserves per-tool shell function names for the user to populate.
type Bash struct {
	OCFunc     string `json:"oc-func" yaml:"oc-func"`
	AWSFunc    string `json:"aws-func" yaml:"aws-func"`
	GCloudFunc string `json:"gcloud-func" yaml:"gcloud-func"`
}

const workers = 8

// Generate updates outputPath with the metadata that can be discovered, keeping
// existing fields when no update is available. Context failures are logged but
// are not fatal. With no outputPath, it writes YAML with warning comments to
// stdout. Input, output, and cancellation errors remain fatal.
func Generate(ctx context.Context, kubeconfigPath, outputPath string, stdout io.Writer, logger *zap.Logger) error {
	document, err := readDocument(outputPath)
	if err != nil {
		return err
	}
	info, err := Collect(ctx, kubeconfigPath)
	if err != nil {
		return err
	}
	if outputPath != "" {
		logWarnings(logger, info.Warnings)
	}
	data, err := updateDocument(document, info)
	if err != nil {
		return fmt.Errorf("encode cluster information: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if outputPath == "" {
		data = append(warningComments(info.Warnings), data...)
		if _, err := stdout.Write(data); err != nil {
			return fmt.Errorf("write cluster information to stdout: %w", err)
		}
		return nil
	}
	if err := fileutil.WritePrivate(outputPath, data); err != nil {
		return fmt.Errorf("save cluster information: %w", err)
	}
	logger.Info("cluster information written", zap.String("path", outputPath), zap.Int("contexts", len(info.Clusters)))
	return nil
}

// Collect inspects every context in a single kubeconfig, in parallel. It does not
// resolve credentials itself or modify the input. Every context is included,
// even if only its kube stanza can be populated. Results and warnings are ordered
// by context name, independently of job completion order.
func Collect(ctx context.Context, kubeconfigPath string) (*Info, error) {
	return collect(ctx, kubeconfigPath, cloudID)
}

type cloudLookup func(context.Context, string, string) (Cloud, error)

func collect(ctx context.Context, kubeconfigPath string, lookup cloudLookup) (*Info, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	config, err := clientcmd.LoadFromFile(kubeconfigPath)
	if err != nil {
		return nil, fmt.Errorf("load kubeconfig %q: %w", kubeconfigPath, err)
	}
	names := slices.Sorted(maps.Keys(config.Contexts))
	info := &Info{Clusters: make([]Cluster, len(names))}
	failures := make([]error, len(names))
	var profiles awsProfiles
	jobs := make(chan int)
	var group sync.WaitGroup
	for range min(workers, len(names)) {
		group.Go(func() {
			for i := range jobs {
				cloud, err := lookupContext(ctx, kubeconfigPath, names[i], lookup, &profiles)
				if err != nil {
					failures[i] = fmt.Errorf("context %q: %w", names[i], err)
				}
				info.Clusters[i] = Cluster{
					Name: names[i], Kube: Kube{Kubeconfig: kubeconfigPath, Context: names[i]}, Cloud: cloud,
				}
			}
		})
	}
	for i := range names {
		jobs <- i
	}
	close(jobs)
	group.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, err := range failures {
		if err != nil {
			info.Warnings = append(info.Warnings, err)
		}
	}
	return info, nil
}

func logWarnings(logger *zap.Logger, warnings []error) {
	for _, err := range warnings {
		logger.Warn("cluster information incomplete", zap.Error(err))
	}
}

// Keep stdout machine-readable while still reporting every context failure.
func warningComments(warnings []error) []byte {
	if len(warnings) == 0 {
		return nil
	}
	var logs, comments bytes.Buffer
	logger := zap.New(zapcore.NewCore(zapcore.NewJSONEncoder(zap.NewProductionEncoderConfig()), zapcore.AddSync(&logs), zap.WarnLevel))
	logWarnings(logger, warnings)
	for line := range strings.SplitSeq(strings.TrimSuffix(logs.String(), "\n"), "\n") {
		fmt.Fprintf(&comments, "# %s\n", line)
	}
	return comments.Bytes()
}

func lookupContext(ctx context.Context, path, name string, lookup cloudLookup, profiles *awsProfiles) (Cloud, error) {
	if err := ctx.Err(); err != nil {
		return Cloud{}, err
	}
	cloud, err := lookup(ctx, path, name)
	if err != nil {
		return Cloud{}, err
	}
	if cloud.AWS != nil {
		cloud.AWS.CLI, err = profiles.find(cloud.AWS.AccountID)
	}
	return cloud, err
}
