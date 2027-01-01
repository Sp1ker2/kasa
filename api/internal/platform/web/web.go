// Package web holds what every HTTP handler needs: one error shape, JSON in
// and out, and the middleware around the whole server.
package web

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Error is an answer the client is meant to see. Anything else that a
// handler returns becomes a 500 with no details.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func E(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

var (
	ErrNotFound  = E(404, "not_found", "Не знайдено")
	ErrForbidden = E(403, "forbidden", "Немає доступу")
	ErrAuth      = E(401, "unauthorized", "Увійдіть, щоб продовжити")
)

func BadRequest(message string) *Error     { return E(400, "bad_request", message) }
func Conflict(code, message string) *Error { return E(409, code, message) }

// Invalid collects mistakes in a form, field by field.
type Invalid map[string]string

func (v Invalid) Add(field, message string) {
	if _, seen := v[field]; !seen {
		v[field] = message
	}
}

// Err is nil when the form is fine.
func (v Invalid) Err() error {
	if len(v) == 0 {
		return nil
	}
	return &Error{Status: 422, Code: "invalid", Message: "Перевірте поля форми", Fields: v}
}

// Handler is an http.HandlerFunc that may fail.
type Handler func(w http.ResponseWriter, r *http.Request) error

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := h(w, r); err != nil {
		WriteError(w, r, err)
	}
}

func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			e = E(413, "too_large", "Запит завеликий")
		} else {
			slog.Error("request failed", "path", r.URL.Path, "request", RequestID(r), "err", err)
			e = E(500, "internal", "Щось пішло не так. Спробуйте ще раз")
		}
	}
	JSON(w, e.Status, e)
}

func JSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func OK(w http.ResponseWriter, body any) error {
	JSON(w, 200, body)
	return nil
}

func NoContent(w http.ResponseWriter) error {
	w.WriteHeader(204)
	return nil
}

// Read decodes a JSON body and refuses fields the server does not know.
func Read(r *http.Request, into any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return err
		}
		return BadRequest("Некоректний JSON: " + err.Error())
	}
	if dec.More() {
		return BadRequest("Некоректний JSON: зайві дані після об’єкта")
	}
	return nil
}

// ID reads a UUID from the path; a malformed one is simply "not found".
func ID(r *http.Request, name string) (string, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return "", ErrNotFound
	}
	return id.String(), nil
}

// Page reads ?limit= and ?offset= with safe bounds.
func Page(r *http.Request) (limit, offset int) {
	limit, _ = strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ = strconv.Atoi(r.URL.Query().Get("offset"))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	return
}

// NewID makes a UUIDv7: unique and ordered by time.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }

// ── Middleware ────────────────────────────────────────────────────────────

type Middleware func(http.Handler) http.Handler

// Chain applies middleware so that the first one listed runs first.
func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}

type ctxKey string

const requestIDKey ctxKey = "request-id"

func RequestID(r *http.Request) string {
	id, _ := r.Context().Value(requestIDKey).(string)
	return id
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Logged gives each request an id, logs it, and turns a panic into a 500.
func Logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw [8]byte
		rand.Read(raw[:])
		id := hex.EncodeToString(raw[:])
		r = r.WithContext(withValue(r.Context(), requestIDKey, id))
		w.Header().Set("X-Request-Id", id)
		sw := &statusWriter{ResponseWriter: w, status: 200}
		start := time.Now()
		defer func() {
			if p := recover(); p != nil {
				slog.Error("panic", "request", id, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
				if sw.status == 200 {
					JSON(sw, 500, E(500, "internal", "Щось пішло не так. Спробуйте ще раз"))
				}
			}
			if r.URL.Path != "/healthz" {
				slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", sw.status,
					"ms", time.Since(start).Milliseconds(), "request", id)
			}
		}()
		next.ServeHTTP(sw, r)
	})
}

// Secure sets the headers of an API that never serves pages, and caps bodies.
func Secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Cache-Control", "no-store")
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		next.ServeHTTP(w, r)
	})
}

// ClientIP is the address of the visitor. Behind proxies it is read from
// X-Forwarded-For, counting from the right exactly as many hops as we own:
// anything to the left of that is written by the visitor and may be a lie.
func ClientIP(r *http.Request, trustedProxies int) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if trustedProxies <= 0 {
		return host
	}
	parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	if i := len(parts) - trustedProxies; i >= 0 {
		if ip := net.ParseIP(strings.TrimSpace(parts[i])); ip != nil {
			return ip.String()
		}
	}
	return host
}

// Drain reads what is left of a body so the connection can be reused.
func Drain(body io.ReadCloser) {
	io.Copy(io.Discard, io.LimitReader(body, 1<<16))
	body.Close()
}
