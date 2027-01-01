package payments

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// Monobank acquiring, https://api.monobank.ua/docs/acquiring.html
//
// Calls carry the merchant's X-Token. A webhook carries X-Sign: an ECDSA
// signature of the body, checked with the public key that the bank gives at
// /api/merchant/pubkey. The bank warns that webhooks may come in any order,
// which our state machine already tolerates.
//
// Written from the public documentation and tested on its signature
// scheme. It has not been run against a live merchant account.
type Monobank struct {
	Token  string
	API    string // https://api.monobank.ua
	Client *http.Client

	mu  sync.Mutex
	key *ecdsa.PublicKey
}

func NewMonobank(token string) *Monobank {
	return &Monobank{Token: token, API: "https://api.monobank.ua", Client: &http.Client{Timeout: 15 * time.Second}}
}

func (m *Monobank) Name() string { return "monobank" }

func (m *Monobank) call(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, m.API+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-Token", m.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := m.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("monobank answered %d: %s", res.StatusCode, answer)
	}
	return json.Unmarshal(answer, out)
}

func (m *Monobank) Create(ctx context.Context, inv Invoice) (string, string, error) {
	var out struct {
		InvoiceID string `json:"invoiceId"`
		PageURL   string `json:"pageUrl"`
	}
	err := m.call(ctx, http.MethodPost, "/api/merchant/invoice/create", map[string]any{
		"amount": inv.Amount, // already in kopecks
		"ccy":    980,        // UAH
		"merchantPaymInfo": map[string]any{
			"reference":   inv.PaymentID,
			"destination": inv.Description,
		},
		"redirectUrl": inv.ReturnURL,
		"webHookUrl":  inv.WebhookURL,
		"validity":    int(inv.ValidFor.Seconds()),
	}, &out)
	return out.InvoiceID, out.PageURL, err
}

// publicKey asks the bank for its key once and remembers it. refresh
// forgets the remembered one: the bank may rotate keys.
func (m *Monobank) publicKey(ctx context.Context, refresh bool) (*ecdsa.PublicKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.key != nil && !refresh {
		return m.key, nil
	}
	var out struct {
		Key string `json:"key"`
	}
	if err := m.call(ctx, http.MethodGet, "/api/merchant/pubkey", nil, &out); err != nil {
		return nil, err
	}
	key, err := parseMonoKey(out.Key)
	if err == nil {
		m.key = key
	}
	return key, err
}

// The key comes as base64 of a PEM file.
func parseMonoKey(encoded string) (*ecdsa.PublicKey, error) {
	pemBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("monobank: key is not PEM")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PublicKey)
	if !ok {
		return nil, errors.New("monobank: key is not ECDSA")
	}
	return key, nil
}

func verifyMono(key *ecdsa.PublicKey, body []byte, signature string) bool {
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(body)
	return ecdsa.VerifyASN1(key, sum[:], sig)
}

func (m *Monobank) Webhook(header http.Header, body []byte) (Event, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key, err := m.publicKey(ctx, false)
	if err != nil {
		return Event{}, err
	}
	if !verifyMono(key, body, header.Get("X-Sign")) {
		// Perhaps the bank has a new key: fetch it and look once more.
		if key, err = m.publicKey(ctx, true); err != nil || !verifyMono(key, body, header.Get("X-Sign")) {
			return Event{}, errors.New("signature does not match")
		}
	}
	var in struct {
		InvoiceID     string `json:"invoiceId"`
		Status        string `json:"status"`
		Amount        int    `json:"amount"`
		FinalAmount   int    `json:"finalAmount"`
		Reference     string `json:"reference"`
		ModifiedDate  string `json:"modifiedDate"`
		FailureReason string `json:"failureReason"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.Reference == "" {
		return Event{}, errors.New("unreadable event")
	}
	event := Event{
		ID:        in.InvoiceID + ":" + in.Status + ":" + in.ModifiedDate,
		PaymentID: in.Reference,
		Reason:    in.FailureReason,
	}
	switch in.Status {
	case "success":
		event.Kind, event.Amount = Succeeded, in.Amount
	case "failure", "expired":
		event.Kind = Failed
	case "reversed":
		event.Kind = RefundSucceeded
	}
	return event, nil
}

func (m *Monobank) Refund(ctx context.Context, p Payment, refundID string, amount int) (bool, error) {
	var out struct {
		Status string `json:"status"`
	}
	err := m.call(ctx, http.MethodPost, "/api/merchant/invoice/cancel", map[string]any{
		"invoiceId": p.ProviderRef,
		"extRef":    refundID,
		"amount":    amount,
	}, &out)
	if err != nil {
		return false, err
	}
	if out.Status == "failure" {
		return false, errors.New("monobank refused the refund")
	}
	return out.Status == "success", nil
}
