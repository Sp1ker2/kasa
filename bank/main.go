// A test bank: a small payment provider for development, tests and the
// public demo. It behaves like a real one from the outside:
//
//   - a merchant opens an invoice over an API with a key;
//   - the buyer pays on the bank's own page (the merchant never sees a card);
//   - the bank tells the merchant the result with a signed webhook and
//     repeats it until the merchant answers 2xx;
//   - a refund is another API call.
//
// On its front page it can also misbehave on purpose: send every webhook
// twice, hold them back, or lose the first tries. That is how the platform
// is shown to survive what real providers do.
//
// It accepts only the test cards listed on the payment page. It never
// stores a card number.
//
// The program has no dependencies and shares no code with the platform.
package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ── State ─────────────────────────────────────────────────────────────────

type Invoice struct {
	ID          string    `json:"id"`
	Merchant    string    `json:"merchant"`
	Reference   string    `json:"reference"`
	Amount      int       `json:"amount"` // kopecks
	Currency    string    `json:"currency"`
	Description string    `json:"description"`
	ReturnURL   string    `json:"return_url"`
	WebhookURL  string    `json:"webhook_url"`
	Status      string    `json:"status"` // open, paid, refunded, expired
	Card        string    `json:"card"`   // only the last four digits
	CreatedAt   time.Time `json:"created_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	Refund      string    `json:"refund"` // the merchant's reference of the refund
}

type Delivery struct {
	ID       string    `json:"id"` // the event id; the same for every try
	Merchant string    `json:"merchant"`
	Type     string    `json:"type"`
	URL      string    `json:"url"`
	Body     string    `json:"body"`
	Tries    int       `json:"tries"`
	Status   string    `json:"status"` // waiting, delivered, gave_up
	Last     string    `json:"last"`   // what the merchant answered
	NextAt   time.Time `json:"next_at"`
	At       time.Time `json:"at"`
}

type Chaos struct {
	Twice bool `json:"twice"` // deliver every webhook two times
	Delay int  `json:"delay"` // seconds to hold a webhook back
	Drop  int  `json:"drop"`  // how many first tries of each webhook get "lost"
}

type Bank struct {
	mu         sync.Mutex
	Invoices   map[string]*Invoice `json:"invoices"`
	Idem       map[string]string   `json:"idempotency"` // merchant + key → invoice id
	Deliveries []*Delivery         `json:"deliveries"`
	Chaos      Chaos               `json:"chaos"`

	merchants map[string]string // key → webhook secret
	publicURL string
	file      string
	wake      chan struct{}
	client    *http.Client
}

func id(prefix string) string {
	raw := make([]byte, 12)
	rand.Read(raw)
	return prefix + "_" + hex.EncodeToString(raw)
}

// save writes the whole state to a file. Small and simple: this is a
// sandbox, not a bank.
func (b *Bank) save() {
	if b.file == "" {
		return
	}
	if len(b.Deliveries) > 500 {
		b.Deliveries = b.Deliveries[len(b.Deliveries)-500:]
	}
	raw, err := json.Marshal(b)
	if err == nil {
		err = os.WriteFile(b.file+".tmp", raw, 0o600)
	}
	if err == nil {
		err = os.Rename(b.file+".tmp", b.file)
	}
	if err != nil {
		slog.Error("state not saved", "err", err)
	}
}

// ── Webhooks ──────────────────────────────────────────────────────────────

// notify queues an event for the merchant. Callers hold the lock.
func (b *Bank) notify(inv *Invoice, kind, reason string) {
	eventID := id("evt")
	body, _ := json.Marshal(map[string]any{
		"id": eventID, "type": kind, "created": time.Now().Unix(),
		"data": map[string]any{"invoice_id": inv.ID, "reference": inv.Reference, "amount": inv.Amount, "reason": reason},
	})
	copies := 1
	if b.Chaos.Twice {
		copies = 2
	}
	for range copies {
		b.Deliveries = append(b.Deliveries, &Delivery{
			ID: eventID, Merchant: inv.Merchant, Type: kind, URL: inv.WebhookURL, Body: string(body),
			Status: "waiting", At: time.Now(), NextAt: time.Now().Add(time.Duration(b.Chaos.Delay) * time.Second),
		})
	}
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// Signature is "t=<unix>,v1=<hex HMAC-SHA256 of '<unix>.<body>'>".
func signature(secret, body string, now time.Time) string {
	stamp := strconv.FormatInt(now.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + "." + body))
	return "t=" + stamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

var backoff = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute}

func (b *Bank) deliverLoop() {
	tick := time.NewTicker(time.Second)
	for {
		select {
		case <-tick.C:
		case <-b.wake:
		}
		for {
			b.mu.Lock()
			var next *Delivery
			for _, d := range b.Deliveries {
				if d.Status == "waiting" && !d.NextAt.After(time.Now()) {
					next = d
					break
				}
			}
			if next == nil {
				b.mu.Unlock()
				break
			}
			next.Tries++
			lose := next.Tries <= b.Chaos.Drop
			secret := b.secretOf(next.Merchant)
			target, body := next.URL, next.Body
			b.mu.Unlock()

			answer := "втрачено навмисно"
			ok := false
			if !lose {
				answer, ok = b.post(target, body, secret)
			}

			b.mu.Lock()
			next.Last = answer
			switch {
			case ok:
				next.Status = "delivered"
			case next.Tries > len(backoff):
				next.Status = "gave_up"
			default:
				next.NextAt = time.Now().Add(backoff[next.Tries-1])
			}
			b.save()
			b.mu.Unlock()
		}
	}
}

func (b *Bank) secretOf(merchant string) string { return b.merchants[merchant] }

func (b *Bank) post(target, body, secret string) (answer string, ok bool) {
	req, err := http.NewRequest(http.MethodPost, target, strings.NewReader(body))
	if err != nil {
		return err.Error(), false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Bank-Signature", signature(secret, body, time.Now()))
	res, err := b.client.Do(req)
	if err != nil {
		return "немає зв’язку", false
	}
	res.Body.Close()
	return res.Status, res.StatusCode/100 == 2
}

// ── The merchant's API ────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// merchant finds who is calling by the API key, comparing in constant time.
func (b *Bank) merchant(r *http.Request) (string, bool) {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	for key := range b.merchants {
		if subtle.ConstantTimeCompare([]byte(key), []byte(given)) == 1 {
			return key, true
		}
	}
	return "", false
}

func (b *Bank) createInvoice(w http.ResponseWriter, r *http.Request) {
	merchant, ok := b.merchant(r)
	if !ok {
		fail(w, 401, "unknown API key")
		return
	}
	var in struct {
		Reference   string `json:"reference"`
		Amount      int    `json:"amount"`
		Currency    string `json:"currency"`
		Description string `json:"description"`
		ReturnURL   string `json:"return_url"`
		WebhookURL  string `json:"webhook_url"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		fail(w, 400, "bad JSON")
		return
	}
	if in.Amount <= 0 || in.Currency != "UAH" || in.Reference == "" || !isHTTP(in.ReturnURL) || !isHTTP(in.WebhookURL) {
		fail(w, 422, "amount, currency UAH, reference, return_url and webhook_url are required")
		return
	}
	if in.ExpiresIn <= 0 || in.ExpiresIn > 86400 {
		in.ExpiresIn = 900
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// The same Idempotency-Key returns the same invoice: a merchant that
	// did not get our answer may safely ask again.
	key := merchant + "\x00" + r.Header.Get("Idempotency-Key")
	if existing, seen := b.Idem[key]; seen && r.Header.Get("Idempotency-Key") != "" {
		b.answerInvoice(w, b.Invoices[existing])
		return
	}
	inv := &Invoice{
		ID: id("inv"), Merchant: merchant, Reference: in.Reference, Amount: in.Amount, Currency: in.Currency,
		Description: in.Description, ReturnURL: in.ReturnURL, WebhookURL: in.WebhookURL, Status: "open",
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(time.Duration(in.ExpiresIn) * time.Second),
	}
	b.Invoices[inv.ID] = inv
	b.Idem[key] = inv.ID
	b.save()
	b.answerInvoice(w, inv)
}

