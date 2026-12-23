package mal

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/mal/maltest"
)

// marker stands for a visitor's username and must never reach a log or an error.
const marker = "marker-username"

type fixture struct {
	*Client
	mal  *maltest.Server
	logs *bytes.Buffer
}

// run gives test a running client and a fake MAL. Everything inside uses synctest's
// fake clock, which jumps ahead whenever all goroutines wait. So the tests use the
// real delays and still finish at once.
func run(t *testing.T, test func(t *testing.T, f fixture)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		f := fixture{mal: &maltest.Server{}, logs: &bytes.Buffer{}}
		f.mal.SetList(marker, maltest.Entry{ID: 1, Status: "completed", Score: 9})

		server := httptest.NewTestServer(t, f.mal)
		f.Client = New(slog.New(slog.NewJSONHandler(f.logs, nil)), "http://mal.test", maltest.ClientID)
		f.http.Transport = server.Client().Transport // Reaches the in-memory server.

		ctx, cancel := context.WithCancel(t.Context())
		stopped := make(chan struct{})
		go func() {
			f.Run(ctx)
			close(stopped)
		}()

		test(t, f)

		cancel()
		<-stopped
		for _, private := range []string{marker, maltest.ClientID} {
			if strings.Contains(f.logs.String(), private) {
				t.Errorf("log contains %q: %s", private, f.logs)
			}
		}
	})
}

// list asks for the marker user's list.
func (f fixture) list(t *testing.T) error {
	_, err := f.UserList(t.Context(), marker)
	return err
}

// background makes a request the way a job would.
func (f fixture) background(t *testing.T) error {
	_, err := f.get(t.Context(), background, "/anime/ranking", nil)
	return err
}

// start runs call in a goroutine and returns once it waits. The channel gets its error.
func start(call func() error) <-chan error {
	done := make(chan error, 1)
	go func() { done <- call() }()
	synctest.Wait()
	return done
}

// received describes the requests MAL got, each with the seconds since the first.
func (f fixture) received() []string {
	var got []string
	requests := f.mal.Requests()
	for _, r := range requests {
		got = append(got, fmt.Sprintf("%.0fs %s", r.At.Sub(requests[0].At).Seconds(), r.Path))
	}
	return got
}

func assertReceived(t *testing.T, f fixture, want ...string) {
	t.Helper()
	if got := f.received(); !slices.Equal(got, want) {
		t.Errorf("MAL received\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func assertUnavailable(t *testing.T, err error, wantRetry time.Duration) {
	t.Helper()
	unavailable, ok := errors.AsType[*UnavailableError](err)
	if !ok {
		t.Fatalf("error = %v, want UnavailableError", err)
	}
	if unavailable.RetryAfter != wantRetry {
		t.Errorf("RetryAfter = %v, want %v", unavailable.RetryAfter, wantRetry)
	}
	if strings.Contains(err.Error(), marker) {
		t.Errorf("error contains the username: %v", err)
	}
}

const (
	listPath    = "/users/" + marker + "/animelist"
	rankingPath = "/anime/ranking"
)

func TestSpacing(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		var waiting []<-chan error
		for range 2 {
			waiting = append(waiting, start(func() error { return f.background(t) }))
		}
		for range 3 {
			waiting = append(waiting, start(func() error { return f.list(t) }))
		}
		for _, done := range waiting {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
		// The first background request found the queue empty. The second waits for the
		// visitors, and until 10 seconds after the first.
		assertReceived(t, f,
			"0s "+rankingPath,
			"1s "+listPath,
			"2s "+listPath,
			"3s "+listPath,
			"10s "+rankingPath,
		)
	})
}

func TestOneRequestAtATime(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		var running, most atomic.Int32
		f.mal.Override(func(w http.ResponseWriter, r *http.Request) {
			most.Store(max(most.Load(), running.Add(1)))
			time.Sleep(3 * time.Second)
			running.Add(-1)
			maltest.Answer(200, `{"data":[]}`)(w, r)
		})
		var waiting []<-chan error
		for range 4 {
			waiting = append(waiting, start(func() error { return f.list(t) }))
		}
		for _, done := range waiting {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
		if most.Load() != 1 {
			t.Errorf("%d requests at the same time, want 1", most.Load())
		}
		assertReceived(t, f, "0s "+listPath, "3s "+listPath, "6s "+listPath, "9s "+listPath)
	})
}

