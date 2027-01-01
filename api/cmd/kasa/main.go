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
	"kasa/api/internal/identity"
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

	// Row level security does not exist for a superuser: PostgreSQL lets such
	// a role read every row. The server must run as an ordinary role.
	var almighty bool
	if err := database.System(ctx, func(tx db.Tx) error {
		return tx.QueryRow(ctx, `select rolsuper or rolbypassrls from pg_roles where rolname = current_user`).Scan(&almighty)
	}); err != nil {
		return err
	}
	if almighty {
		return errors.New("the database role is a superuser, so row level security is off for it: connect as an ordinary role (see README)")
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
	case "admin":
		return admin(ctx, a)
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

// admin makes the first administrator of the platform on a new server.
// The password comes from the environment, never from the command line,
// where the shell's history would keep it.
func admin(ctx context.Context, a *app.App) error {
	if len(a.Config.AdminPassword) < 12 {
		return errors.New("set ADMIN_PASSWORD to at least 12 characters")
	}
	return a.DB.System(ctx, func(tx db.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from users where platform_role is not null)`).Scan(&exists); err != nil {
			return err
		}
		if exists {
			slog.Info("the platform already has an administrator: nothing to do")
			return nil
		}
		role := "admin"
		_, err := identity.Create(ctx, tx, a.Config.AdminEmail, "Адміністратор", a.Config.AdminPassword, &role)
		if err == nil {
			slog.Info("administrator created", "email", a.Config.AdminEmail)
		}
		return err
	})
}
