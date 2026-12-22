# Architecture

Pullwick serves git repositories over HTTPS directly from the devices that own them. Every
device runs the same agent, keeps its state in a local SQLite database and receives traffic
through Cloudflare Tunnels on the owner's domain. There is no central service.

## System overview

```mermaid
flowchart LR
    client["Collaborator<br/>any git client over HTTPS"]
    subgraph cf["Cloudflare (your zone)"]
        pub["git.example.com<br/>tunnel: pullwick"]
        hp["pullwick-laptop.example.com<br/>tunnel: pullwick-laptop"]
        hw["pullwick-desktop.example.com<br/>tunnel: pullwick-desktop"]
    end
    subgraph laptop["Device: laptop"]
        ap["pullwick agent<br/>127.0.0.1:7420"]
        dbp[("pullwick.db")]
        mp[("served copies<br/>~/.pullwick/repos")]
        wp["working repos"]
    end
    subgraph desktop["Device: desktop"]
        aw["pullwick agent<br/>127.0.0.1:7420"]
        dbw[("pullwick.db")]
        mw[("served copies")]
        ww["working repos"]
    end

    client -- "HTTPS git" --> pub
    pub -- "replica" --> ap
    pub -- "replica" --> aw
    hp --> ap
    hw --> aw
    ap -- "peer sync" --> hw
    aw -- "peer sync" --> hp
    ap --- dbp & mp
    aw --- dbw & mw
    wp -- "exposed branches only" --> mp
    ww -- "exposed branches only" --> mw
```

- **Shared tunnel `pullwick`**: every device runs a replica, so the single public hostname reaches
  whichever device is online. Cloudflare selects the replica; the agents keep the replicas consistent.
- **Per-device tunnels `pullwick-<machine>`**: used only for device-to-device sync, so a device can
  reach a specific peer rather than an arbitrary replica.
- Hostnames stay one label below the zone (`pullwick-desktop.example.com`, not
  `desktop.git.example.com`) so Cloudflare's free Universal SSL certificate covers them.
  Workspaces are URL paths (`/acme/api.git`) for the same reason.

## Packages

```mermaid
flowchart TD
    main["cmd/pullwick<br/>entry point"] --> cli
    cli["internal/cli<br/>commands and flags"] --> server & syncer & tunnel & service & store & gitx & update
    update["internal/update<br/>self-update from releases"]
    server["internal/server<br/>HTTP: git smart-HTTP, peer state"] --> syncer & store
    syncer["internal/syncer<br/>repo sync, state replication"] --> gitx & store
    tunnel["internal/tunnel<br/>cloudflared setup and run"] --> store
    service["internal/service<br/>launchd / systemd"]
    store["internal/store<br/>SQLite: settings, repos, tokens, peers, audit"]
    gitx["internal/gitx<br/>git CLI helpers"]
```

| Package | Responsibility |
|---|---|
| `cmd/pullwick` | Calls `cli.Run`, maps errors to the exit code. Nothing else. |
| `internal/cli` | Argument parsing and user-facing output. One file per command group. |
| `internal/server` | Authenticates requests, routes `/<ws>/<repo>.git/...` to `git http-backend` (CGI), serves `/_pullwick/state` and `/_pullwick/health`, writes the audit log. |
| `internal/syncer` | Creates served copies, copies exposed branches from working repos, fetches from peers, fast-forwards or records conflicts, merges peer repo/token tables. |
| `internal/tunnel` | Creates or joins Cloudflare tunnels, writes their config, routes DNS, keeps `cloudflared` running. |
| `internal/service` | Installs the agent as a login service. |
| `internal/store` | The only package that touches SQLite. Validates names used in paths. |
| `internal/gitx` | Runs `git` without prompts; passes credentials through env, never argv. |
| `internal/update` | Finds the latest release, downloads the archive for this OS and CPU, verifies its signed checksum, swaps the binary by rename, restarts in place. |

Rule: dependencies point down this table only. `store` and `gitx` import no other internal package.

## Request lifecycle

