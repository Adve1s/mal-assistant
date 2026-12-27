// Package mal reads from the official MyAnimeList API, one request at a time.
package mal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// BaseURL is the real API. Tests, and internal/mal/maltest/fakemal, use a fake one.
const BaseURL = "https://api.myanimelist.net/v2"

// Starting values to tune.
const (
	visitorSpacing    = 1 * time.Second  // Between any two requests.
	backgroundSpacing = 10 * time.Second // Between two background jobs.
	maxWait           = 20 * time.Second // For a visitor's request to start.
	requestTimeout    = 15 * time.Second

	maxNoAnswers  = 3 // Requests without an answer in a row before the catalogue is tried too.
	firstProbe    = 1 * time.Minute
	maxProbeDelay = 10 * time.Minute

	resumeMargin      = requestTimeout   // Time for a probe to finish.
	retryAfterFailure = 30 * time.Second // After a failure that doesn't stop calls.
)

// maxBody is far above any real answer. It protects the server's small memory.
const maxBody = 16 << 20

// Client makes every MAL call. Its methods can be used from several goroutines, but
// they only get answers while Run is running.
type Client struct {
	log      *slog.Logger
	http     *http.Client
	baseURL  string
	clientID string
	queue    *queue
	failures failures

	// Used only by Run, so they need no lock.
	lastStart      time.Time
	lastBackground time.Time
	noAnswers      int           // In a row.
	probeDelay     time.Duration // 0 while calls are allowed.
}

func New(log *slog.Logger, baseURL, clientID string) *Client {
	// HTTP/1 closes a connection when a request on it times out. HTTP/2 would keep using
	// it, so after a network failure every request could time out for many minutes.
	// Not a clone of http.DefaultTransport, which would still offer HTTP/2 to the server.
	transport := &http.Transport{
		Proxy:     http.ProxyFromEnvironment,
		Protocols: new(http.Protocols),
		// Go goes on connecting after the request has timed out, so that needs its own limits.
		DialContext:         (&net.Dialer{Timeout: requestTimeout}).DialContext,
		TLSHandshakeTimeout: requestTimeout,
		IdleConnTimeout:     90 * time.Second,
	}
	transport.Protocols.SetHTTP1(true)
	return &Client{
		log: log,
		http: &http.Client{
			Transport: transport,
			// Following a redirect would send the Client ID to wherever it points.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		baseURL:  baseURL,
		clientID: clientID,
		queue:    newQueue(),
	}
}

// UseTransport replaces how requests are sent, so that other packages' tests can reach a fake
// server. Call it before Run.
func (c *Client) UseTransport(t http.RoundTripper) { c.http.Transport = t }

// Run sends the queued requests until ctx is cancelled. Call it once, in its own
// goroutine, and stop it only after everything that uses the client.
func (c *Client) Run(ctx context.Context) {
	for {
		if c.probeDelay > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(c.probeDelay):
				c.probe(ctx)
			}
			continue
		}
		j := c.queue.next(ctx, c.lastStart, c.lastBackground)
		if j == nil {
			return
		}
		if j.priority == background {
			c.lastBackground = time.Now()
		}
		body, err := c.answer(ctx, j)
		j.done <- result{body, err}
	}
}

// get queues a request and waits for its answer.
func (c *Client) get(ctx context.Context, p priority, path string, query url.Values) ([]byte, error) {
	j := &job{ctx: ctx, priority: p, path: path, query: query, done: make(chan result, 1)}
	if err := c.queue.add(j); err != nil {
		return nil, err
	}
	var tooLong <-chan time.Time // While nil, its case below never happens.
	if p == visitor || p == latePage {
		tooLong = time.After(maxWait)
	}
	for {
		select {
		case r := <-j.done:
			return r.body, r.err
		case <-ctx.Done():
			c.queue.remove(j)
			return nil, ctx.Err()
		case <-tooLong:
			if c.queue.remove(j) {
				return nil, &BusyError{RetryAfter: maxWait}
			}
			// The request has started, so keep waiting for its answer.
		}
	}
}

