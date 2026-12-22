# Pullwick

[![test](https://github.com/Chitresh-code/pullwick/actions/workflows/test.yml/badge.svg?branch=dev)](https://github.com/Chitresh-code/pullwick/actions/workflows/test.yml)
[![release](https://img.shields.io/github/v/release/Chitresh-code/pullwick)](https://github.com/Chitresh-code/pullwick/releases/latest)
[![Go Reference](https://pkg.go.dev/badge/github.com/Chitresh-code/pullwick.svg)](https://pkg.go.dev/github.com/Chitresh-code/pullwick)
[![license](https://img.shields.io/github/license/Chitresh-code/pullwick)](LICENSE)

**Private git hosting from the machines you already own.**

Pullwick turns your own computers into an authenticated git remote with a permanent HTTPS address
on your domain. Anyone you grant access to can clone, pull and push with standard git, while the
code never leaves your devices. There is no hosting service, no server to maintain and no
subscription.

```mermaid
flowchart LR
    dev["Collaborator<br/>git clone https://git.example.com/acme/api.git"]
    edge["git.example.com<br/>Cloudflare Tunnel"]
    a["Laptop<br/>pullwick agent"]
    b["Desktop<br/>pullwick agent"]
    dev --> edge
    edge -- replica --> a
    edge -- replica --> b
    a <-->|"continuous sync"| b
```

## Why Pullwick

- **Your hardware, your URL.** Repositories are served directly from your machines through a stable
  address on a domain you control.
- **Standard git, nothing to install.** Collaborators use any git client over HTTPS, with
  token-based credentials stored by their existing credential manager.
- **Multi-device by design.** Run the agent on several machines. Whichever is online serves
  requests, and every device converges on the most recent commits automatically.
- **Fine-grained access.** Tokens are scoped per workspace, read-only or read-write, with expiry
  and instant revocation across all devices.
- **Selective exposure.** Publish only the branches you choose. Your working copy, other branches
  and uncommitted changes are never reachable.
- **History protection.** Protected branches reject force pushes and deletions, and commits dropped
  from other branches can be recovered; diverged work is
  preserved side by side, never overwritten.
- **Full audit trail.** Every fetch and push is recorded with token, source IP and result.
- **Zero infrastructure.** All state lives in a local SQLite database on each device.

## How it works

| Component | Role |
|---|---|
| **git** (`git http-backend`) | Serves clone, fetch and push over HTTPS. Included with git. |
| **Cloudflare Tunnel** (`cloudflared`) | Publishes each device on a public HTTPS hostname with no open ports or public IP. Free. |
| **Your domain on Cloudflare DNS** | Provides the permanent hostnames. Cloudflare's free plan is sufficient. |
| **SQLite** (embedded) | Stores settings, repositories, token hashes, peers and the audit log on each device. |

Every device runs a replica of one shared tunnel, so a single public hostname reaches whichever
device is online. Devices also sync with each other directly through a per-device hostname.
See [docs/architecture.md](docs/architecture.md) for the full design.

## Getting started

### Prerequisites

- git and Go 1.27 or later
- `cloudflared` (`brew install cloudflared`, or Cloudflare's packages for Linux)
- A domain using Cloudflare DNS

### 1. Configure your domain

Add your domain to a Cloudflare account and switch its nameservers to Cloudflare's, as the
dashboard instructs. Continue once the domain shows as **Active**, then choose a public hostname,
for example `git.example.com`.

Pullwick creates the DNS records for you:

| Hostname | Routes to | Used by |
|---|---|---|
| `git.example.com` | shared tunnel `pullwick`, run by every device | collaborators |
| `pullwick-laptop.example.com` | tunnel `pullwick-laptop` | your other devices, for sync |
| `pullwick-desktop.example.com` | tunnel `pullwick-desktop` | your other devices, for sync |

Keep every hostname one level below your domain: Cloudflare's free certificate covers
`*.example.com` but not deeper names such as `*.git.example.com`. For the same reason, workspaces
are URL paths (`/acme/...`) rather than subdomains. Use `--peer-host` to choose a different
per-device hostname.

### 2. Install

On every device that will serve repositories:

**macOS and Linux**

```bash
curl -fsSL https://github.com/Chitresh-code/pullwick/releases/latest/download/install.sh | bash
```

**Windows (PowerShell)**

```powershell
irm https://github.com/Chitresh-code/pullwick/releases/latest/download/install.ps1 | iex
```

The installers put `pullwick` in `~/.local/bin` and verify the download against the release
checksums. Set `PULLWICK_VERSION=1.2.0` to install a specific version, or `PULLWICK_INSTALL_DIR`
to choose the folder.

**With Go**

```bash
go install github.com/Chitresh-code/pullwick/cmd/pullwick@latest
```

### 3. Set up the first device

```bash
pullwick setup --machine laptop --host git.example.com
pullwick install
```

`setup` signs in to Cloudflare once in your browser, creates the tunnels and adds the DNS records.
`install` registers the agent as a login service (launchd on macOS, systemd on Linux).

### 4. Add more devices

Run the same commands with a different machine name. The device joins the existing shared tunnel
as a replica:

```bash
pullwick setup --machine desktop --host git.example.com
pullwick install
```

### 5. Pair the devices

Run `pullwick pair` on each device and execute the command it prints on the other one.
`pullwick peer ls` confirms that each device sees the others online.

## Usage

Publish a repository and issue access:

```bash
pullwick share acme/api ~/code/api --branches main,release/*
pullwick token create acme --write --expires 30d --note "acme ci"
```

Or create an empty repository to push to, for example on an always-on server:

```bash
pullwick create acme/web
git push https://git.example.com/acme/web.git main   # from any clone, with a --write token
```

Collaborators clone with any username and the token as the password:

```bash
git clone https://git.example.com/acme/api.git
```

Pushes from collaborators land in the published copy. Merge them into your working copy with:

```bash
git pull pullwick main
```

### Branch rules

`main` and the branches you share refuse force pushes and deletion. Other branches allow both.

```bash
pullwick protect acme/api main,release/*        # change the protected list
pullwick recover acme/api                       # list dropped commits
pullwick recover acme/api COMMIT rescued-work   # bring one back as a new branch
```

Dropped commits are kept on your devices indefinitely. If a secret was pushed, rotate it: a force
push does not erase it.

### Command reference

| Command | Description |
|---|---|
| `setup`, `install`, `uninstall`, `serve` | Configure the device and run the agent |
| `create`, `share`, `unshare`, `ls` | Manage published repositories |
| `protect`, `recover` | Set protected branches; restore force-pushed or deleted commits |
| `token create`, `token ls`, `token revoke` | Manage access tokens |
| `pair`, `peer add`, `peer ls`, `peer rm`, `sync` | Manage and sync your devices |
| `log` | Show the audit log |
| `status` | Agent, tunnel, peer and per-repo sync health on this device |
| `update`, `autoupdate on\|off`, `version` | Install releases, control automatic updates, print the version |

Data is stored in `~/.pullwick` (configurable with `PULLWICK_HOME`).

### Updates

The agent checks for a new release every 6 hours and updates itself. It waits for clones and
pushes in progress to finish, then restarts on the new version. To stay on the version you have:

```bash
pullwick autoupdate off
pullwick update --version X.Y.Z    # optional: move to a specific version first
```

Updates are installed only if they carry a valid pullwick release signature. Versions up to 1.2.0
are unsigned; to go back to one, use the installer with `PULLWICK_VERSION`.

`pullwick update` installs the latest release on demand, and `pullwick update --check` only reports
whether one is available. Automatic updates apply to binaries from the installers or Releases;
builds from source or `go install` are left alone.

## Development

```bash
make build    # build bin/pullwick
make test     # go vet and unit tests
make e2e      # end-to-end test with two local agents, no Cloudflare required
make check    # all of the above
```

Contributor guidelines are in [AGENTS.md](AGENTS.md); release notes are in [CHANGELOG.md](CHANGELOG.md).

## Limitations

- Cloudflare's free plan limits a single request to 100 MB, which caps the size of one push. Git
  reports a larger one as `RPC failed; HTTP 413`, and may still end with `Everything up-to-date`
  although nothing was pushed. Push the commits in smaller batches, oldest first:
  `git push origin <commit>:main`. A single commit over the limit has to be split.
- Repositories are reachable only while at least one of your devices is online.
- Windows support is experimental: binaries and the installer are published, but there is no
  service installer yet, so run `pullwick serve` at logon, and the end-to-end tests run on macOS
  and Linux only. Windows applies an update at the next start rather than restarting itself.
- Peer credentials are stored in the local database (file mode 0600) rather than the OS keychain.
- Traffic is encrypted to Cloudflare's edge, which terminates TLS before the tunnel.
- Networks that restrict tunnel or unfamiliar domains may block access. Make sure sharing code
  this way is consistent with any policies that apply to it.

## License

MIT. See [LICENSE](LICENSE).