```mermaid
sequenceDiagram
    autonumber
    participant C as git client
    participant CF as Cloudflare
    participant A as Agent (any replica)
    participant W as Working repo (same device)
    participant P as Peer agent (other device)
    participant G as git http-backend

    C->>CF: GET /acme/svc.git/info/refs?service=git-upload-pack
    CF->>A: forward (CF-Connecting-IP)
    A->>A: check token: active, scope acme, write if push
    A->>A: repo known? if not, pull peer state once
    A->>W: fetch exposed branches (fast-forward only)
    A->>P: fetch branches with peer token (≤ 8 s total)
    P->>P: presync from its own working repo only
    P-->>A: refs + objects
    A->>A: fast-forward, or keep theirs as conflict/PEER/BRANCH
    A->>G: CGI with GIT_PROJECT_ROOT = served copy
    G-->>C: ref advertisement
    C->>A: POST git-upload-pack
    A->>G: CGI (chunked bodies spooled to a temp file first)
    G-->>C: packfile
    A->>A: audit log entry
```

Peers skip the peer step when serving each other; otherwise two devices would presync from each
other indefinitely.

## Consistency across devices

Every request begins with a presync, and a background loop repeats it every 30 s. The background
copy has no total time limit, so a large first copy can finish; it stops only when the peer sends
under 1 KB/s for 5 minutes. One sync runs per repo at a time: a request that finds one running waits
at most its 8 s presync limit, then serves what the device already has. Tokens and the repo list
replicate in a separate loop, so a long copy does not delay revocations. Each run compares every
branch with the peer's copy:

```mermaid
flowchart TD
    s["peer branch = theirs<br/>our branch = ours"] --> eq{"ours == theirs?"}
    eq -- yes --> done["nothing to do"]
    eq -- no --> none{"ours missing?"}
    none -- yes --> create["create our branch at theirs"]
    none -- no --> ff{"ours is ancestor of theirs?"}
    ff -- yes --> forward["fast-forward ours to theirs<br/>(compare-and-swap)"]
    ff -- no --> ahead{"theirs is ancestor of ours?"}
    ahead -- yes --> wait["we are ahead:<br/>the peer fast-forwards from us"]
    ahead -- no --> conflict["keep theirs as<br/>conflict/&lt;peer&gt;/&lt;branch&gt;"]
```

- **Working repo → served copy**: only the branches published for that repo are copied, and only
  as fast-forwards, so a collaborator's push is never overwritten by local work. The owner merges
  it with `git pull pullwick <branch>`.
- **Branch rules**: each served copy sets `receive.denyNonFastForwards` and `receive.denyDeletes`. For
  a repo with a `protected` list, the server lifts both for the request and git's `update` hook
  (`pullwick hook update`) refuses rewrites and deletes of protected branches, and deletes of tags.
  An empty list protects every branch.
- **Dropped versions**: after a push rewrites or deletes a branch, the `post-receive` hook stores
  `refs/rewrites/<unix ms>/<new commit>/<branch>` pointing at the old commit. Peers fetch these
  refs with the branches. Before the comparison above, a tip that a record dropped, and that no
  equal or newer record contains in its new version, counts as outdated: theirs is ignored, ours is
  replaced, or removed if the branch was deleted. Commits added on top of a dropped version are not
  outdated, so they survive. The refs also keep the old commits for `pullwick recover`; they never
  expire.
- **Devices online together**: a push based on outdated commits is rejected with "fetch first",
  because the presync has already pulled the newer commit.
- **Devices offline from each other**: both sides keep their commits, and the divergence appears
  as a `conflict/...` branch visible to everyone with access.

## State and replication

```mermaid
erDiagram
    settings {
        text key PK
        text value
    }
    repos {
        text ws PK
        text name PK
        text work_path "local only"
        text branches "local only"
        text protected "branch patterns, empty = all"
        int deleted
        int updated_at
    }
    tokens {
        text id PK
        text hash UK "sha256"
        text ws "workspace or *"
        int can_write
        int peer
        text note
        int expires_at
        int revoked
        int updated_at
    }
    peers {
        text name PK
        text url
        text token "issued by that machine"
    }
    audit {
        int id PK
        int at
        text token_id
        text ws
        text repo
        text service
        text ip
        int status
    }
```

- `repos` and `tokens` replicate between devices through `GET /_pullwick/state` (peer tokens only).
  The newest `updated_at` wins, and a revoke can never be undone by a merge.
