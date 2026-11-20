package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"go.uber.org/zap"

	"github.com/danilo-gemoli/miscellanea/src/aws-mgmt/pkg/cli"
)

func main() { os.Exit(run()) }

func run() int {
	config := zap.NewProductionConfig()
	config.OutputPaths = []string{"stdout"}
	config.DisableCaller = true
	config.DisableStacktrace = true
	config.Sampling = nil
	logger, err := config.Build()
	if err != nil {
		fmt.Fprintf(os.Stderr, "aws-mgmt: initialize logger: %v\n", err)
		return 1
	}
	defer func() { _ = logger.Sync() }()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := cli.NewCommand(logger).ExecuteContext(ctx); err != nil {
		logger.Error("command failed", zap.Error(err))
		return 1
	}
	return 0
}