// answer sends j and decides what the response means, for j and for later calls.
func (c *Client) answer(ctx context.Context, j *job) ([]byte, error) {
	status, body, err := c.send(ctx, j.ctx, j.path, j.query)
	if j.ctx.Err() == nil && ctx.Err() == nil {
		// Only what MAL sends for a request it accepted counts as working.
		c.failures.record(err == nil && (status == http.StatusOK || status == http.StatusNotFound ||
			status == http.StatusForbidden && isPrivateList(body)))
	}
	if status == http.StatusTooManyRequests {
		// A block even if the body was cut off or the visitor has left.
		c.log.Warn("MAL refused a request", "status", status)
		return nil, c.stopCalls()
	}
	if err != nil {
		// A cancelled request says nothing about MAL.
		if j.ctx.Err() != nil {
			return nil, j.ctx.Err()
		}
		if ctx.Err() != nil {
			return nil, &UnavailableError{RetryAfter: retryAfterFailure}
		}
	}
	if err != nil || status == http.StatusGatewayTimeout {
		c.noAnswers++
		c.log.Warn("no answer from MAL", "in_a_row", c.noAnswers)
		if c.noAnswers >= maxNoAnswers {
			// They could all be one visitor retrying a list that MAL is slow to load.
			status, ok := c.catalogueAnswers(ctx)
			if ctx.Err() != nil {
				return nil, &UnavailableError{RetryAfter: retryAfterFailure}
			}
			if !ok {
				c.log.Warn("no answer for the catalogue either", "status", status)
				return nil, c.stopCalls()
			}
			c.noAnswers = 0
		}
		return nil, &UnavailableError{RetryAfter: retryAfterFailure}
	}
	c.noAnswers = 0

	switch {
	case status == http.StatusOK:
		return body, nil
	case status == http.StatusNotFound:
		return nil, errNotFound
	case status == http.StatusForbidden && isPrivateList(body):
		return nil, ErrListPrivate
	}
	c.log.Warn("MAL refused a request", "status", status)
	if status == http.StatusForbidden {
		return nil, c.stopCalls()
	}
	return nil, &UnavailableError{RetryAfter: retryAfterFailure}
}

// send makes one request. Its error means there was no complete answer, though the
// status is set if that much arrived. The error doesn't say why: net/http's own error contains the URL, and so the username.
func (c *Client) send(runCtx, callerCtx context.Context, path string, query url.Values) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(callerCtx, requestTimeout)
	defer cancel()
	// A context has one parent, so pass on runCtx's cancellation by hand.
	defer context.AfterFunc(runCtx, cancel)()

	errNoAnswer := errors.New("no answer from MAL")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return 0, nil, errNoAnswer
	}
	req.Header.Set("X-MAL-CLIENT-ID", c.clientID)

	c.lastStart = time.Now()
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, errNoAnswer
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return res.StatusCode, nil, errNoAnswer
	}
	return res.StatusCode, body, nil
}

// FailingFor returns how long every call to MAL has failed: the time from the first
// failure since the last success to the latest one. It doesn't grow while there is no
// reason to call MAL.
func (c *Client) FailingFor() time.Duration {
	c.failures.mu.Lock()
	defer c.failures.mu.Unlock()
	return c.failures.latest.Sub(c.failures.first)
}

// failures remembers the calls that failed since the last success.
type failures struct {
	mu            sync.Mutex
	first, latest time.Time // Both zero after a success.
}

func (f *failures) record(ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if ok {
		f.first, f.latest = time.Time{}, time.Time{}
		return
	}
	f.latest = time.Now()
	if f.first.IsZero() {
		f.first = f.latest
	}
}

// stopCalls fails everything that waits and makes Run probe until MAL answers again.
// Its error is for the request that caused it.
func (c *Client) stopCalls() error {
	c.probeDelay = firstProbe
	c.log.Warn("MAL calls stopped", "next_try_seconds", c.probeDelay.Seconds())
	c.queue.pause(time.Now().Add(c.probeDelay))
	return &UnavailableError{RetryAfter: c.probeDelay + resumeMargin}
}

// catalogueAnswers checks whether MAL works at all. It asks for the catalogue and not
// for a visitor's list, because one odd username could then keep everyone out.
func (c *Client) catalogueAnswers(ctx context.Context) (status int, ok bool) {
	select {
	case <-ctx.Done():
		return 0, false
	case <-time.After(time.Until(c.lastStart.Add(visitorSpacing))):
	}
	status, _, err := c.send(ctx, ctx, "/anime/ranking", url.Values{
		"ranking_type": {"bypopularity"},
		"limit":        {"1"},
	})
	ok = err == nil && status == http.StatusOK
	if ctx.Err() == nil {
		c.failures.record(ok)
	}
	return status, ok
}

// probe allows calls again if MAL answers, and otherwise waits longer.
func (c *Client) probe(ctx context.Context) {
	status, ok := c.catalogueAnswers(ctx)
	if ctx.Err() != nil {
		return
	}
	if ok {
		c.log.Info("MAL calls resumed")
		c.probeDelay, c.noAnswers = 0, 0
		c.queue.resume()
		return
	}
	c.probeDelay = min(2*c.probeDelay, maxProbeDelay)
	c.log.Warn("MAL still unavailable", "status", status, "next_try_seconds", c.probeDelay.Seconds())
	c.queue.pause(time.Now().Add(c.probeDelay))
}

// isPrivateList matches the exact body recorded from a private list in December 2026.
// MAL also uses 403 to block clients, so anything else counts as a block.
func isPrivateList(body []byte) bool {
	var answer struct{ Message, Error string }
	return json.Unmarshal(body, &answer) == nil &&
		answer.Error == "not_permitted" &&
		answer.Message == "Access to this list has been restricted by the owner."
}
