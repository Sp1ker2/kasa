package payments

import (
	"context"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// LiqPay (PrivatBank), https://www.liqpay.ua/documentation
//
// Every message is a pair: data = base64(JSON) and
// signature = base64(sha1(private_key + data + private_key)).
// The buyer is sent to the checkout page with such a pair in the address;
// LiqPay posts the same kind of pair to our webhook (server_url).
//
// Written from the public documentation and tested on its signature
// scheme. It has not been run against a live merchant account: that needs
// keys which only a registered business gets.
type LiqPay struct {
	Public  string
	Private string
	API     string // https://www.liqpay.ua
	Client  *http.Client
}

func NewLiqPay(public, private string) *LiqPay {
	return &LiqPay{Public: public, Private: private, API: "https://www.liqpay.ua",
		Client: &http.Client{Timeout: 15 * time.Second}}
}

func (l *LiqPay) Name() string { return "liqpay" }

func (l *LiqPay) sign(data string) string {
	sum := sha1.Sum([]byte(l.Private + data + l.Private))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func (l *LiqPay) pack(params map[string]any) (data, signature string) {
	params["version"] = 3
	params["public_key"] = l.Public
	raw, _ := json.Marshal(params)
	data = base64.StdEncoding.EncodeToString(raw)
	return data, l.sign(data)
}

// hryvnias turns kopecks into the decimal number LiqPay expects: 125050 → 1250.5
func hryvnias(kopecks int) json.Number {
	return json.Number(strconv.FormatFloat(float64(kopecks)/100, 'f', 2, 64))
}

// Create needs no call to LiqPay: the invoice is the signed link itself.
func (l *LiqPay) Create(ctx context.Context, inv Invoice) (string, string, error) {
	data, signature := l.pack(map[string]any{
		"action":       "pay",
		"amount":       hryvnias(inv.Amount),
		"currency":     "UAH",
		"description":  inv.Description,
		"order_id":     inv.PaymentID,
		"result_url":   inv.ReturnURL,
		"server_url":   inv.WebhookURL,
		"language":     "uk",
		"expired_date": time.Now().Add(inv.ValidFor).UTC().Format("2006-01-02 15:04:05"),
	})
	link := l.API + "/api/3/checkout?" + url.Values{"data": {data}, "signature": {signature}}.Encode()
	return inv.PaymentID, link, nil
}

type liqpayCallback struct {
	Action        string      `json:"action"`
	Status        string      `json:"status"`
	OrderID       string      `json:"order_id"`
	PaymentID     json.Number `json:"payment_id"`
	Amount        float64     `json:"amount"`
	ErrCode       string      `json:"err_code"`
	ErrDesc       string      `json:"err_description"`
	TransactionID json.Number `json:"transaction_id"`
}

func (l *LiqPay) Webhook(header http.Header, body []byte) (Event, error) {
	form, err := url.ParseQuery(string(body))
	if err != nil {
		return Event{}, err
	}
	data, signature := form.Get("data"), form.Get("signature")
	if data == "" || subtle.ConstantTimeCompare([]byte(l.sign(data)), []byte(signature)) != 1 {
		return Event{}, errors.New("signature does not match")
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return Event{}, err
	}
	var cb liqpayCallback
	if err := json.Unmarshal(raw, &cb); err != nil {
		return Event{}, err
	}
	event := Event{
		// LiqPay has no event id. Payment id plus status is the same for a
		// repeated delivery and different for a new state.
		ID:        fmt.Sprintf("%s:%s:%s", cb.OrderID, cb.PaymentID, cb.Status),
		PaymentID: cb.OrderID,
		Reason:    strings.TrimSpace(cb.ErrCode + " " + cb.ErrDesc),
	}
	switch cb.Status {
	case "success", "sandbox": // "sandbox" is a success made with test keys
		event.Kind, event.Amount = Succeeded, int(cb.Amount*100+0.5)
	case "failure", "error":
		event.Kind = Failed
	case "reversed":
		event.Kind = RefundSucceeded
	}
	return event, nil
}

func (l *LiqPay) Refund(ctx context.Context, p Payment, refundID string, amount int) (bool, error) {
	data, signature := l.pack(map[string]any{"action": "refund", "order_id": p.ID, "amount": hryvnias(amount)})
	form := url.Values{"data": {data}, "signature": {signature}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.API+"/api/request", strings.NewReader(form.Encode()))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := l.Client.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return false, err
	}
	var out struct {
		Status  string `json:"status"`
		ErrCode string `json:"err_code"`
		ErrDesc string `json:"err_description"`
	}
	if err := json.Unmarshal(answer, &out); err != nil {
		return false, fmt.Errorf("liqpay answered %d: unreadable", res.StatusCode)
	}
	switch out.Status {
	case "reversed":
		return true, nil
	case "error", "failure":
		return false, fmt.Errorf("liqpay: %s %s", out.ErrCode, out.ErrDesc)
	}
	return false, nil // in progress: the callback will tell
}
