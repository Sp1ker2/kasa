// Kasa: a ticket platform.
//
//	kasa            run the server (applies migrations first)
//	kasa migrate    only apply migrations
//	kasa demo       fill an empty database with organizers, events and sales
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"kasa/api/internal/app"
	"kasa/api/internal/platform/config"
	"kasa/api/internal/platform/db"
	"kasa/api/migrations"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	database, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer database.Close()

	applied, err := database.Migrate(ctx, migrations.Files)
	if err != nil {
		return err
	}
	for _, name := range applied {
		slog.Info("migration applied", "name", name)
	}

	// Search ignores the case of letters, and PostgreSQL can do that for
	// Ukrainian only in a database created with a UTF-8 locale.
	database.System(ctx, func(tx db.Tx) error {
		var knows bool
		if err := tx.QueryRow(ctx, `select lower('Ї') = 'ї'`).Scan(&knows); err == nil && !knows {
			slog.Warn("the database locale does not know Cyrillic: search will be case-sensitive; create it with LC_CTYPE 'uk_UA.UTF-8'")
		}
		return nil
	})

	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	a := app.New(cfg, database, app.NewProvider(cfg))
	switch command {
	case "migrate":
		return nil
	case "demo":
		return demo(ctx, a)
	case "serve":
		return serve(ctx, a)
	}
	return fmt.Errorf("unknown command %q", command)
}

func serve(ctx context.Context, a *app.App) error {
	server := &http.Server{
		Addr:              a.Config.Addr,
		Handler:           a.Handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	workers := make(chan struct{})
	go func() {
		a.Queue.Run(ctx, 2)
		close(workers)
	}()
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	slog.Info("kasa is listening", "addr", a.Config.Addr, "site", a.Config.RootURL(), "provider", a.Config.Provider)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	// Stop gently: finish the requests in flight, let the workers end
	// their current job, and only then close the database.
	slog.Info("stopping")
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := server.Shutdown(shutdown)
	<-workers
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
