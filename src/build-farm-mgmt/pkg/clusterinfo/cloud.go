package clusterinfo

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v2"
)

var accountIDPattern = regexp.MustCompile(`^[0-9]{12}$`)

func cloudID(ctx context.Context, path, name string) (Cloud, error) {
	cli, err := exec.LookPath("oc")
	if err != nil {
		cli, err = exec.LookPath("kubectl")
		if err != nil {
			return Cloud{}, fmt.Errorf("cloudid requires oc or kubectl on PATH: %w", err)
		}
	}
	cmd := exec.CommandContext(ctx, cli, "cloudid", "--kubeconfig", path, "--context", name)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Cloud{}, ctx.Err()
		}
		return Cloud{}, fmt.Errorf("run cloudid: %w (stderr: %s)", err, strings.TrimSpace(stderr.String()))
	}
	return parseCloudID(stdout.Bytes())
}

func parseCloudID(data []byte) (Cloud, error) {
	var id struct {
		AWS *string `yaml:"aws-account-id"`
		GCP *string `yaml:"gcp-project-id"`
	}
	// Decode directly into strings: a YAML-to-JSON conversion would interpret
	// unquoted account IDs beginning with zero as octal numbers.
	if err := yaml.UnmarshalStrict(data, &id); err != nil {
		return Cloud{}, fmt.Errorf("parse cloudid output: %w", err)
	}
	if (id.AWS == nil) == (id.GCP == nil) {
		return Cloud{}, fmt.Errorf("cloudid must return exactly one of aws-account-id or gcp-project-id")
	}
	if id.AWS != nil {
		accountID := strings.TrimSpace(*id.AWS)
		if !accountIDPattern.MatchString(accountID) {
			return Cloud{}, fmt.Errorf("cloudid returned an invalid AWS account ID")
		}
		return Cloud{AWS: &AWS{AccountID: accountID}}, nil
	}
	projectID := strings.TrimSpace(*id.GCP)
	if projectID == "" {
		return Cloud{}, fmt.Errorf("cloudid returned an empty GCP project ID")
	}
	return Cloud{GCP: &GCP{ProjectID: projectID}}, nil
}
