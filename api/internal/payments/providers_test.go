package payments

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"kasa/api/internal/platform/sign"
)

// A webhook is a request from the open internet that says "money arrived".
// These tests are about one thing: nobody but the provider can say it.

func bankHeader(secret string, at time.Time, body string) http.Header {
	stamp := fmt.Sprint(at.Unix())
	h := http.Header{}
	h.Set("X-Bank-Signature", "t="+stamp+",v1="+sign.HMACHex([]byte(secret), []byte(stamp+"."+body)))
	return h
}

func TestTestBankWebhook(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	bank := NewTestBank("http://bank", "key", "secret")
	bank.Now = func() time.Time { return now }
	body := `{"id":"evt_1","type":"invoice.paid","data":{"reference":"pay-1","amount":45000}}`

	event, err := bank.Webhook(bankHeader("secret", now, body), []byte(body))
	if err != nil {
		t.Fatalf("a correctly signed event was refused: %v", err)
	}
	if event != (Event{ID: "evt_1", Kind: Succeeded, PaymentID: "pay-1", Amount: 45000}) {
		t.Fatalf("event read wrong: %+v", event)
	}

	refused := map[string]struct {
		header http.Header
		body   string
	}{
		"no signature":          {http.Header{}, body},
		"signed with other key": {bankHeader("guess", now, body), body},
		"body changed":          {bankHeader("secret", now, body), `{"id":"evt_1","type":"invoice.paid","data":{"reference":"pay-2","amount":45000}}`},
		"caught and sent later": {bankHeader("secret", now.Add(-6*time.Minute), body), body},
		"from the future":       {bankHeader("secret", now.Add(6*time.Minute), body), body},
	}
	for name, c := range refused {
		if _, err := bank.Webhook(c.header, []byte(c.body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func liqpayBody(private, json string) []byte {
	data := base64.StdEncoding.EncodeToString([]byte(json))
	// The documented rule: base64(sha1(private_key + data + private_key)).
	sum := sha1.Sum([]byte(private + data + private))
	form := url.Values{"data": {data}, "signature": {base64.StdEncoding.EncodeToString(sum[:])}}
	return []byte(form.Encode())
}

func TestLiqPayWebhook(t *testing.T) {
	l := NewLiqPay("public", "private")
	paid := `{"order_id":"pay-1","payment_id":77,"status":"success","amount":450.5,"currency":"UAH"}`

	event, err := l.Webhook(nil, liqpayBody("private", paid))
	if err != nil {
		t.Fatalf("a correctly signed callback was refused: %v", err)
	}
	if event.Kind != Succeeded || event.PaymentID != "pay-1" || event.Amount != 45050 {
		t.Fatalf("callback read wrong: %+v", event)
	}
	// The same callback twice has the same id: the inbox will keep one.
	again, _ := l.Webhook(nil, liqpayBody("private", paid))
	if again.ID != event.ID || event.ID == "" {
		t.Fatalf("a repeated callback must have the same id: %q and %q", event.ID, again.ID)
	}
	if _, err := l.Webhook(nil, liqpayBody("guess", paid)); err == nil {
		t.Error("a callback signed with another key was accepted")
	}
	if _, err := l.Webhook(nil, []byte("data=&signature=")); err == nil {
		t.Error("an empty callback was accepted")
	}
	failed, _ := l.Webhook(nil, liqpayBody("private", `{"order_id":"pay-1","status":"failure","err_code":"limit"}`))
	if failed.Kind != Failed || failed.Reason != "limit" {
		t.Errorf("a failure read wrong: %+v", failed)
	}
}

func TestLiqPayAmountHasNoFloatNoise(t *testing.T) {
	for kopecks, want := range map[int]string{100: "1.00", 45050: "450.50", 1999: "19.99", 7: "0.07"} {
		if got := hryvnias(kopecks).String(); got != want {
			t.Errorf("%d kopecks = %s, want %s", kopecks, got, want)
		}
	}
}

func TestMonobankSignature(t *testing.T) {
	private, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&private.PublicKey)
	// The bank gives its key as base64 of a PEM file.
	encoded := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	key, err := parseMonoKey(encoded)
	if err != nil {
		t.Fatal(err)
	}

	body := []byte(`{"invoiceId":"inv1","status":"success","amount":45000,"reference":"pay-1"}`)
	sum := sha256.Sum256(body)
	raw, _ := ecdsa.SignASN1(rand.Reader, private, sum[:])
	signature := base64.StdEncoding.EncodeToString(raw)

	if !verifyMono(key, body, signature) {
		t.Fatal("the bank's own signature was refused")
	}
	if verifyMono(key, []byte(`{"invoiceId":"inv1","status":"success","amount":1,"reference":"pay-1"}`), signature) {
		t.Error("a changed body was accepted")
	}
	if verifyMono(key, body, "") || verifyMono(key, body, "not base64!") {
		t.Error("a missing signature was accepted")
	}
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	forged, _ := ecdsa.SignASN1(rand.Reader, other, sum[:])
	if verifyMono(key, body, base64.StdEncoding.EncodeToString(forged)) {
		t.Error("a signature made with another key was accepted")
	}
	if _, err := parseMonoKey("bm90IGEga2V5"); err == nil {
		t.Error("garbage was read as a key")
	}
}
