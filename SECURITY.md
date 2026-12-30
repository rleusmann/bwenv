# Security policy

## Supported versions

Security fixes are only provided for the
[latest release](https://github.com/rleusmann/bwenv/releases/latest).

## Reporting a vulnerability

Please **do not open a public issue**. Report it privately via GitHub instead:
[Report a vulnerability](https://github.com/rleusmann/bwenv/security/advisories/new)
(*Security → Report a vulnerability*). Reports in English or German are welcome.

Helpful details:

- bwenv version (`bwenv --version`), operating system, and version of the `bw` CLI
- Steps to reproduce and possible impact

Please **do not include real secrets**, master passwords, or session keys.

## Scope

Of particular interest are ways in which

- secrets or the master password end up in logs, error messages, or on disk,
- other users can access the agent socket,
- a `bwenv.yaml` that was not allowed via `bwenv allow` is loaded automatically,
- bwenv uses the Touch ID credential without a biometric check.

Known limits of the design, such as env vars being readable by the owner and root, or unsigned
builds enforcing the Touch ID gate only in-process, are described in the
[README](README.md#architecture-overview).

Please report vulnerabilities in Bitwarden, the `bw` CLI, or Vaultwarden to the respective project.
