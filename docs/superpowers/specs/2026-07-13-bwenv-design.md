# bwenv — Design & implementation plan

**Date:** 2026-07-13
**Status:** Draft, for review
**Working title:** `bwenv` (Bitwarden → Environment)

---

## 1. Problem & goal

Inject secrets from a self-hosted **Vaultwarden** (or Bitwarden) as environment variables into
subprocesses and terminals — without secrets ending up in shell history, process lists (`ps`),
or plaintext files.

There is no open-source CLI that does this for Bitwarden/Vaultwarden:

- `bws run` — proprietary, no Vaultwarden.
- `teller run` — open source, but the Bitwarden feature request has been open since 2023.
- `sops exec-env` — Git-based, no central vault.
- `infisical run` — its own server instead of Vaultwarden.

**Goal:** a personal tool, but structured from the start so that it can grow into a full OSS
project (multi-provider, tests, CI) **without a rewrite**.

---

## 2. Key decisions

| Decision | Choice | Rationale |
|---|---|---|
| **Language** | **Go** | Best single binary + cross-compiling (`goreleaser`), mature CLI ecosystem (cobra/viper), fast solo iteration. Variant A needs zero crypto. |
| **Backend access (MVP)** | **Variant A via `bw serve`** | No security-critical crypto code of our own; `bw` handles login/KDF/decryption. `bw serve` = local REST server → no process spawn per secret. |
| **Backend access (later)** | **Variant B as a new provider** | Native crypto against the Bitwarden API. Behind the provider interface → no rewrite. |
| **Session sharing** | **bwenv agent** (ssh-agent style) | A long-lived background process holds the unlocked session; terminals talk to it over a Unix socket. |
| **Auto-load scope** | **Per directory (direnv style) + optional global section** | Minimal exposure: secrets only where a `bwenv.yaml` exists, plus optional "everywhere" secrets. |
| **Unlock** | **Manual per boot (RAM-only default) + optional Touch ID opt-in** | Nothing sensitive survives a reboot; Touch ID as a deliberately enabled convenience. |
| **Config format** | **YAML** | Ecosystem standard (Teller/Bitwarden), readable lists, native to viper. |

### 2.1 Why not Rust (trade-off)

Rust would only be superior if **variant B were a fixed goal** (official Bitwarden SDK in Rust +
Vaultwarden source code as a reference). Since variant A carries the MVP and variant B can be
added behind the provider interface, Go wins on iteration speed and distribution. In Go, variant B
is feasible with `golang.org/x/crypto` (PBKDF2, Argon2id, AES-CBC, HMAC) — not for free, but
standard primitives.

### 2.2 On the question "do we need a Bitwarden library?"

- **MVP (variant A):** No. `bw serve` *is* the library. Any language with an HTTP client + `exec` will do.
- **Variant B (later):** Yes. The only seriously maintained crypto reference is the official
  Bitwarden SDK (Rust) + Vaultwarden. In Go/Python there are only community reimplementations.

---

## 3. Architecture

### 3.1 Components

Each component has exactly one purpose and can be tested in isolation.

1. **Config parser** — reads `bwenv.yaml`, validates the schema, resolves env references (`${VAR}`)
   for server/email. Never reads passwords from a file.
2. **Provider interface** — the "no rewrite" guarantee:
   ```
   type Provider interface {
       Fetch(ctx context.Context, refs []SecretRef) (map[string]Secret, error)
       HealthCheck(ctx context.Context) error
   }
   ```
   Impl. 1: `BitwardenProvider` (today). Impl. 2: `BitwardenNativeProvider` (variant B, later).
3. **BitwardenProvider** — encapsulates `bw serve`: starts the process on `127.0.0.1` with an
   ephemeral port, waits for readiness, unlocks the session, speaks HTTP, cleans up via `defer`.
   Self-hosted via `bw config server <url>`.
4. **Resolver** — maps config entries (item name/ID + field, or bulk by folder/tag) to
   `SecretRef`s and calls the provider. Produces the `EnvMap`.
5. **Agent** — long-lived background process (details in §3.3).
6. **Runner** — builds the env, `exec.Command` with inherited stdio, signal forwarding
   (SIGINT/SIGTERM), exit code passthrough. Optionally `syscall.Exec` (no bwenv parent in `ps`).
7. **Formatter** — `show` (masked), `sh`/`zsh` (shell-correct `export` with escaping).
8. **Shell integration** — emits the hook snippet for `.zshrc` (details in §3.4).
9. **Session/trust store** — agent socket path, allowlist of permitted auto-load directories,
   optional Touch ID keychain credential.

