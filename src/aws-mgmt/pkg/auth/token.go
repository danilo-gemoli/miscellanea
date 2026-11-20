package auth

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
)

func (job loginJob) profileName() string {
	return job.account.Name + "-" + path.Base(job.role.ARN)
}

// writePrivate atomically replaces a credential file with mode 0600.
func writePrivate(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create parent directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".aws-mgmt-*") // CreateTemp uses mode 0600.
	if err != nil {
		return fmt.Errorf("create temporary credentials file: %w", err)
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return fmt.Errorf("write credentials file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close credentials file: %w", err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("replace credentials file: %w", err)
	}
	return nil
}
