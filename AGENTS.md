# rimetail

Go + Bubble Tea TUI tool that downloads RIME input schemes from scheme repositories and deploys them into the local RIME user data folder without replacing user-customized files.

## Commands

- `make test` — runs `go vet ./...` then `go test -v ./...`
- `make build` — builds binary into `bin/`
- `make run` — runs the TUI (`go run .`)
- `make fmt` — runs `gofmt -w .`

## Layout

- `main.go` — entrypoint; loads config, detects RIME data dir, launches TUI
- `internal/config` — builtin `oh-my-rime` repo, custom repo validation/CRUD, atomic JSON config store
- `internal/rime` — cross-platform RIME data folder detection and protected user-file / repo-metadata rules
- `internal/downloader` — stdlib HTTP zip downloader, branch fallback (`main` -> `master`), safe zip extraction
- `internal/deployer` — overlay deployment with optional timestamped backup and per-file progress callbacks
- `internal/tui` — Bubble Tea model, adaptive teal/slate Lip Gloss styles, and width-aware views

## Invariants

- Never replace user custom RIME files (`*.custom.yaml`, `*.custom.yml`, `user.yaml`, `installation.yaml`, `custom_phrase.txt`, `*.userdb/`, `sync/`, `build/`, `trash/`).
- Backup before deploy is optional and **off by default**.
- Builtin repos/models (e.g. `https://github.com/Mintimate/oh-my-rime`) can be hidden via delete; if all items in a category are deleted/hidden, all builtins in that category reappear.
- Prefer the Go standard library outside the Charm TUI stack; write table-driven unit tests that run offline without opening sockets.
- Keep all TUI views wrapped to `tea.WindowSizeMsg` width (verified by `TestViewsWrapToTerminalWidth`).
