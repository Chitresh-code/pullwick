# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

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
