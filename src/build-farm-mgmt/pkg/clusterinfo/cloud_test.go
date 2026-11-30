package clusterinfo

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseCloudID(t *testing.T) {
	for _, tt := range []struct {
		name, output, wantError string
		want                    Cloud
	}{
		{name: "aws", output: "aws-account-id: 320297955214\n", want: Cloud{AWS: &AWS{AccountID: "320297955214"}}},
		{name: "leading zeros", output: "aws-account-id: 012345670123\n", want: Cloud{AWS: &AWS{AccountID: "012345670123"}}},
		{name: "quoted aws", output: `aws-account-id: "000000000001"`, want: Cloud{AWS: &AWS{AccountID: "000000000001"}}},
		{name: "gcp", output: "gcp-project-id: openshift-ci-build-farm\n", want: Cloud{GCP: &GCP{ProjectID: "openshift-ci-build-farm"}}},
		{name: "json", output: `{"gcp-project-id":"test-project"}`, want: Cloud{GCP: &GCP{ProjectID: "test-project"}}},
		{name: "empty", wantError: "exactly one"},
		{name: "both", output: "aws-account-id: 320297955214\ngcp-project-id: project\n", wantError: "exactly one"},
		{name: "short aws", output: "aws-account-id: 123", wantError: "invalid AWS account ID"},
		{name: "invalid aws", output: "aws-account-id: abcdefghijkl", wantError: "invalid AWS account ID"},
		{name: "empty gcp", output: `gcp-project-id: " "`, wantError: "empty GCP project ID"},
		{name: "unknown provider", output: "azure-subscription-id: test", wantError: "parse cloudid output"},
		{name: "malformed", output: "aws-account-id: [", wantError: "parse cloudid output"},
		{name: "duplicate key", output: "gcp-project-id: first\ngcp-project-id: second", wantError: "parse cloudid output"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCloudID([]byte(tt.output))
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("expected error containing %q, got %v", tt.wantError, err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parseCloudID() = %#v, %v; want %#v", got, err, tt.want)
			}
		})
	}
}
