package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Chitresh-code/pullwick/internal/server"
	"github.com/Chitresh-code/pullwick/internal/service"
	"github.com/Chitresh-code/pullwick/internal/store"
	"github.com/Chitresh-code/pullwick/internal/tunnel"
	"github.com/Chitresh-code/pullwick/internal/update"
)

const syncEvery = 30 * time.Second

func cmdSetup(a *app, args []string) error {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	machine := fs.String("machine", "", "name of this device, e.g. laptop or desktop")
	host := fs.String("host", "", "public hostname collaborators use, e.g. git.example.com")
	peerHost := fs.String("peer-host", "", "hostname for this machine only (default pullwick-MACHINE.<parent domain of host>)")
	listen := fs.String("listen", "127.0.0.1:7420", "local address the agent listens on")
	noTunnel := fs.Bool("no-tunnel", false, "skip Cloudflare setup")
	parseFlags(fs, args)
	if !store.ValidName(*machine) || *host == "" {
		return errors.New("usage: pullwick setup --machine NAME --host HOST")
	}
	if *peerHost == "" {
		_, parent, ok := strings.Cut(*host, ".")
		if !ok {
			return errors.New("--host must be a full hostname")
		}
		// One label below the zone, so Cloudflare's free certificate covers it.
		*peerHost = "pullwick-" + *machine + "." + parent
	}
	for k, v := range map[string]string{store.KeyMachine: *machine, store.KeyHost: *host, store.KeyPeerHost: *peerHost, store.KeyListen: *listen} {
		if err := a.st.Set(k, v); err != nil {
			return err
		}
	}
	if !*noTunnel {
		if err := tunnel.Setup(a.st); err != nil {
			return err
		}
	}
	fmt.Printf("\nThis machine: %s\n  public URL: https://%s\n  peer URL:   https://%s\n\nNext: pullwick install   (or pullwick serve)\n", *machine, *host, *peerHost)
	return nil
}

func cmdServe(a *app, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	noTunnel := fs.Bool("no-tunnel", false, "do not start cloudflared")
	parseFlags(fs, args)
	if a.st.Get(store.KeyMachine) == "" {
		return errors.New("run `pullwick setup` first")
	}
	srv, err := server.New(a.st, a.sy)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go a.sy.Run(ctx, syncEvery)
	var restart atomic.Bool
	go func() {
		if a.autoUpdate(ctx) {
			restart.Store(true)
			stop()
		}
	}()
	if !*noTunnel && a.st.Get(store.KeyTunnel) == "1" {
		tunnel.Run(ctx, a.st)
	}
	hs := &http.Server{Addr: a.st.Get(store.KeyListen), Handler: srv, ReadHeaderTimeout: 15 * time.Second}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// In-flight clones and pushes get time to finish, also before an update restart.
		c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		hs.Shutdown(c)
	}()
	log.Printf("pullwick %s %s listening on %s (public https://%s)", version(), a.st.Get(store.KeyMachine), hs.Addr, a.st.Get(store.KeyHost))
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-stopped
	if restart.Load() {
		exe, err := executable()
		if err != nil {
			return err
		}
		a.st.Close() // the new process opens the database itself
		return update.Restart(exe)
	}
	return nil
}

func cmdInstall(a *app, _ []string) error {
	if err := service.Install(a.st.Dir()); err != nil {
		return err
	}
	fmt.Println("pullwick agent installed; it starts at login. Log:", filepath.Join(a.st.Dir(), "agent.log"))
	return nil
}

func cmdUninstall(_ *app, _ []string) error { return service.Uninstall() }
