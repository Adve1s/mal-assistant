package api

import (
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// forgetAfter is how long an address is kept after its last request. The privacy policy
// promises it. By then every limit has recovered.
const forgetAfter = 10 * time.Minute

// maxVisitors keeps the memory small when requests come from very many addresses.
const maxVisitors = 10_000

// limiter gives each visitor a number of requests at once, and one more each time every passes.
type limiter struct {
	burst int
	every time.Duration

	mu       sync.Mutex
	visitors map[netip.Prefix]*visitor
}

type visitor struct {
	// free is when all requests are available again. Each request moves it later by every.
	free   time.Time
	last   time.Time   // The latest request.
	forget *time.Timer // Removes the visitor.
}

func newLimiter(burst int, every time.Duration) *limiter {
	return &limiter{burst: burst, every: every, visitors: map[netip.Prefix]*visitor{}}
}

// limit answers requests over the limit instead of next.
func (l *limiter) limit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if wait := l.take(address(r)); wait > 0 {
			problem{http.StatusTooManyRequests, "rate_limited", "Too many requests from this address.", seconds(wait)}.write(w)
			return
		}
		next(w, r)
	}
}

// take uses one request, or returns how long until there is one.
func (l *limiter) take(from netip.Prefix) (wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := time.Now()
	v := l.visitors[from]
	if v == nil {
		if len(l.visitors) >= maxVisitors {
			for address, other := range l.visitors { // A random one, whose limit starts anew.
				other.forget.Stop()
				delete(l.visitors, address)
				break
			}
		}
		v = &visitor{forget: time.AfterFunc(forgetAfter, func() { l.drop(from) })}
		l.visitors[from] = v
	} else {
		v.forget.Reset(forgetAfter)
	}
	v.last = now
	if v.free.Before(now) {
		v.free = now
	}
	if wait := v.free.Sub(now) - time.Duration(l.burst-1)*l.every; wait > 0 {
		return wait // Doesn't count, or a client that keeps trying would never get in.
	}
	v.free = v.free.Add(l.every)
	return 0
}

func (l *limiter) drop(from netip.Prefix) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// The visitor can have come back while this waited for the lock. The timer then runs again.
	if v := l.visitors[from]; v != nil && time.Since(v.last) >= forgetAfter {
		delete(l.visitors, from)
	}
}

// address returns whose limit r counts for. Caddy replaces what a visitor sends as
// X-Forwarded-For. Without Caddy, on the owner's PC, the header is missing.
func address(r *http.Request) netip.Prefix {
	forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	// The last one, which the nearest proxy added.
	ip, err := netip.ParseAddr(strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:]))
	if err != nil {
		connection, _ := netip.ParseAddrPort(r.RemoteAddr)
		ip = connection.Addr()
	}
	ip = ip.Unmap().WithZone("")
	bits := ip.BitLen()
	if ip.Is6() {
		bits = 64 // One visitor has at least this many addresses.
	}
	prefix, _ := ip.Prefix(bits) // Fails only without an IP. All such requests share a limit.
	return prefix
}
