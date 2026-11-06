package kubeconfig

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// ListContexts reads YAML, JSON, and extensionless kubeconfigs directly in dir.
// It returns unique context names in alphabetical order across all files.
// It does not resolve credentials or contact clusters.
func ListContexts(dir string) ([]string, error) {
	configs, err := loadConfigs(dir)
	if err != nil {
		return nil, err
	}
	contexts := make(map[string]struct{})
	for _, config := range configs {
		for name := range config.Contexts {
			contexts[name] = struct{}{}
		}
	}
	return slices.Sorted(maps.Keys(contexts)), nil
}

func loadConfigs(dir string) ([]*clientcmdapi.Config, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve kubeconfig directory: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read kubeconfig directory %q: %w", dir, err)
	}
	var configs []*clientcmdapi.Config
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case "", ".yaml", ".yml", ".json":
		default:
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("inspect kubeconfig %q: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			continue
		}
		config, err := clientcmd.LoadFromFile(path)
		if err != nil {
			return nil, fmt.Errorf("load kubeconfig %q: %w", path, err)
		}
		if err := clientcmd.ResolveLocalPaths(config); err != nil {
			return nil, fmt.Errorf("resolve paths in kubeconfig %q: %w", path, err)
		}
		configs = append(configs, config)
	}
	return configs, nil
}
