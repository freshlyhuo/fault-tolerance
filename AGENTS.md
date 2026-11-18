# Repository Guidelines

## Project Structure & Module Organization

The system processes hardware telemetry through health monitoring, fault diagnosis, and recovery, then sends repair commands over VSOA.

- `health-monitor/`: separate Go module for telemetry subscriptions, thresholds, alerts, and state.
- `fault-diagnosis/`: separate Go module for fault-tree loading and evaluation.
- `fault-recovery/`: recovery plans, execution, and repair-container integration; part of the root Go module.
- `cmd/`: integration programs, board scenario tools, and configuration RPC utilities. `pkg/` contains shared root-module packages.
- Tests sit beside implementation files. JSON configuration lives in module `configs/` directories and `health-monitor/pkg/config/`.
- `scripts/` contains board build/run helpers; `docs/` contains deployment instructions and test reports; `build/` holds generated binaries and bundles.

## Build, Test, and Development Commands

Use Go 1.25.0, matching `go.work` and CI. Run these from the repository root:

```sh
go test ./cmd/... ./pkg/... ./fault-recovery/...
go test ./fault-diagnosis/...
go test ./health-monitor/...
go build ./cmd/...
go run ./cmd/board_hardware_pubsub -list
```

The first three commands cover the packages tested by Gitea CI; root `./...` does not include nested modules. The remaining commands build host utilities and list telemetry scenarios.

`scripts/build_board_test.sh` rebuilds `build/board_fault_tolerance/` for ARM64 SylixOS and requires a Go toolchain supporting `GOOS=sylixos`. See `docs/BOARD_FAULT_TEST.md` for board execution.

## Coding Style & Naming Conventions

Format Go changes with `gofmt` (tab indentation). Use lowercase package names, exported `PascalCase` identifiers, unexported `camelCase` identifiers, and descriptive snake_case filenames. Follow neighboring configuration schemas and preserve cross-module alert, fault-tree, and recovery-plan identifiers.

`.trunk/trunk.yaml` configures gofmt, golangci-lint, Markdown, JSON, and shell checks; use `trunk check` when installed.

## Testing Guidelines

Use Go's `testing` package, colocated `*_test.go` files, and descriptive `TestFunction_Behavior` names. Add regression tests for changed thresholds, diagnosis routing, recovery state transitions, and configuration validation. CI specifies no numeric coverage minimum. Document board scenarios and observed results for hardware-dependent changes.

## Commit & Pull Request Guidelines

Recent commits use short, descriptive Chinese summaries without a mandatory prefix. Keep commits focused and explain the affected behavior. PRs should describe the change, link relevant issues, list validation commands/results, and identify configuration or deployment impacts. Include scenario logs for board behavior changes.
