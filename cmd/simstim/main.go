// Command simstim serves a simple, self-hosted news aggregator.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/guidovicino/simstim/internal/config"
	"github.com/guidovicino/simstim/internal/feeds"
	"github.com/guidovicino/simstim/internal/theme"
	"github.com/guidovicino/simstim/internal/web"
	"github.com/guidovicino/simstim/themes"
)

// version is set at build time with -ldflags "-X main.version=v1.2.3".
// Without it, the version Go records from the git checkout is used.
var version = "dev"

func init() {
	if version != "dev" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
}

func main() {
	listen := flag.String("listen", ":8080", "address to listen on")
	configPath := flag.String("config", "", "path to config.toml (built-in defaults when empty)")
	themesDir := flag.String("themes", "", "directory of extra colour themes (none when empty)")
	healthcheck := flag.Bool("healthcheck", false, "check that the simstim on -listen answers, then exit (for container health checks)")
	flag.Parse()

	if *healthcheck {
		if err := checkHealth(*listen); err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}
		return
	}

	if err := run(*listen, *configPath, *themesDir); err != nil {
		slog.Error("simstim stopped", "err", err)
		os.Exit(1)
	}
}

func run(listen, configPath, themesDir string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	set := theme.Load(themes.FS, themesDir)
	d := cfg.Defaults
	for _, want := range []struct{ key, name, mode string }{
		{"theme_dark", d.ThemeDark, "dark"},
		{"theme_light", d.ThemeLight, "light"},
	} {
		if t, ok := set.Get(want.name); !ok || t.Mode != want.mode {
			return fmt.Errorf("defaults.%s: no %s theme called %q", want.key, want.mode, want.name)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	source := feeds.RSS{Client: feeds.NewClient(cfg.AllowPrivateNetworks)}
	registry := feeds.NewRegistry(source, cfg.Defaults.Feeds, cfg.MaxFeeds)
	go registry.Run(ctx, cfg.Refresh)

	var search web.Searcher
	if cfg.FeedSearch {
		search = feeds.Feedly{Client: source.Client}
	}

	srv := newServer(listen, web.New(web.Options{
		Registry:  registry,
		Search:    search,
		Feeds:     d.Feeds,
		Themes:    set,
		Prefs:     web.Prefs{ThemeDark: d.ThemeDark, ThemeLight: d.ThemeLight, Mode: d.Mode, Font: d.Font, Size: d.Size},
		PublicURL: cfg.PublicURL,
		Version:   version,
	}))
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()

	slog.Info("simstim listening", "version", version, "addr", listen, "default_feeds", len(cfg.Defaults.Feeds),
		"refresh", cfg.Refresh, "allow_private_networks", cfg.AllowPrivateNetworks, "feed_search", cfg.FeedSearch)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// newServer returns the HTTP server, with limits on what a slow or hostile
// client can hold on to.
func newServer(listen string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              listen,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second, // no request has a body worth waiting for
		WriteTimeout:      60 * time.Second, // longer than web.AddTimeout
		// Longer than common reverse proxies keep idle connections, so the
		// proxy closes them first and never reuses one simstim just closed.
		IdleTimeout: 3 * time.Minute,
		// The page's own cookies, at 4 KB each, take up to 16 KB.
		MaxHeaderBytes: 64 << 10,
	}
}

// checkHealth asks the simstim listening on listen for /healthz. A wildcard
// or empty host means this machine.
func checkHealth(listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}
