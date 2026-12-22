#!/usr/bin/env bash
# End-to-end check with two local agents ("laptop" and "desktop") and a git client, no Cloudflare.
# Usage: make e2e  (or test/e2e.sh; builds bin/pullwick first)
set -euo pipefail
cd "$(dirname "$0")/.."
go build -o bin/pullwick ./cmd/pullwick
BIN=$PWD/bin/pullwick
T=$(mktemp -d)
A=127.0.0.1:17420 B=127.0.0.1:17421
pids=()
cleanup() { kill "${pids[@]}" 2>/dev/null || true; rm -rf "$T"; }
trap cleanup EXIT
export GIT_TERMINAL_PROMPT=0 GIT_CONFIG_NOSYSTEM=1 HOME=$T/home
mkdir -p "$HOME"
git config --global user.email t@t; git config --global user.name t; git config --global init.defaultBranch main
pa() { PULLWICK_HOME=$T/a "$BIN" "$@"; }
pb() { PULLWICK_HOME=$T/b "$BIN" "$@"; }
pass() { echo "PASS  $*"; }
fail() { echo "FAIL  $*"; exit 1; }
url() { echo "http://x:$1@$2/acme/svc.git"; }

pa setup --machine laptop --host pw.test --listen $A --no-tunnel >/dev/null
pb setup --machine desktop --host pw.test --listen $B --no-tunnel >/dev/null
PULLWICK_HOME=$T/a "$BIN" serve >"$T/a.log" 2>&1 & pids+=($!)
PULLWICK_HOME=$T/b "$BIN" serve >"$T/b.log" 2>&1 & pids+=($!)
for h in $A $B; do for _ in $(seq 50); do curl -sf "http://$h/_pullwick/health" >/dev/null && break; sleep 0.1; done; done

# working repo on "laptop" with a branch that must stay private
W=$T/working-repo; git init -q "$W"; (cd "$W"; echo v1 >f; git add f; git commit -qm v1; git branch secret)
pa share acme/svc "$W" >/dev/null

pa peer add desktop "http://$B" "$(pb pair | awk '/peer add/{print $NF}')" >/dev/null
pb peer add laptop "http://$A" "$(pa pair | awk '/peer add/{print $NF}')" >/dev/null

R=$(pa token create acme --note client | awk '/^  pw_/{print $1}')
RW=$(pa token create acme --write | awk '/^  pw_/{print $1}')
OTHER=$(pa token create globex | awk '/^  pw_/{print $1}')