### 3.2 Data flow

```
bwenv run -- npm start
      │
      ▼
Config parser ──▶ Resolver ──▶ Agent (Unix socket) ──▶ BitwardenProvider ──▶ bw serve ──▶ Vaultwarden
                                     │
                                     ▼
                                  EnvMap ──▶ Runner (exec + env)  /  Formatter (sh|show)
```

Auto-load in the terminal goes through the agent, which already holds the unlocked session —
no repeated unlock, no `bw serve` restart per terminal.

### 3.3 Agent (ssh-agent style)

- **Purpose:** holds the unlocked session centrally, so all terminals can load without entering the
  master password again.
- **Communication:** Unix domain socket, `$XDG_RUNTIME_DIR/bwenv/agent.sock`
  (macOS fallback `~/.bwenv/agent.sock`), directory `0700`, socket **`0600`** — own user only.
  Replaces the unauthenticated `bw serve` TCP port and thereby closes the shared-host risk.
- **Responsibility:** manages the `bw serve` session (or `BW_SESSION`) internally, caches
  decrypted items **in memory only**, answers client requests of the form "resolve these refs".
- **Auto-lock:** relocks after the idle TTL → hooks then degrade cleanly (load nothing).
- **Lifecycle:** see §5 (unlock/lock lifecycle).
- **Upgrade path:** the session store is abstracted; a later keychain-only variant without a daemon
  would remain possible.

### 3.4 Shell integration & failsafe

- `bwenv hook zsh` emits the snippet for `.zshrc` (like `direnv hook zsh`, `zoxide init`).
- **Per directory:** the `chpwd`/`precmd` hook searches upwards for `bwenv.yaml`. If found **and** the
  directory is in the allowlist → `eval "$(bwenv export --format=zsh --silent --timeout=300ms)"`.
  When leaving the directory, the loaded variable names are `unset` again (direnv style).
- **Global:** the optional `global:` section is loaded once at shell init.
- **Trust:** `bwenv allow` / `bwenv deny` maintains the allowlist — someone else's `bwenv.yaml`
  never triggers vault access without being asked for.
- **Failsafe (critical):** on *any* problem — socket missing, agent down, vault locked, server
  offline — `bwenv export` prints **nothing** and exits with **0**. Hard timeout (300 ms default), so
  a slow/offline Vaultwarden never blocks the terminal. Optionally a subtle one-line hint on stderr
  (can be turned off via `BWENV_QUIET`).

### 3.5 CLI surface

```
bwenv run -- <cmd> [args...]       # inject secrets and run a command
bwenv sh | export                  # output for eval "$(bwenv sh)"
bwenv show                         # loaded variable names, values masked
bwenv unlock [--enroll-touchid]    # unlock the session (password prompt or Touch ID)
bwenv lock                         # relock immediately
bwenv agent [stop|status]          # agent lifecycle
bwenv hook zsh                     # print the shell integration snippet
bwenv allow | deny                 # allow/deny auto-load for a directory
bwenv config server <url>          # set the Vaultwarden endpoint
```

---

## 4. Config format

```yaml
# bwenv.yaml
version: 1

provider:
  type: bitwarden
  server: https://vault.leusmann.com   # Vaultwarden; empty = bitwarden.com
  email: ${BWENV_EMAIL}                # from env; never put a password in the file

secrets:
  - env: DATABASE_URL
    item: "prod/api"          # item name (or item_id:)
    field: uri                # login.uri | login.username | password | <custom-field>
  - env: STRIPE_KEY
    item: "stripe prod"
    field: password
  - from:                     # bulk
      folder: "dev-env"
    strategy: field-name-as-env   # every custom field → env var of the same name

# optional: everywhere secrets (shell init instead of chpwd)
global:
  - env: GITHUB_TOKEN
    item: "gh cli token"
    field: password
```

---

## 5. Unlock/lock lifecycle

Core principle: **the session key and decrypted secrets live only in the agent's RAM.**

- **No auto-start at login.** After a reboot the agent is gone and RAM is cleared → **no** decrypted
  secret exists anymore.
- **Until the first `bwenv unlock`, all terminals load nothing** (the failsafe applies: socket
  missing → exit 0, silent). The terminal works, just without secrets.
- **One `bwenv unlock` per boot:** no-echo master password prompt → agent spawns, session in RAM.
  From then on, all terminals in allowed directories load automatically.

