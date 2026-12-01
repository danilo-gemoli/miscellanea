package clusterinfo

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Keep the YAML tree, rather than decoding into Info, so user-defined fields,
// comments, and scalar values survive updates without lossy type conversions.
func readDocument(path string) (*yaml.Node, error) {
	if path != "" {
		document, err := loadDocument(path)
		if !errors.Is(err, os.ErrNotExist) {
			return document, err
		}
	}
	return emptyDocument(), nil
}

func emptyDocument() *yaml.Node {
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
}

// Load reads the metadata written by info, ignoring user-defined fields.
func Load(path string) (*Info, error) {
	doc, err := loadDocument(path)
	if err != nil {
		return nil, err
	}
	var info Info
	if err := doc.Decode(&info); err != nil {
		return nil, fmt.Errorf("decode cluster information %q: %w", path, err)
	}
	if info.Clusters == nil {
		return nil, fmt.Errorf("cluster information %q must contain a clusters sequence", path)
	}
	return &info, nil
}

func loadDocument(path string) (*yaml.Node, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read cluster information %q: %w", path, err)
	}
	document := emptyDocument()
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(document); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("parse cluster information %q: %w", path, err)
	}
	if document.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("cluster information %q must be a YAML mapping", path)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("cluster information %q must contain a single YAML document", path)
	}
	// Decode once for validation, including duplicate mapping keys. Only the
	// original tree is subsequently modified and encoded.
	var validation map[string]any
	if err := document.Decode(&validation); err != nil {
		return nil, fmt.Errorf("validate cluster information %q: %w", path, err)
	}
	if _, err := clusterEntries(document.Content[0]); err != nil {
		return nil, fmt.Errorf("validate cluster information %q: %w", path, err)
	}
	return document, nil
}

func updateDocument(document *yaml.Node, info *Info) ([]byte, error) {
	root := document.Content[0]
	entries, err := clusterEntries(root)
	if err != nil {
		return nil, err
	}
	clusters := mappingValue(root, "clusters")
	if clusters == nil {
		clusters = &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		root.Content = append(root.Content, scalar("clusters"), clusters)
	}
	for _, cluster := range info.Clusters {
		var patch yaml.Node
		if err := patch.Encode(cluster); err != nil {
			return nil, err
		}
		entry := entries[cluster.Name]
		if entry == nil {
			clusters.Content = append(clusters.Content, &patch)
			entries[cluster.Name] = &patch
			continue
		}
		// The empty function names are placeholders, not discovered metadata.
		// Existing shell settings, including null/empty values, belong to the user.
		if mappingValue(entry, "bash") != nil {
			removeMappingKey(&patch, "bash")
		}
		if cloud := mappingValue(&patch, "cloud"); cloud != nil {
			if existingCloud := mappingValue(entry, "cloud"); existingCloud != nil && existingCloud.Kind == yaml.MappingNode {
				// Cloud keys represent mutually exclusive providers. Keep custom
				// fields for the detected provider, but remove stale providers.
				provider := cloud.Content[0].Value
				for i := len(existingCloud.Content) - 2; i >= 0; i -= 2 {
					if existingCloud.Content[i].Value != provider {
						existingCloud.Content = slices.Delete(existingCloud.Content, i, i+2)
					}
				}
			}
		}
		mergeMapping(entry, &patch)
	}
	slices.SortStableFunc(clusters.Content, func(a, b *yaml.Node) int {
		return strings.Compare(mappingValue(a, "name").Value, mappingValue(b, "name").Value)
	})
	var output bytes.Buffer
	encoder := yaml.NewEncoder(&output)
	encoder.SetIndent(2)
	if err := encoder.Encode(document); err != nil {
		return nil, err
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func clusterEntries(root *yaml.Node) (map[string]*yaml.Node, error) {
	entries := make(map[string]*yaml.Node)
	clusters := mappingValue(root, "clusters")
	if clusters == nil {
		return entries, nil
	}
	if clusters.Kind != yaml.SequenceNode {
		return nil, errors.New("clusters must be a YAML sequence")
	}
	for _, entry := range clusters.Content {
		if entry.Kind != yaml.MappingNode {
			return nil, errors.New("each cluster must be a YAML mapping")
		}
		name := mappingValue(entry, "name")
		if name == nil || name.Kind != yaml.ScalarNode || name.Tag != "!!str" || strings.TrimSpace(name.Value) == "" {
			return nil, errors.New("each cluster must have a non-empty string name")
		}
		if entries[name.Value] != nil {
			return nil, fmt.Errorf("duplicate cluster name %q", name.Value)
		}
		entries[name.Value] = entry
	}
	return entries, nil
}

func mappingValue(node *yaml.Node, key string) *yaml.Node {
	if node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

func scalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func removeMappingKey(node *yaml.Node, key string) {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content = slices.Delete(node.Content, i, i+2)
			return
		}
	}
}

func mergeMapping(target, patch *yaml.Node) {
	for i := 0; i < len(patch.Content); i += 2 {
		key, value := patch.Content[i], patch.Content[i+1]
		existing := mappingValue(target, key.Value)
		if existing == nil {
			target.Content = append(target.Content, key, value)
		} else if existing.Kind == yaml.MappingNode && value.Kind == yaml.MappingNode {
			mergeMapping(existing, value)
		} else {
			// Keep comments attached to a refreshed scalar or stanza.
			value.HeadComment, value.LineComment, value.FootComment = existing.HeadComment, existing.LineComment, existing.FootComment
			*existing = *value
		}
	}
}
