package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Chitresh-code/pullwick/internal/server"
	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/syncer"
	"github.com/Chitresh-code/pullwick/internal/update"
)

const checkTimeout = 5 * time.Second

func cmdStatus(a *app, _ []string) error {
	machine := a.st.Get(store.KeyMachine)
	if machine == "" {
		return fmt.Errorf("not set up: run `pullwick setup` first")
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintf(tw, "Device\t%s (pullwick %s)\n", machine, version())
	agent := health("http://" + a.st.Get(store.KeyListen))
	if strings.HasPrefix(agent, "unreachable") {
		agent = "not running (start it with `pullwick install` or `pullwick serve`)"
	} else {
		agent = "running on " + a.st.Get(store.KeyListen)
	}
	fmt.Fprintf(tw, "Agent\t%s\n", agent)
	fmt.Fprintf(tw, "Updates\t%s\n", updateSummary(a))
	if a.st.Get(store.KeyTunnel) == "1" {
		for _, h := range []struct{ label, key string }{{"Public URL", store.KeyHost}, {"Peer URL", store.KeyPeerHost}} {
			host := a.st.Get(h.key)
			fmt.Fprintf(tw, "%s\thttps://%s\t%s\n", h.label, host, health("https://"+host))
		}
	} else {
		fmt.Fprintf(tw, "Tunnels\tnot set up (local only)\n")
	}

	peers, err := a.st.Peers()
	if err != nil {
		return err
	}
	fmt.Fprintf(tw, "\nPeers\t%d\n", len(peers))
	for _, p := range peers {
		ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
		state := "online"
		if _, err := syncer.FetchState(ctx, p); err != nil {
			state = "offline: " + err.Error()
		}
		cancel()
		fmt.Fprintf(tw, "  %s\t%s\t%s\n", p.Name, p.URL, state)
	}

	repos, err := a.st.Repos(false)
	if err != nil {
		return err
	}
	fmt.Fprintf(tw, "\nRepos\t%d\n", len(repos))
	for _, r := range repos {
		at, msg := a.st.SyncResult(r.WS, r.Name)
		fmt.Fprintf(tw, "  %s/%s\t%s\n", r.WS, r.Name, syncSummary(at, msg, time.Now()))
	}
	return tw.Flush()
}

// health asks a pullwick agent at base (scheme://host) which machine answers it.
func health(base string) string {
	c := http.Client{Timeout: checkTimeout}
	res, err := c.Get(base + server.HealthPath)
	if err != nil {
		return "unreachable: " + err.Error()
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 256))
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), "ok ") {
		return fmt.Sprintf("unreachable: HTTP %d", res.StatusCode)
	}
	return "reachable, served by " + strings.TrimSpace(strings.TrimPrefix(string(body), "ok "))
}

// syncSummary describes a repo's last full sync for status output.
func syncSummary(at int64, errMsg string, now time.Time) string {
	if at == 0 {
		return "not synced yet"
	}
	ago := now.Sub(time.Unix(at, 0)).Round(time.Second)
	if errMsg != "" {
		return fmt.Sprintf("last sync %s ago failed: %s", ago, errMsg)
	}
	return fmt.Sprintf("synced %s ago", ago)
}

// updateSummary says whether this device updates itself and whether a newer release exists.
func updateSummary(a *app) string {
	mode := "automatic"
	switch {
	case a.st.Get(store.KeyAutoUpdate) == "off":
		mode = "off (pullwick autoupdate on to resume)"
	case Version == "dev":
		mode = "manual (not a release build)"
	}
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()
	latest, err := update.Latest(ctx)
	switch {
	case err != nil:
		return mode + ", could not check: " + err.Error()
	case update.Newer(latest, version()):
		return fmt.Sprintf("%s, %s available (pullwick update)", mode, latest)
	}
	return mode + ", up to date"
}