func TestStartedListGoesFirst(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.SetList("long", make([]maltest.Entry, 2500)...)
		long := start(func() error { _, err := f.UserList(t.Context(), "long"); return err })
		other := start(func() error { return f.list(t) })
		if err := errors.Join(<-long, <-other); err != nil {
			t.Error(err)
		}
		assertReceived(t, f,
			"0s /users/long/animelist", "1s /users/long/animelist", "2s /users/long/animelist",
			"3s "+listPath)
	})
}

func TestBlock(t *testing.T) {
	blocks := map[string]http.HandlerFunc{
		"429":                 maltest.Answer(429, ""),
		"403 without a body":  maltest.Answer(403, ""),
		"403 page":            maltest.Answer(403, "<html>Access Denied</html>"),
		"403 other message":   maltest.Answer(403, `{"message":"DoS detected","error":"not_permitted"}`),
		"403 other error":     maltest.Answer(403, `{"message":"Access to this list has been restricted by the owner.","error":"forbidden"}`),
		"403 near match body": maltest.Answer(403, `Access to this list has been restricted by the owner. not_permitted`),
	}
	for name, block := range blocks {
		t.Run(name, func(t *testing.T) {
			run(t, func(t *testing.T, f fixture) {
				f.mal.Override(func(w http.ResponseWriter, r *http.Request) {
					time.Sleep(2 * time.Second) // Leaves time for others to queue.
					block(w, r)
				})
				sent := start(func() error { return f.background(t) })
				queuedVisitor := start(func() error { return f.list(t) })
				queuedJob := start(func() error { return f.background(t) })
				for i, done := range []<-chan error{sent, queuedVisitor, queuedJob} {
					err := <-done
					assertUnavailable(t, err, firstProbe+resumeMargin)
					if u, _ := errors.AsType[*UnavailableError](err); u.NotSent != (i > 0) {
						t.Errorf("request %d: NotSent = %v", i, u.NotSent)
					}
				}
				assertReceived(t, f, "0s "+rankingPath)

				before := time.Now()
				assertUnavailable(t, f.list(t), firstProbe+resumeMargin)
				if waited := time.Since(before); waited != 0 {
					t.Errorf("visitor waited %v during a block, want an answer at once", waited)
				}
			})
		})
	}
}

func TestRecovery(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.Override(maltest.Answer(429, ""))
		assertUnavailable(t, f.list(t), firstProbe+resumeMargin)

		// Probes at 1, 3, 7, 15, 25 and 35 minutes: 1, 2, 4, 8, 10 and 10 minutes apart.
		time.Sleep(34 * time.Minute)
		assertUnavailable(t, f.list(t), 1*time.Minute+resumeMargin)
		f.mal.Override(nil)
		time.Sleep(1*time.Minute + 1*time.Second)
		if err := f.list(t); err != nil {
			t.Errorf("after recovery: %v", err)
		}
		assertReceived(t, f,
			"0s "+listPath,
			"60s "+rankingPath,
			"180s "+rankingPath,
			"420s "+rankingPath,
			"900s "+rankingPath,
			"1500s "+rankingPath,
			"2100s "+rankingPath,
			"2101s "+listPath,
		)

		// A later block starts over at the shortest delay.
		f.mal.Override(maltest.Answer(429, ""))
		assertUnavailable(t, f.list(t), firstProbe+resumeMargin)
	})
}

func TestVisitorsDoNotStopJobs(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		var jobs atomic.Int32
		go func() {
			for f.background(t) == nil {
				jobs.Add(1)
			}
		}()
		for range 20 { // 100 seconds of visitors, never 10 seconds apart.
			if err := f.list(t); err != nil {
				t.Fatal(err)
			}
			time.Sleep(5 * time.Second)
		}
		if jobs.Load() < 9 {
			t.Errorf("%d background jobs ran in 100 seconds, want one every 10", jobs.Load())
		}
		f.mal.Override(maltest.Answer(429, "")) // Ends the background loop.
		time.Sleep(20 * time.Second)
	})
}

func TestHugeListLetsVisitorsIn(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.SetList("huge", make([]maltest.Entry, 30_000)...)
		huge := start(func() error { _, err := f.UserList(t.Context(), "huge"); return err })
		began := time.Now()
		if err := f.list(t); err != nil {
			t.Error(err)
		}
		if waited := time.Since(began); waited != urgentPages*visitorSpacing {
			t.Errorf("visitor waited %v, want %v", waited, urgentPages*visitorSpacing)
		}
		if err := <-huge; err != nil {
			t.Error(err)
		}
	})
}

