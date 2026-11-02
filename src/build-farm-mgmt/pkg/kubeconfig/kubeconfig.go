// Package kubeconfig generates test-platform kubeconfigs with external token references.
package kubeconfig

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"go.uber.org/zap"
	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/yaml"
)

const unifiedFilename = "test-platform-kubeconfig.yaml"

// Generate reads CSV records from input and writes unified and per-context
// kubeconfigs to outputDir. Token files are referenced but never created or
// modified. All input is validated before any files are written.
// The logger must be non-nil; use zap.NewNop to disable event logging.
func Generate(input io.Reader, outputDir string, logger *zap.Logger) error {
	// Validate the entire input before creating or replacing any output files.
	records, err := readClusterRecords(input)
	if err != nil {
		return err
	}
	logger.Info("generating kubeconfigs", zap.String("output_dir", outputDir), zap.Int("contexts", len(records)))
	if err := os.MkdirAll(outputDir, 0700); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	for _, record := range records {
		contextLogger := logger.With(zap.String("context", record.Context))
		config := makeKubeconfig([]clusterRecord{record}, record.Context)
		path := filepath.Join(outputDir, record.configFilename())
		if err := writeKubeconfig(path, config); err != nil {
			return err
		}
		contextLogger.Info("kubeconfig written", zap.String("path", path))
	}
	path := filepath.Join(outputDir, unifiedFilename)
	if err := writeKubeconfig(path, makeKubeconfig(records, "")); err != nil {
		return err
	}
	logger.Info("kubeconfig generation completed", zap.String("path", path), zap.Int("contexts", len(records)))
	return nil
}

func makeKubeconfig(records []clusterRecord, currentContext string) *clientcmdapi.Config {
	config := clientcmdapi.NewConfig()
	config.CurrentContext = currentContext
	for _, record := range records {
		// Scope credentials to the context, even when records share a server and user.
		user := record.User + "/" + record.Context
		config.Clusters[record.Context] = &clientcmdapi.Cluster{Server: record.Server}
		config.Contexts[record.Context] = &clientcmdapi.Context{
			Cluster: record.Context, Namespace: record.Namespace, AuthInfo: user,
		}
		config.AuthInfos[user] = &clientcmdapi.AuthInfo{TokenFile: record.tokenFilename()}
	}
	return config
}

func writeKubeconfig(path string, config *clientcmdapi.Config) error {
	data, err := clientcmd.Write(*config)
	if err != nil {
		return fmt.Errorf("encode kubeconfig %q: %w", path, err)
	}
	if config.CurrentContext == "" {
		// client-go emits current-context even when empty. The unified output
		// explicitly requires the field to be absent, not merely unset.
		var document map[string]any
		if err := yaml.Unmarshal(data, &document); err != nil {
			return fmt.Errorf("decode kubeconfig %q: %w", path, err)
		}
		delete(document, "current-context")
		data, err = yaml.Marshal(document)
		if err != nil {
			return fmt.Errorf("encode unified kubeconfig %q: %w", path, err)
		}
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("kubeconfig %q is not a regular file", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect kubeconfig %q: %w", path, err)
	}
	// Write to a private temporary file, then atomically replace the config so
	// interrupted writes cannot leave a truncated kubeconfig behind.
	file, err := os.CreateTemp(filepath.Dir(path), ".kubeconfig-*")
	if err != nil {
		return fmt.Errorf("create temporary kubeconfig: %w", err)
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write kubeconfig %q: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close kubeconfig %q: %w", path, err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("replace kubeconfig %q: %w", path, err)
	}
	return nil
}
