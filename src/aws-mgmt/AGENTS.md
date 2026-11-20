# AGENTS Guidelines for This Repository

## Project architecture
- `cmd/` contains a directory for every program defined in this project. Ideally it should exist just a single `main.go` for each directory or just the bare minimum to iniziatialize the program. No business logic is defined here.
- The `pkg/` directory is where the business logic is defined for each program in this repository.
- The `tests/` directory contains the integration tests for each program defined in this repository.
- Update the `Makefile` as needed.

## 3rd Party libs
- Use the `https://github.com/spf13/cobra` library.
- Use the `https://pkg.go.dev/go.uber.org/zap` library and log important event to stdout.

## Golang coding style
- Prefer table driven tests.
- Prefer concise code.
- Prefer code that is readable and maintainable.
