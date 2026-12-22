# AGENTS.md

Guidance for anyone changing this repo, including AI coding agents.

## What this is

`pullwick` is a single Go binary that serves git repositories over HTTPS from the devices that own
them, through Cloudflare Tunnels on the owner's domain. There is no central server: all state is in
a local SQLite file per device. Read [docs/architecture.md](docs/architecture.md) before changing sync, auth or tunnels.

## Layout

```
cmd/pullwick/        entry point only: calls cli.Run
internal/cli/        commands, flags, user-facing output (one file per command group)
internal/server/     HTTP handler: auth, git smart-HTTP via CGI, peer state endpoint, audit
internal/syncer/     served-copy sync from working repos and peers, state replication
internal/tunnel/     cloudflared setup and supervision
internal/service/    launchd / systemd install
internal/store/      the only package that touches SQLite
internal/gitx/       git CLI helpers
internal/update/     self-update from GitHub Releases
scripts/             one-line installers (install.sh, install.ps1), attached to every release
test/e2e.sh          end-to-end test: two agents and a client, no Cloudflare
docs/                architecture and design docs
```

Dependencies point downward: `cli` → `server` → `syncer` → `store`/`gitx`. `store` and `gitx`
import no other internal package. Do not add files to the repo root except project metadata.

## Commands

```bash
make build    # bin/pullwick
make test     # go vet ./... && go test ./...
make e2e      # test/e2e.sh
make check    # test + e2e: run before every commit
```

`gofmt -l .` must print nothing.

## Rules

- **Never lose commits.** Sync is fast-forward only, except where a recorded push dropped a version
  (`refs/rewrites/`, see `internal/syncer/rewrites.go`); the record keeps the old commits. A diverged branch goes to
  `conflict/<peer>/<branch>`, never over the top of another. Served copies keep
  `receive.denyNonFastForwards` and `receive.denyDeletes` on disk; the server lifts them per request
  only for repos with a protected list, where the `update` hook decides.
- **Validate names at every boundary.** Any workspace, repo or machine name that reaches a path or
  URL goes through `store.ValidName`, including names received from peers.
- **Secrets stay out of argv and URLs.** Pass tokens to git with `gitx.BasicAuthEnv`. Store only
  token hashes. Print a token's plaintext once, at creation.
- **Peers never presync from peers** on peer requests (`SyncRepo(..., withPeers=false)`).
  Otherwise two machines call each other in a loop.
- **SQL only in `internal/store`.** Add a method there rather than querying from other packages.
  Schema changes must be additive (`CREATE ... IF NOT EXISTS`, new columns with defaults) so
  existing `pullwick.db` files keep working.
- **No new dependencies** without a clear need. The only third-party module is the pure-Go SQLite
  driver, which keeps builds cgo-free.
- **Shortcuts** that have a known limit get a comment of the form
  `// shortcut: <the limit>, <when to upgrade>`.

## Git

- **Branches.** `main` is the latest release: every push to it publishes a GitHub release. `dev`
  is the development branch. Branch from `dev`, open pull requests into `dev`, and merge `dev`
  into `main` only to release. Never commit to `main` directly.
- **Commit messages** are one line: `type(scope): summary`.
  - `type` is one of `feat`, `fix`, `docs`, `test`, `refactor`, `perf`, `build`, `ci`, `chore`.
  - `scope` is the package or area changed: `cli`, `server`, `syncer`, `tunnel`, `service`,
    `store`, `gitx`, `e2e`, `docs`, `ci`, `release`.
  - `summary` is lowercase, imperative, no trailing period, and the whole line is at most 72
    characters. Example: `fix(server): spool chunked push bodies before cgi`.
- **Releasing.** On `dev`, rename `## [Unreleased]` in [CHANGELOG.md](CHANGELOG.md) to
  `## [x.y.z] - YYYY-MM-DD` (Semantic Versioning), add a new empty `## [Unreleased]` above it,
  then merge `dev` into `main`. The release workflow tags `vx.y.z`, builds the binaries and uses
  that changelog section as the release notes. It fails if the newest version is already
  released, so every merge to `main` must bump the version.

## CI

- `.github/workflows/test.yml` runs `gofmt`, `make check` (vet, unit tests, e2e) on Linux and
  macOS for every push except to `main`, and for every pull request.
- `.github/workflows/release.yml` runs the same tests on every push to `main`, then publishes
  the release.

## Docs

- Diagrams are **Mermaid** code blocks, never ASCII art or images.
- Update [docs/architecture.md](docs/architecture.md) when a component, flow, table or security
  rule changes.
- Add an entry under `## [Unreleased]` in [CHANGELOG.md](CHANGELOG.md) for every user-visible
  change (Keep a Changelog format: Added, Changed, Fixed, Removed, Security).
- Keep [README.md](README.md) about setup and daily use; internals belong in `docs/`.

## Testing

- New logic in `store`, `cli` or `syncer` needs a unit test next to it (`*_test.go`).
- Behavior that spans machines (sync, replication, auth over HTTP) belongs in `test/e2e.sh`.
  Add a `pass`/`fail` line for each new behavior.
- The e2e test never uses Cloudflare. Tunnel changes must be checked by hand with
  `cloudflared tunnel --config <file> ingress validate`.