func (b *Bank) answerInvoice(w http.ResponseWriter, inv *Invoice) {
	writeJSON(w, 200, map[string]any{"id": inv.ID, "status": inv.Status, "amount": inv.Amount,
		"reference": inv.Reference, "pay_url": b.publicURL + "/pay/" + inv.ID})
}

func isHTTP(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (b *Bank) getInvoice(w http.ResponseWriter, r *http.Request) {
	merchant, ok := b.merchant(r)
	b.mu.Lock()
	defer b.mu.Unlock()
	inv := b.Invoices[r.PathValue("id")]
	if !ok || inv == nil || inv.Merchant != merchant {
		fail(w, 404, "no such invoice")
		return
	}
	b.answerInvoice(w, inv)
}

func (b *Bank) refund(w http.ResponseWriter, r *http.Request) {
	merchant, ok := b.merchant(r)
	var in struct {
		Reference string `json:"reference"`
		Amount    int    `json:"amount"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&in); err != nil {
		fail(w, 400, "bad JSON")
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	inv := b.Invoices[r.PathValue("id")]
	switch {
	case !ok || inv == nil || inv.Merchant != merchant:
		fail(w, 404, "no such invoice")
	case inv.Status == "refunded" && inv.Refund == in.Reference:
		writeJSON(w, 200, map[string]string{"id": in.Reference, "status": "succeeded"}) // the same refund asked again
	case inv.Status != "paid":
		fail(w, 409, "the invoice is not paid")
	case in.Amount != inv.Amount:
		fail(w, 422, "only a full refund is supported")
	default:
		inv.Status, inv.Refund = "refunded", in.Reference
		b.notify(inv, "refund.succeeded", "")
		b.save()
		writeJSON(w, 200, map[string]string{"id": in.Reference, "status": "succeeded"})
	}
}

// ── Start ─────────────────────────────────────────────────────────────────

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	b := &Bank{
		Invoices: map[string]*Invoice{}, Idem: map[string]string{},
		merchants: map[string]string{},
		publicURL: strings.TrimRight(env("BANK_PUBLIC_URL", "http://bank.localhost:8310"), "/"),
		file:      env("BANK_DATA", "bank-data.json"),
		wake:      make(chan struct{}, 1),
		client:    &http.Client{Timeout: 10 * time.Second},
	}
	// BANK_MERCHANTS is "key:secret,key:secret".
	for _, pair := range strings.Split(env("BANK_MERCHANTS", "dev-merchant:dev-bank-secret"), ",") {
		if key, secret, ok := strings.Cut(strings.TrimSpace(pair), ":"); ok {
			b.merchants[key] = secret
		}
	}
	if raw, err := os.ReadFile(b.file); err == nil {
		if err := json.Unmarshal(raw, b); err != nil {
			slog.Error("saved state is unreadable, starting empty", "err", err)
		}
	}
	go b.deliverLoop()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("POST /api/invoices", b.createInvoice)
	mux.HandleFunc("GET /api/invoices/{id}", b.getInvoice)
	mux.HandleFunc("POST /api/invoices/{id}/refunds", b.refund)
	mux.HandleFunc("GET /pay/{id}", b.payPage)
	mux.HandleFunc("POST /pay/{id}", b.pay)
	mux.HandleFunc("GET /{$}", b.home)
	mux.HandleFunc("POST /chaos", b.setChaos)

	addr := env("BANK_ADDR", "127.0.0.1:8310")
	server := &http.Server{Addr: addr, Handler: secure(mux), ReadHeaderTimeout: 5 * time.Second}
	slog.Info("the test bank is open", "addr", addr, "pages", b.publicURL)
	if err := server.ListenAndServe(); err != nil {
		slog.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action *; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func money(kopecks int) string {
	whole := strconv.Itoa(kopecks / 100)
	var out []byte
	for i, c := range []byte(whole) {
		if i > 0 && (len(whole)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, c)
	}
	return fmt.Sprintf("%s,%02d ₴", out, kopecks%100)
}
