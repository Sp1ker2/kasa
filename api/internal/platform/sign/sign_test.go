package sign

import (
	"strings"
	"testing"
)

func TestSignatureBelongsToOnePurposeAndOneValue(t *testing.T) {
	s := New([]byte("secret"))
	sig := s.Sign("order", "42")
	if !s.Valid("order", "42", sig) {
		t.Fatal("own signature refused")
	}
	if s.Valid("ticket", "42", sig) {
		t.Error("a signature of an order opened a ticket")
	}
	if s.Valid("order", "43", sig) {
		t.Error("a signature of one order opened another")
	}
	// Without the separator "ab"+"c" and "a"+"bc" would sign the same bytes.
	if s.Sign("ab", "c") == s.Sign("a", "bc") {
		t.Error("purpose and value run together")
	}
	if New([]byte("other")).Valid("order", "42", sig) {
		t.Error("another secret accepted the signature")
	}
}

func TestTokenIsKeptOnlyAsHash(t *testing.T) {
	token, hash := Token()
	if len(token) < 40 || string(hash) != string(Hash(token)) {
		t.Fatal("token and hash do not match")
	}
	if other, _ := Token(); other == token {
		t.Fatal("two tokens are the same")
	}
}

func TestCodeIsEasyToReadAloud(t *testing.T) {
	code := Code(2000)
	if len(code) != 2000 || strings.ContainsAny(code, "01OIL") || strings.ToUpper(code) != code {
		t.Fatalf("code has characters that are easy to confuse")
	}
}
