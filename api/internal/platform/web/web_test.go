package web

import (
	"net/http"
	"testing"
	"time"
)

func TestClientIPTrustsOnlyOurOwnProxies(t *testing.T) {
	request := func(remote, forwarded string) *http.Request {
		r, _ := http.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		return r
	}
	cases := []struct {
		name, remote, forwarded string
		proxies                 int
		want                    string
	}{
		{"no proxy: the header is the visitor's own words", "203.0.113.9:4000", "1.1.1.1", 0, "203.0.113.9"},
		{"one proxy: the last entry is what it saw", "10.0.0.2:4000", "198.51.100.7", 1, "198.51.100.7"},
		{"one proxy: what the visitor wrote before it is ignored", "10.0.0.2:4000", "1.1.1.1, 198.51.100.7", 1, "198.51.100.7"},
		{"two proxies", "10.0.0.2:4000", "1.1.1.1, 198.51.100.7, 10.0.0.1", 2, "198.51.100.7"},
		{"fewer entries than proxies: fall back to the connection", "10.0.0.2:4000", "198.51.100.7", 2, "10.0.0.2"},
		{"not an address: fall back to the connection", "10.0.0.2:4000", "<script>", 1, "10.0.0.2"},
	}
	for _, c := range cases {
		if got := ClientIP(request(c.remote, c.forwarded), c.proxies); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, time.Hour)
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("attempt %d of 3 was refused", i+1)
		}
	}
	ok, wait := l.Allow("a")
	if ok || wait <= 0 {
		t.Fatalf("the fourth attempt: ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("one key used up another key's attempts")
	}
}
