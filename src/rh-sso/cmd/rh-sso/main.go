package main

import (
	"errors"
	"fmt"
	"os"

	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/rh-sso/pkg/cli"
)

func main() {
	os.Exit(run())
}

func run() int {
	config := zap.NewProductionConfig()
	config.OutputPaths = []string{"stdout"}
	config.DisableCaller = true
	config.DisableStacktrace = true
	config.Sampling = nil
	logger, err := config.Build()
	if err != nil {
		fmt.Fprintf(os.Stderr, "rh-sso: initialize logger: %v\n", err)
		return 2
	}
	defer func() { _ = logger.Sync() }()
	if err := cli.NewCommand(logger).Execute(); err != nil {
		if errors.Is(err, cli.ErrNotAuthenticated) {
			return 1
		}
		logger.Error("command failed", zap.Error(err))
		return 2
	}
	return 0
}
