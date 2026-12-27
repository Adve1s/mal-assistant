package api

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestLimiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(3, 10*time.Second)
		handler := l.limit(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
		send := func(ip string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("POST", "/", nil)
			r.Header.Set("X-Forwarded-For", ip)
			res := httptest.NewRecorder()
			handler(res, r)
			return res
		}
		allowed := func(ip string, want int) {
			t.Helper()
			got := 0
			for range 10 {
				if send(ip).Code == 204 {
					got++
				}
			}
			if got != want {
				t.Errorf("%d requests allowed, want %d", got, want)
			}
		}

		allowed("203.0.113.1", 3)
		allowed("203.0.113.2", 3) // Has its own limit.
		time.Sleep(4 * time.Second)
		assertProblem(t, send("203.0.113.1"), 429, "rate_limited", 6)
		time.Sleep(6 * time.Second)
		allowed("203.0.113.1", 1)
		time.Sleep(time.Hour)
		allowed("203.0.113.1", 3) // No more than the burst.
	})
}

func TestLimiterForgetsAddresses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(3, time.Second)
		known := func() int {
			synctest.Wait()
			l.mu.Lock()
			defer l.mu.Unlock()
			return len(l.visitors)
		}
		r := httptest.NewRequest("POST", "/", nil)
		l.take(address(r))
		time.Sleep(forgetAfter - time.Second)
		l.take(address(r))
		time.Sleep(forgetAfter - time.Second)
		if known() != 1 {
			t.Error("forgotten too early")
		}
		time.Sleep(time.Second)
		if known() != 0 {
			t.Error("not forgotten")
		}
	})
}

func TestLimiterMemory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(1, time.Second)
		for i := range maxVisitors + 10 {
			from := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)}), 32)
			if l.take(from) > 0 || l.take(from) == 0 {
				t.Fatalf("visitor %d has the wrong limit", i)
			}
		}
		if len(l.visitors) != maxVisitors {
			t.Errorf("%d visitors in memory", len(l.visitors))
		}
	})
}

func TestEveryLimitRecoversBeforeItIsForgotten(t *testing.T) {
	if listBurst*listEvery > forgetAfter || picksBurst*picksEvery > forgetAfter {
		t.Error("waiting until the address is forgotten would get around the limit")
	}
}

func TestAddress(t *testing.T) {
	for _, test := range []struct{ forwarded, connection, want string }{
		{"203.0.113.7", "10.0.0.1:1", "203.0.113.7/32"},
		{"198.51.100.1, 203.0.113.7", "10.0.0.1:1", "203.0.113.7/32"},
		{"198.51.100.1|203.0.113.7", "10.0.0.1:1", "203.0.113.7/32"}, // Two headers.
		{"::ffff:203.0.113.7", "10.0.0.1:1", "203.0.113.7/32"},
		{"2001:db8:1:2:3:4:5:6", "10.0.0.1:1", "2001:db8:1:2::/64"},
		{"", "127.0.0.1:1", "127.0.0.1/32"},
		{"unknown", "[::1]:1", "::/64"},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = test.connection
		for _, value := range strings.Split(test.forwarded, "|") {
			r.Header.Add("X-Forwarded-For", value)
		}
		if got := address(r).String(); got != test.want {
			t.Errorf("%q: got %s, want %s", test.forwarded, got, test.want)
		}
	}
}
