package kubeconfig

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"unicode"
)

type clusterRecord struct {
	User      string
	Server    string
	Context   string
	Namespace string
}

func (r clusterRecord) configFilename() string { return r.Context + ".yaml" }
func (r clusterRecord) tokenFilename() string  { return r.Context + ".token" }

func readClusterRecords(input io.Reader) ([]clusterRecord, error) {
	reader := csv.NewReader(input)
	reader.FieldsPerRecord = 4
	reader.TrimLeadingSpace = true
	var records []clusterRecord
	seen := make(map[string]int)
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read cluster list: %w", err)
		}
		line, _ := reader.FieldPos(0)
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		record := clusterRecord{
			User: fields[0], Server: fields[1], Context: fields[2], Namespace: fields[3],
		}
		if err := record.validate(); err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		if previous, exists := seen[record.Context]; exists {
			return nil, fmt.Errorf("line %d: duplicate context %q (first seen on line %d)", line, record.Context, previous)
		}
		seen[record.Context] = line
		records = append(records, record)
	}
	if len(records) == 0 {
		return nil, errors.New("cluster list is empty")
	}
	return records, nil
}

func (r clusterRecord) validate() error {
	if r.User == "" {
		return errors.New("user must not be empty")
	}
	server, err := url.Parse(r.Server)
	if err != nil || (server.Scheme != "https" && server.Scheme != "http") || server.Hostname() == "" {
		return errors.New("server must be an http(s) URL with a hostname")
	}
	if server.User != nil || server.RawQuery != "" || server.Fragment != "" {
		return errors.New("server URL must not contain credentials, a query, or a fragment")
	}
	if r.Context == "" || r.Context == "." || r.Context == ".." || strings.ContainsAny(r.Context, `/\`) || strings.ContainsFunc(r.Context, unicode.IsControl) {
		return errors.New("context must be a nonempty filename without path separators or control characters")
	}
	if r.configFilename() == unifiedFilename {
		return fmt.Errorf("context %q conflicts with the unified kubeconfig filename", r.Context)
	}
	return nil
}