- `work_path` and `branches` never leave the device. A repo received from a peer, or made with
  `pullwick create`, has an empty `work_path` and is served from its copy alone.
- `pullwick create` refuses a name that was unshared: devices keep those copies, so sync would
  merge the old commits into the new repo.
- `settings`, `peers` and `audit` are per device.
- Token plaintext is shown once and never stored. Peer tokens are kept in plain text in
  `peers.token`, in a database file with mode 0600.

Data directory (`~/.pullwick`, or `$PULLWICK_HOME`):

```
pullwick.db              SQLite (WAL)
repos/<ws>/<repo>.git    served bare copies
hooks/                   git hooks for pushes, rewritten at every start
tunnels/<name>.json      cloudflared credentials
tunnels/<name>.yml       cloudflared config (ingress → listen address)
agent.log                service log
```

## Security model

```mermaid
flowchart LR
    req["request"] --> tls["Cloudflare TLS"] --> lo["loopback listener"]
    lo --> auth{"token valid?<br/>not expired, not revoked"}
    auth -- no --> r401["401 + audit"]
    auth -- yes --> scope{"workspace allowed?<br/>write if push?"}
    scope -- no --> r403["403 + audit"]
    scope -- yes --> path{"names pass ValidName?<br/>smart HTTP only?"}
    path -- no --> r404["404"]
    path -- yes --> git["git http-backend<br/>served copy only"]
```

- The listener binds to loopback by default. Only `cloudflared` reaches it, which is why
  `CF-Connecting-IP` is trusted for the audit log.
- Collaborators only ever reach the served copy, never the working repo, so unpublished branches
  and uncommitted files are not exposed.
- `refs/peers`, `refs/rewrites` and `refs/peer-rewrites` are hidden from collaborators and refuse
  pushes. Hiding is not erasure: someone who knows a dropped commit's full hash may still fetch it.
- Dumb-HTTP paths (raw files under the repo directory) are refused.
- Workspace, repo and machine names are restricted to `[a-z0-9._-]`, without `..`, before they
  are used in any path. This includes names received from peers.
- Cloudflare terminates TLS, so Cloudflare can technically read the traffic.

## Updates

```mermaid
sequenceDiagram
    participant A as Agent (serve)
    participant GH as GitHub Releases
    loop 2 min after start, then every 6 h
        A->>A: autoupdate setting off? skip
        A->>GH: HEAD /releases/latest
        GH-->>A: 302 /releases/tag/vX.Y.Z
        alt newer than the running version
            A->>GH: checksums.txt, checksums.txt.sig and pullwick_X.Y.Z_os_arch archive
            A->>A: verify Ed25519 signature and SHA-256, write pullwick.new, rename over pullwick
            A->>A: stop accepting requests, wait for in-flight git requests (up to 2 min)
            A->>A: exec the new binary with the same arguments (same PID)
        end
    end
```

- Only release builds update themselves (`Version` set at build time). Source and `go install`
  builds report a version but never replace themselves.
- `pullwick autoupdate off` stores `autoupdate=off` in `settings`; it is per device and not
  replicated. Each device also records its last full sync per repo in `settings` (`sync:<ws>/<repo>`)
  for `pullwick status`.
- The release workflow signs `checksums.txt` with an Ed25519 key held in the `RELEASE_SIGNING_KEY`
  Actions secret; the public key is compiled into the binary (`releaseKey` in `internal/update`).
  Self-update refuses a release without a valid signature, so replacing release files is not
  enough to reach running agents. It does not protect against someone who can read the secret or
  change the release workflow.
- Changing the key strands installed agents: they must be reinstalled with the installer. To
  rotate it, first release a version, signed with the old key, that also accepts the new one.
- The installers check only the checksum, because they are downloaded from the same release.
- On Windows a running `.exe` can be renamed but not replaced, so the old one is kept as
  `pullwick.exe.old` and the new version runs at the next start.

## Known limits

- Cloudflare's free plan rejects request bodies over 100 MB, so a larger single push fails.
- Repositories are unreachable while every device is offline.
- There is no Windows service installer yet, and the end-to-end test runs on macOS and Linux only.
- Peer tokens are stored in plain text in the database rather than the OS keychain.
