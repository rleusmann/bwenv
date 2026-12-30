# bwenv

Inject secrets from **Vaultwarden** / **Bitwarden** as environment variables into subprocesses and
terminals — without secrets ending up in shell history, process lists (`ps`), or plaintext files.

> Status: early release (0.x). Design document:
> [`docs/superpowers/specs/2026-07-13-bwenv-design.md`](docs/superpowers/specs/2026-07-13-bwenv-design.md).

## Installation

```bash
# macOS (including Touch ID support):
brew tap rleusmann/tap
brew trust rleusmann/tap                  # Homebrew requires trust for third-party taps
brew install --cask bwenv

# or from source:
go install github.com/rleusmann/bwenv/cmd/bwenv@latest
```

The cask automatically installs the required [`bw` CLI](https://bitwarden.com/help/cli/);
with `go install` you need to install it separately (`brew install bitwarden-cli`).
Linux binaries are attached to the [GitHub releases](https://github.com/rleusmann/bwenv/releases);
package manager support is planned.

## Usage

```bash
bwenv init                      # create ./bwenv.yaml with placeholders (--global: global config)
bwenv unlock                    # once per boot: start the agent and unlock the session
bwenv unlock --enroll-touchid   # optional (macOS): from then on, a Touch ID tap unlocks
bwenv run -- npm start          # fetch secrets and run a command with env vars
eval "$(bwenv sh)"              # load variables into the current shell
bwenv show                      # loaded variable names, values masked
bwenv lock                      # lock immediately (also automatic after the idle TTL, default 15 min)
bwenv sync                      # fetch vault changes from the server (via the agent)
bwenv config server <url>       # set the Vaultwarden endpoint (passthrough to bw)
```

> **Important:** While the agent is running, do all vault operations through `bwenv`
> (in particular `bwenv sync` instead of `bw sync`). Parallel `bw` calls can compete with the
> agent session for the rotating refresh token — if the `bw` CLI loses, it logs itself out and
> you need to run `bw login` again.

### Shell integration (zsh, direnv style)

```bash
# in ~/.zshrc:
eval "$(bwenv hook zsh)"

# allow once per project:
cd ~/code/my-project && bwenv allow
```

Secrets are loaded when you enter an allowed directory with a `bwenv.yaml` and removed again
(`unset`) when you leave it. **Failsafe:** offline/locked/no agent → the terminal still starts
cleanly and simply loads nothing (hard timeout, exit 0).

### Project config (`bwenv.yaml`, safe to commit — contains only references)

```yaml
version: 1

secrets:
  - env: DATABASE_URL
    item: "prod/api"          # item name (or item_id:)
    field: uri                # uri | username | password | <custom-field>
  - from:                     # bulk: every custom field in the folder → env var of the same name
      folder: "dev-env"
    strategy: field-name-as-env

# optional in ~/.config/bwenv/config.yaml — secrets available everywhere:
global:
  - env: GITHUB_TOKEN
    item: "gh cli token"
    field: password
```

## Architecture (overview)

- **Agent** (ssh-agent style): keeps the unlocked session **in RAM only**, reachable over a Unix
  socket (`0600`, directory `0700`). After a reboot nothing is unlocked until `bwenv unlock`
  runs. Auto-lock after the idle TTL (`bwenv agent run --ttl`).
- **Backend:** official `bw` CLI via `bw serve` (127.0.0.1, ephemeral port, encapsulated by the
  agent). Self-hosted Vaultwarden via `bwenv config server`. A native provider backend (own
  crypto) can be added behind the provider interface.
- **Trust:** auto-load only in directories allowed via `bwenv allow` — someone else's
  `bwenv.yaml` never triggers vault access without being asked for.
- **Hardening:** master password only via no-echo prompt, `RLIMIT_CORE=0`, redaction of known
  secret values in error messages.
- **Touch ID (opt-in, macOS):** `bwenv unlock --enroll-touchid` verifies the master password
  against the vault and stores it in the keychain; every unlock (including implicit ones via
  `run`, `show`, or `export`) then requires a fresh biometric check (LocalAuthentication), with
  the password prompt as fallback. The default remains RAM-only. *Note:* Secure-Enclave-gated
  keychain items would need a signed binary — unsigned builds use a login keychain item plus an
  in-process biometric gate (see `internal/credstore`). Requires a cgo build (`CGO_ENABLED=1`);
  without cgo or on Linux the feature is cleanly disabled.

**Known limits** (documented honestly): env vars are readable by the owner (and root) under
`/proc/<pid>/environ` — as with any env injection (direnv, teller, bws). Go's GC does not
guarantee memory zeroization.

## Development

```bash
go build ./cmd/bwenv    # build
go test -race ./...     # tests
golangci-lint run       # lint + format check (gofmt/goimports)
pre-commit install      # once: run format/lint as a git hook before every commit
```

Requires Go ≥ 1.26 and the [`bw` CLI](https://bitwarden.com/help/cli/) (tested with 2026.6.0).

## License

[MIT](LICENSE)
