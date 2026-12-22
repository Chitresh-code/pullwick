# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- `pullwick create WORKSPACE/REPO` makes an empty repo to push to, with no working copy on that
  device, for example on an always-on server.
- Branches outside a repo's protected list can be force-pushed and deleted, on every device.
  `pullwick protect WORKSPACE/REPO main,release/*` sets the list; `main` is always protected. New
  repos protect `main` or their shared branches. Repos shared before this version keep refusing
  every force push and delete until you run `pullwick protect` or share them again. Update all
  devices first: older versions keep the old branch or record a conflict.
- `pullwick recover WORKSPACE/REPO` lists commits dropped by a force push or delete, and restores
  one as a new branch.

### Security
- Internal refs that hold other devices' branches are no longer shown to clients or writable by them.

## [1.3.0] - 2026-12-22

### Security
- Releases are signed (Ed25519), and `pullwick update` and automatic updates refuse a release
  without a valid signature. Versions up to 1.2.0 are unsigned, so going back to one needs the
  installer with `PULLWICK_VERSION`.

### Fixed
- `pullwick status` and `pullwick sync` no longer report a failure when the working repo is only
  behind the served copy, for example before you pull a collaborator's push.
- The first copy of a large repo to another device is no longer stopped after 2 minutes and
  restarted forever. Background sync now gives up only when the other device stops sending.
- A long copy no longer delays token revocations on that device, or holds up clones and pushes of
  the same repo for more than 8 seconds.

## [1.2.0] - 2026-12-17

### Added
- One-line installers: `curl -fsSL .../releases/latest/download/install.sh | bash` (macOS, Linux)
  and `irm .../releases/latest/download/install.ps1 | iex` (Windows), checksum verified.
- Automatic updates: the agent checks for a new release every 6 hours, installs it and restarts
  after in-flight requests finish. `pullwick autoupdate off` keeps the installed version.
- `pullwick update [--check] [--version X.Y.Z]` installs the latest or a given release.
- `pullwick status`: agent, tunnels, peers, update availability and last sync per repo.
- Windows binaries (amd64, arm64), experimental.
- `go install github.com/Chitresh-code/pullwick/cmd/pullwick@latest`; releases are indexed on
  pkg.go.dev.
- Release CI checks the published installers on Linux, macOS and Windows.

### Changed
- Go module path is now `github.com/Chitresh-code/pullwick`.
## [1.1.0] - 2026-12-17

### Added
- `pullwick version` (also `--version`) prints the version. Release binaries report their release
  version; `make build` reports `git describe`.
- MIT license.

## [1.0.0] - 2026-12-17

### Added
- `pullwick` agent: serves git smart-HTTP (clone, fetch, pull, push) from your own machines
  through `git http-backend`.
- One public URL per repo (`https://<host>/<workspace>/<repo>.git`) served by Cloudflare Tunnel
  replicas on every machine; a per-machine tunnel host for syncing between machines.
- `setup` creates or joins the tunnels and routes DNS; `install` / `uninstall` manage a launchd
  (macOS) or systemd user (Linux) service.
- `share` / `unshare` / `ls`: expose chosen branches of a working repo through a separate served
  copy; `git pull pullwick <branch>` merges collaborator pushes into the working repo.
- Tokens per workspace (`token create|ls|revoke`): read-only or read-write, with expiry, stored as
  SHA-256 hashes.
- Peer machines (`pair`, `peer add|ls|rm`, `sync`): fast-forward sync on every request and every
  30 s, repo and token replication, and diverged branches kept as `conflict/<peer>/<branch>`.
- Audit log of every git request (`log`).
- Force pushes and branch deletions from collaborators are refused.
- Unit tests for name validation, tokens and argument parsing; `test/e2e.sh` end-to-end test with
  two agents; `Makefile`.
- Docs: `docs/architecture.md`, `AGENTS.md`.
- CI: tests on Linux and macOS for every push and pull request; every push to `main` publishes a
  GitHub release with Linux and macOS binaries and the matching changelog section as notes.

### Fixed
- Pushes over 1 MiB failed with HTTP 400: git sends them chunked, which `net/http/cgi` rejects.
  Chunked bodies are now spooled to a temp file first.
