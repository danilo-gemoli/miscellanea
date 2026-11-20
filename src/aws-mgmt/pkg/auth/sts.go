package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"time"
)

// Credentials is AWS credential_process JSON, including the STS expiration.
type Credentials struct {
	Version         int       `json:"Version"`
	AccessKeyID     string    `json:"AccessKeyId"`
	SecretAccessKey string    `json:"SecretAccessKey"`
	SessionToken    string    `json:"SessionToken"`
	Expiration      time.Time `json:"Expiration"`
}

var awsErrorCode = regexp.MustCompile(`An error occurred \(([A-Za-z0-9_.-]+)\)`)

func assumeRole(ctx context.Context, executable, assertionFile, region string, role role) (Credentials, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "sts", "assume-role-with-saml",
		"--role-arn", role.ARN, "--principal-arn", role.PrincipalARN,
		"--saml-assertion", "file://"+assertionFile, "--region", region,
		"--no-sign-request", "--query", "Credentials", "--output", "json")
	cmd.Env = append(os.Environ(), "AWS_PAGER=", "AWS_CLI_AUTO_PROMPT=off")
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Credentials{}, ctx.Err()
		}
		// AWS CLI diagnostics can echo request data. Retain only the error code,
		// never the raw stderr, assertion, or credential values.
		if match := awsErrorCode.FindStringSubmatch(stderr.String()); match != nil {
			return Credentials{}, fmt.Errorf("AWS STS %s: %w", match[1], err)
		}
		return Credentials{}, fmt.Errorf("run aws sts assume-role-with-saml: %w", err)
	}
	var credentials Credentials
	if err := json.Unmarshal(stdout.Bytes(), &credentials); err != nil {
		return Credentials{}, errors.New("AWS STS returned invalid credential JSON")
	}
	if credentials.AccessKeyID == "" || credentials.SecretAccessKey == "" || credentials.SessionToken == "" || !credentials.Expiration.After(time.Now()) {
		return Credentials{}, errors.New("AWS STS returned incomplete or expired credentials")
	}
	credentials.Version = 1
	return credentials, nil
}
