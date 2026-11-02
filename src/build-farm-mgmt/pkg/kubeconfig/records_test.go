package kubeconfig

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestReadClusterRecords(t *testing.T) {
	input := "\n alice , https://api.example.com:6443 , app.ci , ci \r\n\r\n" +
		"\"user,with,commas\",https://api.build01.example.com:6443,build01,"
	got, err := readClusterRecords(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	want := []clusterRecord{
		{User: "alice", Server: "https://api.example.com:6443", Context: "app.ci", Namespace: "ci"},
		{User: "user,with,commas", Server: "https://api.build01.example.com:6443", Context: "build01"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("records = %#v, want %#v", got, want)
	}
}

func TestInvalidClusterRecords(t *testing.T) {
	for _, tt := range []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "", "empty"},
		{"blank lines", "\n\r\n", "empty"},
		{"too few fields", "alice,https://api.example.com,app.ci", "wrong number of fields"},
		{"too many fields", "alice,https://api.example.com,app.ci,ci,extra", "wrong number of fields"},
		{"invalid quoting", "\"alice,https://api.example.com,app.ci,ci", "read cluster list"},
		{"empty user", ",https://api.example.com,app.ci,ci", "line 1: user"},
		{"empty server", "alice,,app.ci,ci", "server"},
		{"missing scheme", "alice,api.example.com,app.ci,ci", "server"},
		{"invalid scheme", "alice,ftp://api.example.com,app.ci,ci", "server"},
		{"missing hostname", "alice,https:///path,app.ci,ci", "server"},
		{"invalid port", "alice,https://api.example.com:bad,app.ci,ci", "server"},
		{"invalid URL", "alice,https://%host,app.ci,ci", "server"},
		{"server credentials", "alice,https://user:password@api.example.com,app.ci,ci", "server"},
		{"server query", "alice,https://api.example.com?token=secret,app.ci,ci", "server"},
		{"server fragment", "alice,https://api.example.com#secret,app.ci,ci", "server"},
		{"empty context", "alice,https://api.example.com,,ci", "context"},
		{"dot context", "alice,https://api.example.com,.,ci", "context"},
		{"dot dot context", "alice,https://api.example.com,..,ci", "context"},
		{"path traversal", "alice,https://api.example.com,../escape,ci", "context"},
		{"absolute path", "alice,https://api.example.com,/escape,ci", "context"},
		{"backslash", "alice,https://api.example.com,..\\escape,ci", "context"},
		{"control character", "alice,https://api.example.com,app\x00ci,ci", "context"},
		{"reserved context", "alice,https://api.example.com,test-platform-kubeconfig,ci", "conflicts"},
		{"duplicate context", "alice,https://api.example.com,app.ci,ci\n\nbob,https://other.example.com,app.ci,ci", "line 3: duplicate context"},
		{"line number", "\n\n,https://api.example.com,app.ci,ci", "line 3: user"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := readClusterRecords(strings.NewReader(tt.input))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("expected error containing %q, got %v", tt.want, err)
			}
		})
	}
}

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestReadClusterRecordsIOError(t *testing.T) {
	want := errors.New("input failed")
	_, err := readClusterRecords(failingReader{want})
	if !errors.Is(err, want) {
		t.Fatalf("expected input error, got %v", err)
	}
}
