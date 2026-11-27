// xlx-observatory is a dashboard for the XLX multiprotocol reflector,
// xlxd. It reads xlxd's status file and live monitor, registers the
// reflector with the XLX directory, and serves the pages over HTTP for a
// reverse proxy (nginx, Apache) to publish.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jxmx/xlx-observatory/internal/callhome"
	"github.com/jxmx/xlx-observatory/internal/config"
	"github.com/jxmx/xlx-observatory/internal/state"
	"github.com/jxmx/xlx-observatory/internal/web"
	"github.com/jxmx/xlx-observatory/internal/xlxd"
)

// version is set at build time: -ldflags "-X main.version=..."
var version = "dev"

func main() {
	cfgPath := flag.String("config", "/etc/xlx-observatory/xlx-observatory.ini", "settings file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	initHash := flag.Bool("init-hash", false, "create the directory hash file if it's missing, print its path and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	log.SetFlags(0) // systemd's journal adds timestamps

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}

	// The package runs this as root at install, so the hash exists before
	// calling home is turned on and the service needn't write to /etc.
	if *initHash {
		_, source, err := callhome.LoadHash(cfg.HashPath, cfg.ImportHashPath)
		if err != nil {
			log.Fatalf("directory hash: %v", err)
		}
		log.Printf("directory hash %s", source)
		fmt.Println(cfg.HashPath)
		return
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	st := state.New()
	go st.WatchXML(ctx, cfg.XMLPath, cfg.PIDPath)
	if cfg.MonitorAddr != "" {
		go xlxd.RunMonitor(ctx, cfg.MonitorAddr, st.Monitor, st.SetLive)
	}
	go reflectorList(ctx, cfg, st)
	if cfg.CallHomeEnable {
		hash, source, err := callhome.LoadHash(cfg.HashPath, cfg.ImportHashPath)
		if err != nil {
			log.Fatalf("calling home: %v (as root, run: xlx-observatory -config %s -init-hash)", err, *cfgPath)
		}
		log.Printf("calling home every %s, directory hash %s", cfg.CallHomeInterval, source)
		if cfg.DashboardURL == "" {
			log.Printf("calling home: DASHBOARD_URL is empty, the directory won't link to this dashboard")
		}
		go callHome(ctx, cfg, st, hash)
	}

	h, err := web.New(cfg, st, version)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		<-ctx.Done()
		sctx, c := context.WithTimeout(context.Background(), 5*time.Second)
		defer c()
		srv.Shutdown(sctx)
	}()
	log.Printf("xlx-observatory %s listening on %s", version, cfg.Listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// reflectorList keeps the directory's reflector list current, for the
// Reflectors page and the peers' dashboard links.
func reflectorList(ctx context.Context, cfg *config.Config, st *state.State) {
	for {
		fctx, c := context.WithTimeout(ctx, time.Minute)
		list, err := callhome.FetchList(fctx, cfg.ServerURL)
		c()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("reflector list: %v", err)
		}
		st.SetReflectors(list, err)
		wait := cfg.ReflectorListInterval
		if err != nil {
			wait = time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// callHome registers the reflector with the directory on a timer,
// whether or not anyone is looking at the dashboard.
func callHome(ctx context.Context, cfg *config.Config, st *state.State, hash string) {
	failing := false
	for {
		wait := cfg.CallHomeInterval
		v := st.View()
		switch {
		case v.Snap == nil:
			wait = 15 * time.Second // xlxd hasn't written its status yet
		case v.Started.IsZero():
			wait = 30 * time.Second // xlxd isn't running: don't report it up
		default:
			links, err := callhome.ReadInterlinks(cfg.InterlinkPath)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("calling home: %v", err)
			}
			reg := &callhome.Registration{
				Reflector: v.Snap.Reflector, Version: v.Snap.Version, Uptime: time.Since(v.Started),
				Hash: hash, DashboardURL: cfg.DashboardURL, Country: cfg.Country,
				Comment: cfg.Comment, OverrideIP: cfg.OverrideIP, Interlinks: links,
			}
			sctx, c := context.WithTimeout(ctx, time.Minute)
			err = callhome.Send(sctx, cfg.ServerURL, reg)
			c()
			if ctx.Err() != nil {
				return
			}
			switch {
			case err != nil:
				log.Printf("calling home: %v", err)
				failing = true
				wait = time.Minute
			case failing:
				log.Printf("calling home: working again")
				failing = false
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
