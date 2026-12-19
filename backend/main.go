// Package main: weebclone — Go backend that merges manga sources
// (WeebCentral as the base, fillers behind it) into one catalog and
// serves it as JSON, plus an image proxy so clients never touch
// upstream CDNs directly.
//
// Layout (modular monolith, 2026-11-04): this file is wiring only.
// The pieces live in internal/ — source (the adapter contract),
// sources/* (the adapters), store (SQLite), merge (the merge
// engine), imgproxy, httpapi (routes + service layer), textutil
// (shared primitives).
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"weebclone/internal/httpapi"
	"weebclone/internal/mal"
	"weebclone/internal/resilience"
	"weebclone/internal/sources/atsumaru"
	"weebclone/internal/sources/mangadot"
	"weebclone/internal/sources/mangapill"
	"weebclone/internal/sources/projectsuki"
	"weebclone/internal/sources/weebcentral"
	intstore "weebclone/internal/store"
)

var httpClient *http.Client

// Build info beyond version (config.go), settable via -ldflags
// -X main.commit=... -X main.buildDate=...
var (
	commit    = ""
	buildDate = ""
)

// newHTTPClient builds the shared client: system cert pool plus the
// sandbox egress CA when present (the sandbox intercepts TLS; the CA
// is looked up via SSL_CERT_FILE, then the sandbox's known paths).
func newHTTPClient() *http.Client {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	for _, p := range []string{
		os.Getenv("SSL_CERT_FILE"),
		"/run/hatch/egress-tls/hatch-egress-ca.pem",
		"/run/hatch/egress-tls/ca-bundle.pem",
	} {
		if p == "" {
			continue
		}
		if pem, err := os.ReadFile(p); err == nil && pool.AppendCertsFromPEM(pem) {
			break
		}
	}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig: &tls.Config{RootCAs: pool},
		// Perf plan P1.1: a scraper fans out to a few hosts with
		// many parallel requests; deep idle pools keep those
		// connections warm instead of re-handshaking per fetch.
		TLSHandshakeTimeout:   10 * time.Second,
		MaxIdleConns:          200,
		MaxIdleConnsPerHost:   32,
		MaxConnsPerHost:       64,
		ForceAttemptHTTP2:     true,
		ExpectContinueTimeout: 1 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}
	// Retry/backoff/circuit-breaker around every upstream call
	// (§3.4): weebcentral, MAL and the image proxy all share this
	// client, so they all inherit the resilience behaviour.
	return &http.Client{Transport: resilience.New(tr), Timeout: 45 * time.Second}
}

// setupLogging installs the structured logger (§3.2): JSON in
// production (WEEB_LOG_FORMAT=json), human text otherwise.
func setupLogging() {
	if os.Getenv("WEEB_LOG_FORMAT") == "json" {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	} else {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	}
}

