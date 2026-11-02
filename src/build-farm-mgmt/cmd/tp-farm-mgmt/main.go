package main

import (
	"fmt"
	"os"

	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/build-farm-mgmt/pkg/tpfarmmgmt"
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
		fmt.Fprintf(os.Stderr, "tp-farm-mgmt: initialize logger: %v\n", err)
		return 1
	}
	defer func() { _ = logger.Sync() }()

	if err := tpfarmmgmt.NewCommand(logger).Execute(); err != nil {
		logger.Error("command failed", zap.Error(err))
		return 1
	}
	return 0
}
