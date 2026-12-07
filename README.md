# rimetail

A terminal UI (TUI) for downloading and deploying RIME input schemes and language models into your local RIME user data folder without overwriting user customizations.

![rimetail preview](assets/preview.png)

## Features

- **Schemes & Language Models** — Ships with built-in [`oh-my-rime`](https://github.com/Mintimate/oh-my-rime) and `wanxiang-lts-zh-hans` (`.gram`), plus support for custom repositories and models.
- **Safe Overlay Deploy** — Skips repository metadata and never replaces user files or local RIME state.
- **Optional Backup** — Timestamped backup before deploy (off by default, toggle with `b`).
- **Update Checks** — Check upstream timestamps against your last deployment (`u` / `U`).
- **Cross-Platform Detection** — Auto-detects the local RIME user data directory on Windows, macOS, and Linux, or lets you override it.

## Quick Start

Requires Go (`go.mod`).

```sh
# Run directly
go run .

# Build binary to bin/
make build

# Run vet and tests
make test
```

## Keybindings

| Key | Action |
| --- | --- |
| `↑` / `↓` (`k` / `j`) | Navigate list |
| `←` / `→` / `Tab` | Switch between Scheme Repositories and Language Models |
| `Enter` | Deploy selected item |
| `u` / `U` | Check updates (selected / all) |
| `b` | Toggle backup before deploy |
| `a` | Add custom repository or language model |
| `d` / `Del` | Delete custom item or hide built-in |
| `t` | Set RIME data directory |
| `q` / `Ctrl+C` | Quit |

> Deleting or hiding every item in a tab restores all built-ins for that tab.

## Protected Files

Overlay deployment preserves these paths in your RIME data folder:

- `*.custom.yaml`, `*.custom.yml`
- `user.yaml`, `installation.yaml`, `custom_phrase.txt`
- `*.userdb/`, `sync/`, `build/`, `trash/`

## RIME Data Directory

Auto-detected defaults (editable via `t`):

- **Windows**: `%APPDATA%\Rime`
- **macOS**: `~/Library/Rime`
- **Linux**: `~/.local/share/fcitx5/rime`, `~/.config/ibus/rime`, `~/.config/fcitx/rime`, or Flatpak Fcitx5

## Configuration

Settings and deployment history are stored in `<user-config-dir>/rimetail/config.json`.

## Troubleshooting

### Deploy failure on Windows

If deployment fails on Windows, some files may be locked by the running RIME server process (e.g., `WeaselServer.exe`). Try stopping the RIME server process, retrying the deployment, and restarting the RIME server process afterward.
