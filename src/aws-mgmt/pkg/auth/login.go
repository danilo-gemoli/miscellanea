// Package auth exchanges a saved Red Hat SSO session for AWS role credentials.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"go.uber.org/zap"
)

const (
	DefaultRegion    = "us-east-1"
	DefaultOutputDir = "/tmp/aws-test-platform-creds"
	launchURL        = "https://auth.redhat.com/auth/realms/EmployeeIDP/protocol/saml/clients/itaws"
	signinURL        = "https://signin.aws.amazon.com/saml"
	parallelism      = 4
)

// Options configures login. Empty values select the documented defaults.
type Options struct {
	Cookies, Region, OutputDir string
}

type loginJob struct {
	account account
	role    role
}

// Login discovers accounts and saves each offered role's credentials. Individual
// failures are aggregated after all roles are attempted; successful files remain.
// logger must be non-nil. RH authentication is supplied through the cookie file.
func Login(ctx context.Context, options Options, logger *zap.Logger) error {
	if options.Region == "" {
		options.Region = DefaultRegion
	}
	if options.OutputDir == "" {
		options.OutputDir = DefaultOutputDir
	}
	client, err := newHTTPClient(options.Cookies)
	if err != nil {
		return err
	}
	executable, err := exec.LookPath("aws")
	if err != nil {
		return fmt.Errorf("find AWS CLI on PATH: %w", err)
	}
	logger.Info("requesting AWS SAML assertion")
	page, err := requestPage(ctx, client, http.MethodGet, launchURL, nil)
	if err != nil {
		return fmt.Errorf("visit RH AWS application: %w", err)
	}
	assertion := samlAssertion(page)
	if assertion == "" {
		return errors.New("missing SAMLResponse; refresh RH SSO cookies with rh-sso login")
	}
	roles, err := parseRoles(assertion)
	if err != nil {
		return err
	}
	// Use AWS's known endpoint rather than trusting an arbitrary form action.
	page, err = requestPage(ctx, client, http.MethodPost, signinURL,
		url.Values{"SAMLResponse": {assertion}})
	if err != nil {
		return fmt.Errorf("retrieve AWS accounts: %w", err)
	}
	accounts, err := parseAccounts(page)
	if err != nil {
		return err
	}
	var jobs []loginJob
	var discoveryErrors []error
	for _, account := range accounts {
		count := 0
		for _, role := range roles {
			if role.AccountID == account.ID {
				jobs = append(jobs, loginJob{account: account, role: role})
				count++
			}
		}
		logger.Info("discovered AWS account", zap.String("account", account.Name), zap.String("account_id", account.ID), zap.Int("roles", count))
		if count == 0 {
			discoveryErrors = append(discoveryErrors, fmt.Errorf("no SAML roles for account %s (%s)", account.Name, account.ID))
		}
	}
	if len(jobs) == 0 {
		return errors.Join(discoveryErrors...)
	}
	filenames := make(map[string]string, len(jobs))
	for _, job := range jobs {
		profileName := job.profileName()
		if !profileNamePattern.MatchString(profileName) {
			return fmt.Errorf("invalid AWS profile name %q derived from account %s and role %s", profileName, job.account.ID, job.role.ARN)
		}
		name := profileName + ".token"
		if previous, ok := filenames[name]; ok {
			return fmt.Errorf("token filename %q is shared by roles %s and %s", name, previous, job.role.ARN)
		}
		filenames[name] = job.role.ARN
	}
	// AWS CLI versions differ in stdin support. A private file also keeps the
	// assertion out of process arguments. All workers read the same assertion.
	dir, err := os.MkdirTemp("", "aws-mgmt-assertion-")
	if err != nil {
		return fmt.Errorf("create assertion directory: %w", err)
	}
	defer os.RemoveAll(dir)
	assertionFile := filepath.Join(dir, "assertion.b64")
	if err := os.WriteFile(assertionFile, []byte(assertion), 0600); err != nil {
		return fmt.Errorf("write temporary assertion: %w", err)
	}
	queue := make(chan int, len(jobs))
	for i := range jobs {
		queue <- i
	}
	close(queue)
	results := make([]error, len(jobs))
	var workers sync.WaitGroup
	for range min(parallelism, len(jobs)) {
		workers.Go(func() {
			for i := range queue {
				job := jobs[i]
				jobLogger := logger.With(zap.String("account", job.account.Name), zap.String("account_id", job.account.ID), zap.String("role_arn", job.role.ARN), zap.String("profile", job.profileName()))
				if err := loginRole(ctx, executable, assertionFile, options, job, jobLogger); err != nil {
					results[i] = fmt.Errorf("role %s: %w", job.role.ARN, err)
					jobLogger.Error("AWS role login failed", zap.Error(err))
				}
			}
		})
	}
	workers.Wait()
	succeeded := 0
	for _, err := range results {
		if err == nil {
			succeeded++
		}
	}
	logger.Info("AWS login completed", zap.Int("saved", succeeded), zap.Int("failed", len(jobs)-succeeded+len(discoveryErrors)))
	return errors.Join(append(discoveryErrors, results...)...)
}

func loginRole(ctx context.Context, executable, assertionFile string, options Options, job loginJob, logger *zap.Logger) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	logger.Info("requesting temporary AWS credentials")
	credentials, err := assumeRole(ctx, executable, assertionFile, options.Region, job.role)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(credentials, "", "  ")
	if err != nil {
		return fmt.Errorf("encode credentials: %w", err)
	}
	path := filepath.Join(options.OutputDir, job.profileName()+".token")
	if err := writePrivate(path, append(data, '\n')); err != nil {
		return err
	}
	logger.Info("saved AWS credentials", zap.String("path", path), zap.Time("expiration", credentials.Expiration))
	return nil
}
