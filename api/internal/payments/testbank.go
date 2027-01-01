package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"kasa/api/internal/platform/sign"
)

// TestBank talks to the bank emulator that lives in /bank of this
// repository. It is a separate program with its own protocol, so this
// adapter is as real as the LiqPay and Monobank ones: HTTP calls out,
// signed webhooks in.
type TestBank struct {
	URL    string // where the server reaches the bank
	Key    string // identifies the merchant
	Secret string // signs webhooks
	Client *http.Client
	Now    func() time.Time
}

func NewTestBank(url, key, secret string) *TestBank {
	return &TestBank{URL: strings.TrimRight(url, "/"), Key: key, Secret: secret,
		Client: &http.Client{Timeout: 10 * time.Second}, Now: time.Now}
}

func (b *TestBank) Name() string { return "testbank" }

func (b *TestBank) call(ctx context.Context, path, idempotencyKey string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.URL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+b.Key)
	req.Header.Set("Idempotency-Key", idempotencyKey)
	res, err := b.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("bank answered %d: %s", res.StatusCode, strings.TrimSpace(string(answer)))
	}
	return json.Unmarshal(answer, out)
}

func (b *TestBank) Create(ctx context.Context, inv Invoice) (string, string, error) {
	var out struct {
		ID     string `json:"id"`
		PayURL string `json:"pay_url"`
	}
	err := b.call(ctx, "/api/invoices", inv.PaymentID, map[string]any{
		"reference":   inv.PaymentID,
		"amount":      inv.Amount,
		"currency":    "UAH",
		"description": inv.Description,
		"return_url":  inv.ReturnURL,
		"webhook_url": inv.WebhookURL,
		"expires_in":  int(inv.ValidFor.Seconds()),
	}, &out)
	return out.ID, out.PayURL, err
}

func (b *TestBank) Refund(ctx context.Context, p Payment, refundID string, amount int) (bool, error) {
	var out struct {
		Status string `json:"status"`
	}
	err := b.call(ctx, "/api/invoices/"+p.ProviderRef+"/refunds", refundID,
		map[string]any{"reference": refundID, "amount": amount}, &out)
	return out.Status == "succeeded", err
}

// The bank signs "<time>.<body>" with our shared secret and sends
//
//	X-Bank-Signature: t=<unix time>,v1=<hex HMAC-SHA256>
//
// The time is inside the signature, so an old notification caught on the
// wire cannot be sent to us again a day later.
func (b *TestBank) Webhook(header http.Header, body []byte) (Event, error) {
	var stamp, mac string
	for _, part := range strings.Split(header.Get("X-Bank-Signature"), ",") {
		if v, ok := strings.CutPrefix(part, "t="); ok {
			stamp = v
		} else if v, ok := strings.CutPrefix(part, "v1="); ok {
			mac = v
		}
	}
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || mac == "" {
		return Event{}, errors.New("no signature")
	}
	if age := b.Now().Sub(time.Unix(seconds, 0)); age > 5*time.Minute || age < -5*time.Minute {
		return Event{}, errors.New("signature is too old")
	}
	want := sign.HMACHex([]byte(b.Secret), []byte(stamp+"."+string(body)))
	if !hmac.Equal([]byte(want), []byte(mac)) {
		return Event{}, errors.New("signature does not match")
	}
	var in struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Reference string `json:"reference"`
			Amount    int    `json:"amount"`
			Reason    string `json:"reason"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.ID == "" {
		return Event{}, errors.New("unreadable event")
	}
	event := Event{ID: in.ID, PaymentID: in.Data.Reference, Amount: in.Data.Amount, Reason: in.Data.Reason}
	switch in.Type {
	case "invoice.paid":
		event.Kind = Succeeded
	case "invoice.failed", "invoice.expired":
		event.Kind = Failed
	case "refund.succeeded":
		event.Kind, event.Amount = RefundSucceeded, 0
	case "refund.failed":
		event.Kind = RefundFailed
	}
	return event, nil
}