func TestHugeListGivesUpWhenOthersKeepComing(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.SetList("huge", make([]maltest.Entry, 30_000)...)
		huge := start(func() error { _, err := f.UserList(t.Context(), "huge"); return err })
		var others []<-chan error
		for range 40 { // As fast as MAL may be asked, so the line never empties.
			for range 2 {
				others = append(others, start(func() error { return f.list(t) }))
			}
			time.Sleep(time.Second)
		}
		select {
		case err := <-huge:
			if _, isBusy := errors.AsType[*BusyError](err); !isBusy {
				t.Errorf("error = %v, want BusyError", err)
			}
		default:
			t.Error("the huge list still waits after 40 seconds")
		}
		for _, done := range others {
			<-done
		}
	})
}

func TestCutOff429StopsCalls(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.Override(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(429)
			w.(http.Flusher).Flush()
			panic(http.ErrAbortHandler) // Drops the connection before the body ends.
		})
		assertUnavailable(t, f.list(t), firstProbe+resumeMargin)
		assertReceived(t, f, "0s "+listPath)
	})
}

func TestOneSlowListDoesNotStopCalls(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.SetList("other")
		f.mal.Override(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == listPath {
				maltest.Hang(w, r)
				return
			}
			maltest.Answer(200, `{"data":[]}`)(w, r)
		})
		for range 3 * maxNoAnswers {
			assertUnavailable(t, f.list(t), retryAfterFailure)
		}
		if _, err := f.UserList(t.Context(), "other"); err != nil {
			t.Errorf("other visitor: %v", err)
		}
	})
}

func TestGatewayTimeouts(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.Override(maltest.Answer(504, ""))
		for range maxNoAnswers - 1 {
			assertUnavailable(t, f.list(t), retryAfterFailure)
		}
		assertUnavailable(t, f.list(t), firstProbe+resumeMargin)
	})
}

func TestQueueForgetsTakenJobs(t *testing.T) {
	q := newQueue()
	if err := q.add(&job{priority: visitor, path: listPath}); err != nil {
		t.Fatal(err)
	}
	slots := q.waiting[visitor]
	q.take(time.Time{}, time.Time{})
	if slots[0] != nil {
		t.Error("the queue still holds a job, and so a username, after handing it out")
	}
}

func TestNoAnswer(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.Override(maltest.Hang)
		for range maxNoAnswers - 1 {
			assertUnavailable(t, f.list(t), retryAfterFailure)
		}
		f.mal.Override(nil)
		if err := f.list(t); err != nil { // Any answer restarts the count.
			t.Fatal(err)
		}

		f.mal.Override(maltest.Hang)
		for range maxNoAnswers - 1 {
			assertUnavailable(t, f.list(t), retryAfterFailure)
		}
		assertUnavailable(t, f.list(t), firstProbe+resumeMargin)
	})
}

func TestFailureThatIsNotABlock(t *testing.T) {
	failures := map[string]http.HandlerFunc{
		"server error":   maltest.Answer(503, marker),
		"not JSON":       maltest.Answer(200, marker),
		"no data field":  maltest.Answer(200, `{}`),
		"wrong type":     maltest.Answer(200, `{"data":"`+marker+`"}`),
		"cut off answer": maltest.Answer(200, `{"data":[{"node":{"id":1}`),
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
		},
	}
	for name, failure := range failures {
		t.Run(name, func(t *testing.T) {
			run(t, func(t *testing.T, f fixture) {
				f.mal.Override(failure)
				for range maxNoAnswers + 1 {
					assertUnavailable(t, f.list(t), retryAfterFailure)
				}
				for _, r := range f.mal.Requests() {
					if r.Path != listPath {
						t.Errorf("the client went on to %s", r.Path)
					}
				}
				f.mal.Override(nil)
				if err := f.list(t); err != nil {
					t.Errorf("next request: %v", err)
				}
			})
		})
	}
}

func TestBusyWhenLineIsLong(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		// One is sent at once. The last of the others starts just under 20 seconds later.
		waiting := []<-chan error{start(func() error { return f.list(t) })}
		time.Sleep(100 * time.Millisecond)
		for range 20 {
			waiting = append(waiting, start(func() error { return f.list(t) }))
		}
		before := time.Now()
		_, isBusy := errors.AsType[*BusyError](f.list(t))
		if !isBusy || time.Since(before) != 0 {
			t.Errorf("busy = %v after %v, want busy at once", isBusy, time.Since(before))
		}
		for _, done := range waiting {
			if err := <-done; err != nil {
				t.Errorf("visitor already in line: %v", err)
			}
		}
	})
}

