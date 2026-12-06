# envdiff

A zero-dependency Go CLI that captures redacted snapshots of your shell environment, `$PATH` order, and active developer runtime versions, then diffs two shells, directories, or saved snapshots (`+` added / `-` removed / `~` changed) to instantly answer *"why does this build work in tab A and fail in tab B?"*

## Install

### Go Install

```sh
go install github.com/msjurset/envdiff@latest
```

### Build from Source

```sh
git clone https://github.com/msjurset/envdiff.git
cd envdiff
make install
```

---

## Quick Start

```sh
# In terminal tab A (working build):
envdiff save tab-a

# In terminal tab B (failing build):
envdiff tab-a

# Or save a default snapshot ("last") and compare from another shell/directory:
envdiff save
envdiff

# Diff two saved snapshots directly:
envdiff tab-a tab-b
```

## Subcommands

| Command | Description |
|---------|-------------|
| `envdiff save [name]` | Save current snapshot (default name: `last`) |
| `envdiff [name]` | Diff saved snapshot `<name>` (default: `last`) against current live shell |
| `envdiff <snapA> <snapB>` | Diff two saved snapshots |
| `envdiff show [name]` | Display current live snapshot or a saved snapshot |
| `envdiff list` | List all saved snapshots with timestamps and working directories |
| `envdiff rm <name>` | Delete a saved snapshot |

## Flags

| Flag | Description |
|------|-------------|
| `-json` | Output structured JSON |
| `-no-tools` | Skip runtime/tool version probes for ultra-fast env and `$PATH` diffs |
| `-completion <shell>` | Print shell completion script (`zsh` or `bash`) |
| `-version` | Print version and exit |
| `-h`, `-help` | Show help message |

## Secret Redaction & Security

Any environment variable whose upper-cased name contains any of the following substrings is **never** stored or printed in plaintext:

`KEY`, `SECRET`, `TOKEN`, `PASS`, `AUTH`, `CRED`, `PRIVATE`, `COOKIE`, `SESSION`, `JWT`, `BEARER`, `API`, `CERT`, `SALT`, `SIGN`

Instead, its value is replaced with a deterministic 8-hex-character SHA-256 placeholder (`<redacted:a3f91c2b>`). Plaintext secrets are never written to disk or diff output, yet `envdiff` still detects when a secret value differs between two shells.

Snapshots are stored under your OS user cache directory (`$XDG_CACHE_HOME/envdiff/` on Linux, `~/Library/Caches/envdiff/` on macOS) with `0600` file permissions. Ephemeral shell variables (`_`, `SHLVL`, `OLDPWD`, `PWD`) are omitted automatically.

## Probed Runtime & Tool Versions

Unless `-no-tools` is passed, `envdiff` concurrently probes installed developer tools (300ms timeout per tool) and records both resolved binary path and version:

`go`, `python3`, `node`, `npm`, `ruby`, `java`, `rustc`, `cargo`, `docker`, `kubectl`, `git`, `brew`, `uv`, `gh`

## Color Output

Terminal output is color-coded (`+` green, `-` red, `~` yellow) when writing to a TTY and automatically disabled when piped or when `NO_COLOR` is set.

## License

[MIT](LICENSE)