### 5.1 Lock triggers

| Trigger | Behavior | Default |
|---|---|---|
| **Reboot** | RAM gone → auto-lock, forces a manual unlock | always on (inherent) |
| **Idle TTL** | The agent relocks after X minutes without access | 15 min, configurable / can be disabled |
| **Manual** | `bwenv lock`, immediately | any time |
| **Sleep/suspend** (optional, later) | Lock on sleep | off, opt-in |

### 5.2 Touch ID unlock (macOS, opt-in)

Touch ID itself does not provide a session key. On enrollment, bwenv stores an **unlock credential
in the macOS keychain**, protected by biometric access control (Secure Enclave):

```
bwenv unlock --enroll-touchid   # once: enter the master password → credential in the keychain
bwenv unlock                    # from then on: Touch ID tap → agent gets the credential → unlocked
```

- **Stored credential:** the **master password** (robust even after server-side session
  invalidation; Bitwarden's desktop app does it this way too).
- **Access control flags:** `biometryCurrentSet` + `ThisDeviceOnly` (not synced to iCloud) +
  Secure Enclave. A reboot does **not** expose the credential — every unlock needs a fresh
  fingerprint.
- **Mode:** **opt-in**. The default remains RAM-only (type the master password). Touch ID is enabled
  deliberately.
- **Fallback:** if Touch ID fails or is unavailable (e.g. Linux) → master password prompt.
  The feature is macOS-only via build tag (cgo against Security.framework / LocalAuthentication).

**Trade-off (deliberate):** in Touch ID mode there is a persistent, encrypted + biometrics-gated
credential that survives a reboot — unlike the RAM-only default, where literally nothing survives.
Both modes keep the idle TTL auto-lock and `bwenv lock`.

---

## 6. Data storage

**bwenv stores only non-secrets globally. Secrets and the session key never touch the disk**
(only exception: the opt-in Touch ID credential in the Secure-Enclave-gated keychain).

| What | Where | Sensitive? | Purpose |
|---|---|---|---|
| Global config | `~/.config/bwenv/config.yaml` (respects `$XDG_CONFIG_HOME`) | no | Provider defaults, `global:` references (no values) |
| Trust allowlist | `~/.config/bwenv/allow/` (hash per path, direnv style) | no | Which directories may auto-load |
| Agent socket | `$XDG_RUNTIME_DIR/bwenv/agent.sock`, macOS fallback `~/.bwenv/agent.sock` (`0700`/`0600`) | access! | IPC terminal ↔ agent |
| **Session key** | **agent RAM only** | **yes** | Never persisted |
| **Decrypted secrets** | **agent RAM only** | **yes** | Cache with idle TTL |
| Touch ID credential (opt-in) | macOS keychain, biometrics-gated, ThisDeviceOnly | yes, protected | Master password behind the Secure Enclave |
| Encrypted vault | `~/.config/Bitwarden CLI/data.json` | encrypted | Managed by **`bw`**, not bwenv |

- **The per-project `bwenv.yaml`** is *not* global — it lives in the project directory and contains
  only item *references* (no values), so it is safe to commit.
- **macOS detail:** `$XDG_RUNTIME_DIR` is missing by default → fallback `~/.bwenv/` with `0700`.
  The config follows `~/.config/bwenv` (CLI convention) but respects `$XDG_CONFIG_HOME`.

---

## 7. Security requirements

- **Master password:** only a no-echo prompt (`golang.org/x/term`) on `bwenv unlock`, or
  `bw unlock --passwordenv` with an env var set by bwenv and deleted immediately. Never as a
  CLI arg (→ `ps`), never logged.
- **Session key:** lives in agent memory behind the `0600` socket. Not in config, history, or env files.
- **Agent socket:** `0600`, owner-only → replaces the unauthenticated `bw serve` port.
- **`bw serve` (started by the agent):** binds only to `127.0.0.1`, ephemeral port, teardown via `defer`.
- **Process env visibility:** env vars are readable by the owner (and root) under
  `/proc/<pid>/environ` — a fundamental limit of *any* env injection (Teller, bws, direnv alike).
  Documented honestly. `syscall.Exec` avoids the intermediate bwenv process.
- **Core dumps:** `RLIMIT_CORE=0` in agent and runner before secrets are in memory.
- **Redaction:** a central layer replaces known secret values with `***` in *all* output/errors.
- **Trust:** auto-load only for directories allowed via `bwenv allow`.
- **Touch ID credential:** ThisDeviceOnly, not synced to iCloud, Secure Enclave.
- **Go reality:** memory zeroization is not guaranteed with Go's GC — documented limitation.

---

## 8. Roadmap (milestones, effort, acceptance)

| Phase | Content | Effort | Acceptance criterion |
|---|---|---|---|
| **0 Scaffold** | Go module, cobra skeleton, CI (build/vet/`golangci-lint`/test), goreleaser | 2–3 h | `bwenv --help` runs, CI green |
| **1 Provider** | `bw serve` lifecycle + session unlock + fetch one item | ~1 day | `bwenv show` lists 1 item masked against a real Vaultwarden |
| **2 Config+resolver** | YAML parser + mapping (name/id/field + bulk folder) | 0.5–1 day | Config with 3 mappings → correct EnvMap (seeded vault) |
| **3 run** | Env injection, runner, signal forwarding, exit code | ~1 day | `bwenv run -- printenv` shows vars; exit code & Ctrl-C passed through |
| **4 Agent** | Unix socket, session hold, `unlock`/`lock`, auto-lock TTL | 1.5–2 days | 2 terminals load without another unlock; `lock` → hook loads nothing |
| **5 Shell integration** | `hook zsh`, chpwd load/unload, `global`, `allow`/trust, failsafe timeout | 1–1.5 days | Auto-load in an allowed dir; offline/locked → shell starts cleanly |
| **6 Output+redaction** | `sh`/`export` format, `show` masking, error redaction | 0.5 day | `eval "$(bwenv sh)"` works; no plaintext in show/errors |
| **7 Touch ID** | Keychain enrollment, biometric unlock, fallback, build tags | ~1 day | `--enroll-touchid` → then unlock via Touch ID tap; Linux build unaffected |
| **8 Hardening** | Socket `0600`, `RLIMIT_CORE=0`, `syscall.Exec`, ephemeral port | 0.5–1 day | Security checklist passes; no secret in `ps`/history/logs |
| **9 MVP release** | README, goreleaser release, integration test against dockerized Vaultwarden | ~1 day | Binary installable via `go install`; CI integration test green |

**MVP total: ~8–10 person-days** (agent, shell integration, and Touch ID are the extra cost over
the lean variant).

**Later phases (not MVP):** `redact`, `scan`, multi-provider (more backends), caching TTL,
**variant B provider** (native crypto).

---

## 9. Risks & mitigation

| Risk | Mitigation |
|---|---|
| `bw` CLI breaking changes / version drift | Check `bw --version` at startup + `serve` feature detection; pin the tested version in the README |
| Vaultwarden ≠ bitwarden.com API | Integration tests run **against Vaultwarden**, not just the cloud |
| `bw serve` without auth | The agent encapsulates it behind a `0600` socket; ephemeral port, short lifetime |
| Session expiry in the middle of `run` | Detect 401, prompt for re-unlock once, otherwise a clear error |
| Shell hook blocks the terminal | Hard timeout (300 ms) + exit 0 on any error |
| Someone else's `bwenv.yaml` triggers vault access | Trust allowlist (`bwenv allow`) |
| Touch ID credential compromised | ThisDeviceOnly + Secure Enclave + biometryCurrentSet (invalidated when biometrics change) |
| Variant B crypto bugs (later) | Verify against Vaultwarden test vectors + cross-check with `bw` output before making it the default |

---

## 10. Test concept (no real vault data in CI)

- **Unit:** mock the provider interface → resolver/runner/formatter/agent protocol fully testable
  without a real vault. Golden files for `sh`/`show` output.
- **Integration:** GitHub Actions **service container** with `vaultwarden/server`. A seed script
  creates a test account + items (via `bw` against the local instance). Tests run the real
  `login → unlock → run` flow. No real secrets, everything ephemeral.
- **Failsafe tests:** server offline / agent down / locked → `bwenv export` prints nothing, exit 0,
  within the timeout.
- **Touch ID:** cannot be automated in CI (hardware) → manual acceptance + a mocked keychain
  interface for unit tests of the enrollment logic.

---

## 11. Open points for the implementation

- Final tool name (`bwenv` confirmed).
- License (MIT/Apache-2.0?) — currently TBD.
- `syscall.Exec` vs. `exec.Command` as the default in the runner (signal handling trade-off).
- Idle TTL default of the agent (starting value 15 min) — configurable.
- Go keychain library for biometrics-gated access (`keybase/go-keychain` vs. our own cgo wrapper).