[ "$(curl -s -o /dev/null -w '%{http_code}' "http://$A/acme/svc.git/info/refs?service=git-upload-pack")" = 401 ] && pass "no token -> 401" || fail "no token"
git clone -q "$(url $OTHER $A)" "$T/x" 2>/dev/null && fail "other-workspace token cloned" || pass "token for another workspace rejected"
git clone -q "$(url wrong $A)" "$T/x" 2>/dev/null && fail "bad token cloned" || pass "bad token rejected"

git clone -q "$(url $R $A)" "$T/c1"
[ "$(cat "$T/c1/f")" = v1 ] && pass "clone from laptop" || fail "clone content"
git -C "$T/c1" ls-remote origin | grep -q secret && fail "secret branch exposed" || pass "unshared branch not exposed"

pb sync >/dev/null   # replicate tokens + repo list to desktop
git clone -q "$(url $R $B)" "$T/c2" && pass "same token and URL work on the other device" || fail "clone from desktop"

(cd "$T/c1"; echo x >g; git add g; git commit -qm x)
git -C "$T/c1" push -q origin main 2>/dev/null && fail "read-only token pushed" || pass "read-only token cannot push"

# new commit on laptop's working repo is visible through desktop (desktop presyncs from laptop)
(cd "$W"; echo v2 >f; git commit -qam v2)
git -C "$T/c2" pull -q
[ "$(cat "$T/c2/f")" = v2 ] && pass "latest commit served by the other machine" || fail "desktop served stale data"

# client pushes to desktop; laptop serves it and the owner can pull it into the working repo
git clone -q "$(url $RW $B)" "$T/c3"
(cd "$T/c3"; echo client >h; git add h; git commit -qm from-client; git push -q origin main)
git -C "$T/c1" fetch -q
git -C "$T/c1" cat-file -e origin/main:h && pass "client push via desktop, fetched via laptop" || fail "push not propagated"
grep -q "acme/svc: ok" <<<"$(pa sync)" && pass "working repo behind the served copy is not a sync failure" || fail "behind working repo reported as failed"
git -C "$W" pull -q pullwick main
[ -f "$W/h" ] && pass "owner pulls client commit into working repo" || fail "pull into working repo"

# force push and branch delete are refused
(cd "$T/c3"; git reset -q --hard HEAD~1; echo y >y; git add y; git commit -qm rewrite)
git -C "$T/c3" push -q -f origin main 2>/dev/null && fail "force push accepted" || pass "force push refused"
git -C "$T/c3" push -q origin --delete main 2>/dev/null && fail "delete accepted" || pass "branch delete refused"

# both machines online: a push based on stale code is refused, not diverged
git -C "$T/c3" reset -q --hard origin/main
(cd "$W"; echo mine >d; git add d; git commit -qm owner-change)                 # on laptop
(cd "$T/c3"; echo theirs >e; git add e; git commit -qm client-change)
git -C "$T/c3" push -q origin main 2>/dev/null && fail "stale push accepted" || pass "stale push refused while machines are in sync"

# laptop offline: client pushes to desktop, owner commits on laptop, then laptop comes back
kill "${pids[0]}"; wait "${pids[0]}" 2>/dev/null || true
git -C "$T/c3" reset -q --hard HEAD~1
git -C "$T/c3" pull -q --ff-only   # desktop's copy (has owner-change already)
(cd "$W"; echo more >d2; git add d2; git commit -qm owner-offline-change)
(cd "$T/c3"; echo theirs >e; git add e; git commit -qm client-change; git push -q origin main)
PULLWICK_HOME=$T/a "$BIN" serve >>"$T/a.log" 2>&1 & pids[0]=$!
for _ in $(seq 50); do curl -sf "http://$A/_pullwick/health" >/dev/null && break; sleep 0.1; done
pa sync >/dev/null 2>&1
git -C "$T/c1" fetch -q
git -C "$T/c1" branch -r | grep -q "conflict/desktop/main" && pass "diverged branch kept as conflict/desktop/main" || fail "divergence lost"

# an empty repo created on laptop takes a first push there and replicates to desktop
pa create acme/new >/dev/null
pa sync >/dev/null && pass "empty repo syncs cleanly" || fail "sync with an empty repo"
git init -q "$T/new"; (cd "$T/new"; echo hi >f; git add f; git commit -qm first; git push -q "http://x:$RW@$A/acme/new.git" main)
git clone -q "http://x:$R@$B/acme/new.git" "$T/new2" && [ "$(cat "$T/new2/f")" = hi ] && pass "push to a created repo, clone from the other device" || fail "created repo"
pb create acme/new >/dev/null 2>&1 && fail "desktop reused a name taken on laptop" || pass "create refuses a name taken on another device"

# large push (> git's 1 MiB postBuffer, so chunked request body)
(cd "$T/c3"; git pull -q --no-rebase origin main; head -c 5000000 /dev/urandom >big.bin; git add big.bin; git commit -qm big; git push -q origin main) \
  && pass "5 MB chunked push" || fail "large push"

# revoke on laptop applies on desktop after sync
pa token revoke "$(pa token ls | awk '$6=="client"{print $1}')" >/dev/null
pb sync >/dev/null
git -C "$T/c2" fetch -q 2>/dev/null && fail "revoked token still works on desktop" || pass "revoke replicated to other machine"

log_out=$(pa log -n 100); grep -q git-receive-pack <<<"$log_out" && pass "audit log records pushes" || fail "audit log"
pa sync >/dev/null 2>&1
st_out=$(pa status); grep -q "running on $A" <<<"$st_out" && grep -q "desktop .*online" <<<"$st_out" && grep -q "acme/svc .*synced" <<<"$st_out" && pass "status shows agent, peer and repo sync" || { echo "$st_out"; fail "status"; }
pa autoupdate off >/dev/null
[ "$(pa autoupdate)" = "autoupdate off" ] && grep -q "Updates *off" <<<"$(pa status)" && pass "autoupdate can be turned off" || fail "autoupdate off"
echo "all e2e checks passed"
