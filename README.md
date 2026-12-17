# Pullwick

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
- **History protection.** Force pushes and branch deletions are rejected; diverged work is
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

On every device that will serve repositories, download the archive for your platform from
[Releases](https://github.com/Chitresh-code/pullwick/releases) and put `pullwick` on your `PATH`,
or build from source:

```bash
make install      # installs pullwick into $(go env GOPATH)/bin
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

Collaborators clone with any username and the token as the password:

```bash
git clone https://git.example.com/acme/api.git
```

Pushes from collaborators land in the published copy. Merge them into your working copy with:

```bash
git pull pullwick main
```

### Command reference

| Command | Description |
|---|---|
| `setup`, `install`, `uninstall`, `serve` | Configure the device and run the agent |
| `share`, `unshare`, `ls` | Manage published repositories |
| `token create`, `token ls`, `token revoke` | Manage access tokens |
| `pair`, `peer add`, `peer ls`, `peer rm`, `sync` | Manage and sync your devices |
| `log` | Show the audit log |
| `version` | Print the version |

Data is stored in `~/.pullwick` (configurable with `PULLWICK_HOME`).

## Development

```bash
make build    # build bin/pullwick
make test     # go vet and unit tests
make e2e      # end-to-end test with two local agents, no Cloudflare required
make check    # all of the above
```

Contributor guidelines are in [AGENTS.md](AGENTS.md); release notes are in [CHANGELOG.md](CHANGELOG.md).

## Limitations

- Cloudflare's free plan limits a single request to 100 MB, which caps the size of one push.
- Repositories are reachable only while at least one of your devices is online.
- A Windows service installer is not yet available; run `pullwick serve` at logon instead.
- Peer credentials are stored in the local database (file mode 0600) rather than the OS keychain.
- Traffic is encrypted to Cloudflare's edge, which terminates TLS before the tunnel.
- Networks that restrict tunnel or unfamiliar domains may block access. Make sure sharing code
  this way is consistent with any policies that apply to it.

## License

MIT. See [LICENSE](LICENSE).
