package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"go.uber.org/zap"
	"gopkg.in/ini.v1"
)

type profile struct {
	name        string
	credentials Credentials
}

var profileNamePattern = regexp.MustCompile(`^[A-Za-z0-9_+=,.@-]+$`)

// Configure reads role tokens concurrently and upserts profiles in the user's
// AWS files. Shared files are merged and written once, after all workers finish.
// Valid profiles are applied even if other tokens fail; errors are aggregated.
func Configure(ctx context.Context, credentialsDir string, logger *zap.Logger) error {
	if credentialsDir == "" {
		credentialsDir = DefaultOutputDir
	}
	entries, err := os.ReadDir(credentialsDir)
	if err != nil {
		return fmt.Errorf("read credentials directory: %w", err)
	}
	var paths []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".token") {
			paths = append(paths, filepath.Join(credentialsDir, entry.Name()))
		}
	}
	if len(paths) == 0 {
		logger.Info("no credential tokens found", zap.String("directory", credentialsDir))
		return nil
	}
	logger.Info("reading AWS role tokens", zap.Int("tokens", len(paths)))
	profiles := make([]profile, len(paths))
	failures := make([]error, len(paths))
	queue := make(chan int, len(paths))
	for i := range paths {
		queue <- i
	}
	close(queue)
	var workers sync.WaitGroup
	for range min(parallelism, len(paths)) {
		workers.Go(func() {
			for i := range queue {
				if err := ctx.Err(); err != nil {
					failures[i] = err
					continue
				}
				profiles[i], failures[i] = readProfile(paths[i])
				if failures[i] != nil {
					failures[i] = fmt.Errorf("token %s: %w", paths[i], failures[i])
					logger.Error("read AWS role token failed", zap.Error(failures[i]))
				}
			}
		})
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	valid := make([]profile, 0, len(profiles))
	for i, profile := range profiles {
		if failures[i] == nil {
			valid = append(valid, profile)
		}
	}
	if len(valid) == 0 {
		return errors.Join(failures...)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return errors.Join(errors.Join(failures...), fmt.Errorf("find home directory: %w", err))
	}
	if err := upsertProfiles(ctx, filepath.Join(home, ".aws"), valid); err != nil {
		return errors.Join(errors.Join(failures...), err)
	}
	for _, profile := range valid {
		logger.Info("configured AWS profile", zap.String("profile", profile.name))
	}
	logger.Info("AWS configuration completed", zap.Int("configured", len(valid)), zap.Int("failed", len(paths)-len(valid)))
	return errors.Join(failures...)
}

func readProfile(path string) (profile, error) {
	name := strings.TrimSuffix(filepath.Base(path), ".token")
	if !profileNamePattern.MatchString(name) || name == ini.DefaultSection {
		return profile{}, errors.New("invalid or reserved AWS profile name in token filename")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return profile{}, fmt.Errorf("read token: %w", err)
	}
	var credentials Credentials
	if err := json.Unmarshal(data, &credentials); err != nil {
		return profile{}, errors.New("invalid credential JSON")
	}
	for _, value := range []string{credentials.AccessKeyID, credentials.SecretAccessKey, credentials.SessionToken} {
		if value == "" || strings.ContainsRune(value, '`') || strings.ContainsFunc(value, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return profile{}, errors.New("missing or invalid AWS credentials in token")
		}
	}
	return profile{name: name, credentials: credentials}, nil
}

func upsertProfiles(ctx context.Context, directory string, profiles []profile) error {
	configPath, credentialsPath := filepath.Join(directory, "config"), filepath.Join(directory, "credentials")
	config, err := readAWSINI(configPath)
	if err != nil {
		return err
	}
	credentials, err := readAWSINI(credentialsPath)
	if err != nil {
		return err
	}
	for _, profile := range profiles {
		sectionName := "profile " + profile.name
		if profile.name == "default" {
			sectionName = "default"
		}
		section := config.Section(sectionName)
		if section.Key("region").Value() == "" {
			section.Key("region").SetValue(DefaultRegion)
		}
		if section.Key("output").Value() == "" {
			section.Key("output").SetValue("json")
		}
		section = credentials.Section(profile.name)
		section.Key("aws_access_key_id").SetValue(profile.credentials.AccessKeyID)
		section.Key("aws_secret_access_key").SetValue(profile.credentials.SecretAccessKey)
		section.Key("aws_session_token").SetValue(profile.credentials.SessionToken)
	}
	// Encode both before replacing either file. Input parse/encode failures leave
	// existing AWS settings intact. Parse diagnostics may include secrets.
	var configData, credentialsData bytes.Buffer
	if _, err := config.WriteTo(&configData); err != nil {
		return errors.New("encode AWS config file")
	}
	if _, err := credentials.WriteTo(&credentialsData); err != nil {
		return errors.New("encode AWS credentials file")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := writePrivate(configPath, configData.Bytes()); err != nil {
		return fmt.Errorf("save AWS config: %w", err)
	}
	if err := writePrivate(credentialsPath, credentialsData.Bytes()); err != nil {
		return fmt.Errorf("save AWS credentials: %w", err)
	}
	return nil
}

func readAWSINI(path string) (*ini.File, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read AWS configuration: %w", err)
	}
	file, err := ini.LoadSources(ini.LoadOptions{
		AllowNestedValues: true, InsensitiveKeys: true,
		IgnoreInlineComment: true, IgnoreContinuation: true, PreserveSurroundedQuote: true,
		ChildSectionDelimiter: "\x00", // Dots in AWS profile names do not imply inheritance.
	}, data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: invalid AWS INI configuration", path)
	}
	// AWS uses named sections, including lowercase [default]. Values in INI's
	// implicit uppercase DEFAULT section cannot be safely written as AWS profiles.
	if len(file.Section(ini.DefaultSection).Keys()) != 0 {
		return nil, fmt.Errorf("parse %s: expected named AWS profile sections", path)
	}
	return file, nil
}
