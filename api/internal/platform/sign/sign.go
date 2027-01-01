// Package sign makes links that cannot be guessed or forged.
//
// A buyer has no account. The link to an order or a ticket carries a
// signature of its id, so knowing or guessing an id is not enough.
package sign

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

type Signer struct{ secret []byte }

func New(secret []byte) Signer { return Signer{secret: secret} }

// Sign returns the signature of a value for one purpose. The purpose keeps
// a signature of an order id from being accepted as one of a ticket.
func (s Signer) Sign(purpose, value string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(purpose))
	mac.Write([]byte{0})
	mac.Write([]byte(value))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
}

// Valid compares in constant time.
func (s Signer) Valid(purpose, value, signature string) bool {
	return hmac.Equal([]byte(s.Sign(purpose, value)), []byte(signature))
}

// Token returns a random secret for a cookie or a link, and the hash that
// is safe to keep in the database.
func Token() (token string, hash []byte) {
	raw := make([]byte, 32)
	rand.Read(raw)
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, Hash(token)
}

func Hash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// Code returns n random characters that are easy to read aloud and type:
// no 0/O, 1/I/L.
func Code(n int) string {
	const alphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ" // 31 characters
	out := make([]byte, 0, n)
	buf := make([]byte, 1)
	for len(out) < n {
		rand.Read(buf)
		if buf[0] < 248 { // 248 = 31*8: no character is more likely than another
			out = append(out, alphabet[buf[0]%31])
		}
	}
	return string(out)
}

// HMACHex is the plain hex HMAC-SHA256 that webhooks are signed with.
func HMACHex(secret, message []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(message)
	return hex.EncodeToString(mac.Sum(nil))
}
