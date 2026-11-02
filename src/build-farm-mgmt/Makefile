.DEFAULT_GOAL := test

.PHONY: install test test-integration

install:
	go install ./cmd/tp-farm-mgmt

test:
	go test -count=1 ./...

test-integration:
	go test -count=1 ./tests
