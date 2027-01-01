// Package app is the composition root: the one place where the modules
// meet. Reading New top to bottom shows what depends on what.
package app

import (
	"context"
	"net/http"
	"time"

	"kasa/api/internal/catalog"
	"kasa/api/internal/checkout"
	"kasa/api/internal/identity"
	"kasa/api/internal/ledger"
	"kasa/api/internal/payments"
	"kasa/api/internal/platform/config"
	"kasa/api/internal/platform/db"
	"kasa/api/internal/platform/jobs"
	"kasa/api/internal/platform/mail"
	"kasa/api/internal/platform/sign"
	"kasa/api/internal/platform/web"
	"kasa/api/internal/tenancy"
	"kasa/api/internal/tickets"
)

type App struct {
	Config   config.Config
	DB       *db.DB
	Queue    *jobs.Queue
	Handler  http.Handler
	Checkout *checkout.Service
	Payments *payments.Service
	Provider payments.Provider
	Signer   sign.Signer
}

// NewProvider picks the payment provider named in the settings.
func NewProvider(cfg config.Config) payments.Provider {
	switch cfg.Provider {
	case "liqpay":
		return payments.NewLiqPay(cfg.LiqPayPublic, cfg.LiqPayPrivate)
	case "monobank":
		return payments.NewMonobank(cfg.MonobankToken)
	default:
		return payments.NewTestBank(cfg.BankURL, cfg.BankKey, cfg.BankSecret)
	}
}

func New(cfg config.Config, database *db.DB, provider payments.Provider) *App {
	// Infrastructure: knows nothing about tickets.
	queue := jobs.New(database)
	mailer := mail.New(queue, cfg.SMTPAddr, cfg.MailFrom)
	signer := sign.New(cfg.Secret)

	// Who is asking, and for which organizer.
	auth := identity.New(database, cfg.RootURL(), cfg.Scheme == "https", cfg.TrustedProxies)
	tenants := tenancy.New(database, cfg, auth, mailer, tenancy.DNS{})
	if cfg.Env == "dev" {
		tenants.UseDevResolver()
	}

	// The business, each part on its own.
	events := catalog.New(database, auth, tenants)
	pay := payments.New(database, provider, queue, cfg.PublicAPIURL)
	tix := tickets.New(database, auth, tenants, signer, cfg.RootURL())
	money := ledger.New(database, auth, tenants, mailer)

	// The one part that ties them into a purchase.
	shop := checkout.New(database, cfg, auth, tenants, pay, tix, queue, mailer, signer)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := database.Ping(ctx); err != nil {
			http.Error(w, "database is down", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	auth.Routes(mux)
	tenants.Routes(mux)
	events.Routes(mux)
	pay.Routes(mux)
	tix.Routes(mux)
	money.Routes(mux)
	shop.Routes(mux)

	return &App{
		Config: cfg, DB: database, Queue: queue, Checkout: shop, Payments: pay, Provider: provider, Signer: signer,
		Handler: web.Chain(mux, web.Logged, web.Secure, auth.Sessions),
	}
}
