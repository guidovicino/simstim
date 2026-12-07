// Command simstim serves a simple, self-hosted news aggregator.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/guidovicino/simstim/internal/config"
	"github.com/guidovicino/simstim/internal/feeds"
	"github.com/guidovicino/simstim/internal/web"
)

func main() {
	listen := flag.String("listen", ":8080", "address to listen on")
	configPath := flag.String("config", "", "path to config.toml (built-in defaults when empty)")
	flag.Parse()

	if err := run(*listen, *configPath); err != nil {
		slog.Error("simstim stopped", "err", err)
		os.Exit(1)
	}
}

func run(listen, configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	store := feeds.NewStore(cfg.Feeds, &http.Client{Timeout: 20 * time.Second})
	go store.Run(ctx, cfg.Refresh)

	srv := &http.Server{
		Addr:              listen,
		Handler:           web.New(store, cfg.Items),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()

	slog.Info("simstim listening", "addr", listen, "feeds", len(cfg.Feeds), "refresh", cfg.Refresh)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