func TestBusyWhenMALIsSlow(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.Override(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(14 * time.Second)
			maltest.Answer(200, `{"data":[]}`)(w, r)
		})
		began := time.Now()
		first := start(func() error { return f.list(t) })
		second := start(func() error { return f.list(t) })
		third := start(func() error { return f.list(t) })

		_, isBusy := errors.AsType[*BusyError](<-third)
		if !isBusy || time.Since(began) != maxWait {
			t.Errorf("busy = %v after %v, want busy after %v", isBusy, time.Since(began), maxWait)
		}
		// The second started after 14 seconds, so its answer may take past the limit.
		if err := errors.Join(<-first, <-second); err != nil {
			t.Error(err)
		}
		time.Sleep(time.Minute)
		assertReceived(t, f, "0s "+listPath, "14s "+listPath)
	})
}

func TestVisitorLeaves(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.Override(maltest.Hang)
		// More than enough to stop all calls if they counted as MAL not answering.
		for range maxNoAnswers + 1 {
			ctx, cancel := context.WithCancel(t.Context())
			running := start(func() error { _, err := f.UserList(ctx, marker); return err })
			time.Sleep(2 * time.Second)
			queued := start(func() error { _, err := f.UserList(ctx, marker); return err })
			cancel()
			for _, done := range []<-chan error{running, queued} {
				if err := <-done; !errors.Is(err, context.Canceled) {
					t.Errorf("error = %v, want context.Canceled", err)
				}
			}
		}
		if got := len(f.mal.Requests()); got != maxNoAnswers+1 {
			t.Errorf("MAL received %d requests, want none from the queued visitors", got)
		}
		f.mal.Override(nil)
		if err := f.list(t); err != nil {
			t.Errorf("next visitor: %v", err)
		}
	})
}

func TestRunStopsDuringCatalogueCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &maltest.Server{}
		fake.Override(maltest.Hang)
		server := httptest.NewTestServer(t, fake)
		logs := &bytes.Buffer{}
		c := New(slog.New(slog.NewJSONHandler(logs, nil)), "http://mal.test", maltest.ClientID)
		c.http.Transport = server.Client().Transport
		ctx, cancel := context.WithCancel(t.Context())
		go c.Run(ctx)

		for range maxNoAnswers - 1 {
			c.UserList(t.Context(), marker)
		}
		done := start(func() error { _, err := c.UserList(t.Context(), marker); return err })
		time.Sleep(requestTimeout + time.Second) // Now the catalogue request hangs.
		cancel()
		assertUnavailable(t, <-done, retryAfterFailure)
		if strings.Contains(logs.String(), "stopped") {
			t.Errorf("a shutdown was logged as a MAL failure: %s", logs)
		}
	})
}

func TestRunStopsDuringRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &maltest.Server{}
		fake.Override(maltest.Hang)
		server := httptest.NewTestServer(t, fake)
		c := New(slog.New(slog.DiscardHandler), "http://mal.test", maltest.ClientID)
		c.http.Transport = server.Client().Transport
		ctx, cancel := context.WithCancel(t.Context())
		go c.Run(ctx)

		done := start(func() error { _, err := c.UserList(t.Context(), marker); return err })
		began := time.Now()
		cancel()
		assertUnavailable(t, <-done, retryAfterFailure)
		if waited := time.Since(began); waited != 0 {
			t.Errorf("Run took %v to stop", waited)
		}
	})
}

// Uses a real network connection, unlike the tests above, and a server that prefers HTTP/2.
func TestTimeoutReplacesConnection(t *testing.T) {
	addresses := make(chan string, 3)
	hang := make(chan bool, 3)
	stop := make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addresses <- r.RemoteAddr
		if <-hang {
			// Unlike maltest.Hang, not until the client leaves: the empty answer sent then
			// can still arrive while the client is closing the connection.
			<-stop
		}
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	defer close(stop)

	c := New(slog.New(slog.DiscardHandler), server.URL, maltest.ClientID)
	transport := c.http.Transport.(*http.Transport)
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{}
	}
	// Only trusts the test server. The other settings decide the HTTP version, so keep them.
	transport.TLSClientConfig.RootCAs = server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	send := func(hangs bool) (address string, err error) {
		hang <- hangs
		timeout := 10 * time.Second
		if hangs {
			timeout = 200 * time.Millisecond
		}
		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()
		_, _, err = c.send(t.Context(), ctx, "/", nil)
		select {
		case address = <-addresses:
		default: // The request never reached the server.
		}
		return address, err
	}

	first, err := send(false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := send(true)
	if err == nil || second != first {
		t.Fatalf("second request: error = %v, addresses %s and %s, want a timeout on the same connection", err, first, second)
	}
	third, err := send(false)
	if err != nil || third == second {
		t.Errorf("third request: error = %v, same connection = %v, want a new one", err, third == second)
	}
}