func main() {
	setupLogging()
	cfg := loadConfig()
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--version":
			fmt.Println("weebclone", version)
			os.Exit(0)
		case "--check-config":
			if err := cfg.validate(); err != nil {
				fmt.Fprintln(os.Stderr, "config invalid:", err)
				os.Exit(1)
			}
			fmt.Println("config ok")
			os.Exit(0)
		case "--migrate-dry-run":
			pending, err := intstore.PendingMigrationVersions(cfg.dbPath)
			if err != nil {
				fmt.Fprintln(os.Stderr, "migrate dry-run:", err)
				os.Exit(1)
			}
			if len(pending) == 0 {
				fmt.Println("no pending migrations")
			} else {
				fmt.Println("pending migrations:", pending)
			}
			os.Exit(0)
		case "--migrate-only":
			st, err := openStore(cfg.dbPath)
			if err != nil {
				fmt.Fprintln(os.Stderr, "migrate:", err)
				os.Exit(1)
			}
			st.Close()
			fmt.Println("migrations applied")
			os.Exit(0)
		case "--backup-now":
			st, err := openStore(cfg.dbPath)
			if err != nil {
				fmt.Fprintln(os.Stderr, "backup:", err)
				os.Exit(1)
			}
			path, err := runBackup(st)
			st.Close()
			if err != nil {
				fmt.Fprintln(os.Stderr, "backup:", err)
				os.Exit(1)
			}
			fmt.Println("backup written:", path)
			os.Exit(0)
		}
	}
	if err := cfg.validate(); err != nil {
		log.Fatalf("config invalid: %v", err)
	}
	httpapi.Version = version
	httpapi.Commit = commit
	httpapi.BuildDate = buildDate

	httpClient = newHTTPClient()
	initImgProxy(cfg)

	// metadata store (docs/MERGE-SOURCE-DESIGN.md §6)
	dbPath := cfg.dbPath
	st, err := openStore(dbPath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	store = st
	// WEEB_DISABLE_SOURCES=mangapill,mangadot turns sources off without
	// a rebuild (ops kill-switch; also handy in tests).
	disabledSrc := map[string]bool{}
	for _, s := range strings.Split(os.Getenv("WEEB_DISABLE_SOURCES"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			disabledSrc[s] = true
		}
	}
	var wc *weebcentral.Source
	if !disabledSrc["weebcentral"] {
		wc = weebcentral.New(httpClient, learnImgHosts)
		registerSource(wc)
	}
	if !disabledSrc["atsumaru"] {
		registerSource(atsumaru.Source{})
	}
	if !disabledSrc["mangapill"] {
		registerSource(mangapill.Source{})
	}
	if !disabledSrc["projectsuki"] {
		registerSource(projectsuki.Source{})
	}
	if !disabledSrc["mangadot"] {
		registerSource(mangadot.Source{})
	}
	for _, s := range allSources() {
		base := ""
		switch s.ID() {
		case "weebcentral":
			base = "https://weebcentral.com"
		case "atsumaru":
			base = "https://atsu.moe"
		case "mangapill":
			base = "https://mangapill.com"
		case "projectsuki":
			base = "https://projectsuki.com"
		case "mangadot":
			base = "https://mangadot.net"
		}
		store.UpsertSourceRow(s.ID(), s.Name(), base, s.Priority())
	}
	// Drop data belonging to sources that no longer exist (removed
	// from the code): their chapters would otherwise linger in lists
	// and navigation with nothing able to serve them. Env-disabled
	// sources are kept — disabling is temporary, removal is not.
	keep := make([]string, 0, len(allSources())+len(disabledSrc))
	for _, s := range allSources() {
		keep = append(keep, s.ID())
	}
	for id := range disabledSrc {
		keep = append(keep, id)
	}
	if pruned, err := store.PruneUnregisteredSources(keep); err != nil {
		slog.Error("prune unregistered sources", "err", err)
	} else if len(pruned) > 0 {
		slog.Info("pruned unregistered-source data", "pruned", pruned)
	}
	slog.Info("weebclone store open", "path", dbPath, "sources", len(allSources()))

	eng := engine()
	srv := httpapi.New(store, eng, wc, imgHandler, mal.New(st, httpClient, eng))

	// Background jobs (silent-merge B6 + C4): 6h re-discovery
	// batches and the nightly variant health probe.
	go srv.StartBackgroundJobs(context.Background())

	port := cfg.port
	slog.Info(cfg.summary(disabledSrc))

	// Graceful shutdown (§3.3): on SIGINT/SIGTERM, stop accepting
	// and drain in-flight requests for up to 15s, then close the
	// store.
	httpSrv := &http.Server{Addr: ":" + port, Handler: srv.Handler()}
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		slog.Info("shutdown signal received, draining (15s)")
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(ctx); err != nil {
			slog.Error("graceful shutdown", "err", err)
		}
	}()
	slog.Info("weebclone listening", "port", port)
	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
	if err := st.Close(); err != nil {
		slog.Error("close store", "err", err)
	}
	log.Print("weebclone stopped")
}
