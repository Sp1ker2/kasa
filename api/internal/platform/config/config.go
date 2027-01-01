// Package config reads every setting of the server from the environment,
// once, at start. Nothing else in the code calls os.Getenv.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env         string // "dev" or "prod"
	Addr        string
	DatabaseURL string

	// RootDomain is the domain of the platform itself, with the port in
	// development: "kasa.localhost:3000". An organizer lives at <slug>.<RootDomain>.
	RootDomain string
	// Scheme of public links: "http" in development, "https" in production.
	Scheme string

	// Secret signs order links, ticket codes and session cookies' CSRF pair.
	Secret []byte

	// Payments.
	Provider       string // "testbank", "liqpay" or "monobank"
	BankURL        string // where the server calls the test bank
	BankPublicURL  string // where the buyer's browser opens it
	BankKey        string
	BankSecret     string
	LiqPayPublic   string
	LiqPayPrivate  string
	MonobankToken  string
	PublicAPIURL   string // how a provider reaches our webhooks from outside
	DefaultFeeBps  int    // platform fee, in hundredths of a percent
	OrderHold      time.Duration
	SMTPAddr       string // empty: letters are only stored in the database
	MailFrom       string
	AdminEmail     string // the first platform administrator, created by `kasa admin`
	AdminPassword  string
	TrustedProxies int // how many proxies stand in front of the server
}

func Load() (Config, error) {
	c := Config{
		Env:            get("KASA_ENV", "dev"),
		Addr:           get("KASA_ADDR", "127.0.0.1:8300"),
		DatabaseURL:    get("DATABASE_URL", "postgres://kasa:kasa@127.0.0.1:5432/kasa"),
		RootDomain:     strings.ToLower(get("ROOT_DOMAIN", "kasa.localhost:3000")),
		Scheme:         get("PUBLIC_SCHEME", "http"),
		Provider:       get("PAYMENT_PROVIDER", "testbank"),
		BankURL:        get("BANK_URL", "http://127.0.0.1:8310"),
		BankPublicURL:  get("BANK_PUBLIC_URL", "http://bank.localhost:8310"),
		BankKey:        get("BANK_KEY", "dev-merchant"),
		BankSecret:     get("BANK_SECRET", "dev-bank-secret"),
		LiqPayPublic:   os.Getenv("LIQPAY_PUBLIC_KEY"),
		LiqPayPrivate:  os.Getenv("LIQPAY_PRIVATE_KEY"),
		MonobankToken:  os.Getenv("MONOBANK_TOKEN"),
		PublicAPIURL:   get("PUBLIC_API_URL", "http://127.0.0.1:8300"),
		SMTPAddr:       os.Getenv("SMTP_ADDR"),
		MailFrom:       get("MAIL_FROM", "Каса <no-reply@kasa.localhost>"),
		AdminEmail:     get("ADMIN_EMAIL", "admin@kasa.localhost"),
		AdminPassword:  os.Getenv("ADMIN_PASSWORD"),
		DefaultFeeBps:  getInt("FEE_BPS", 500),
		OrderHold:      time.Duration(getInt("ORDER_HOLD_MINUTES", 15)) * time.Minute,
		TrustedProxies: getInt("TRUSTED_PROXIES", 0),
	}
	secret := os.Getenv("KASA_SECRET")
	if c.Env == "prod" {
		var problems []string
		if len(secret) < 32 {
			problems = append(problems, "KASA_SECRET must be at least 32 characters")
		}
		if c.Scheme != "https" {
			problems = append(problems, "PUBLIC_SCHEME must be https")
		}
		if c.Provider == "testbank" && c.BankSecret == "dev-bank-secret" {
			problems = append(problems, "BANK_SECRET must not be the development one")
		}
		if len(problems) > 0 {
			return c, errors.New("unsafe production settings: " + strings.Join(problems, "; "))
		}
	} else if secret == "" {
		secret = "dev-secret-dev-secret-dev-secret-dev"
	}
	c.Secret = []byte(secret)
	switch c.Provider {
	case "testbank", "liqpay", "monobank":
	default:
		return c, fmt.Errorf("unknown PAYMENT_PROVIDER %q", c.Provider)
	}
	return c, nil
}

// RootURL is the address of the platform's own site.
func (c Config) RootURL() string { return c.Scheme + "://" + c.RootDomain }

// OrganizerURL is the address of an organizer's site on our subdomain.
func (c Config) OrganizerURL(slug string) string {
	return c.Scheme + "://" + slug + "." + c.RootDomain
}

func get(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func getInt(name string, fallback int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return n
	}
	return fallback
}
