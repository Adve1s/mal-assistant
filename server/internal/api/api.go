// Package api answers the requests of the website and future apps. docs/SPEC.md describes it.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/recommend"
)

// Starting values to tune.
const (
	// Each list costs at least one request to MAL, which all visitors share.
	listBurst = 10
	listEvery = 6 * time.Second

	picksBurst = 30
	picksEvery = 1 * time.Second

	maxWaiting    = 32               // Requests for picks that wait for the processor or use it.
	maxHeldBodies = 24 << 20         // For all requests for picks together. The container has 200 MB.
	uploadTime    = 20 * time.Second // For a long list on a slow connection.
	busyRetry     = 5 * time.Second
	// The catalogue is only missing in the first minutes of a new installation.
	noCatalogueRetry = 1 * time.Minute
)

const (
	maxListBody  = 1 << 10
	maxPicksBody = 2 << 20 // A list of everything on MAL is about 1.6 MB.
)

// Lists is the part of mal.Client that this package needs.
type Lists interface {
	UserList(ctx context.Context, username string) ([]mal.ListEntry, error)
}

// API has the handlers. It logs nothing, because all it sees is personal data.
type API struct {
	lists       Lists
	recommender *recommend.Recommender
	listLimit   *limiter
	picksLimit  *limiter
	held        atomic.Int64  // Bytes of the bodies in memory.
	waiting     chan struct{} // Holds a value for each request that has its body.
	working     chan struct{} // Holds a value for each of these that uses the processor.
}

// New returns an API that uses recommender, which must have a catalogue.
func New(lists Lists, recommender *recommend.Recommender) *API {
	return &API{
		lists:       lists,
		recommender: recommender,
		listLimit:   newLimiter(listBurst, listEvery),
		picksLimit:  newLimiter(picksBurst, picksEvery),
		waiting:     make(chan struct{}, maxWaiting),
		working:     make(chan struct{}, runtime.GOMAXPROCS(0)),
	}
}

// Register adds the routes to mux.
func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/list", a.listLimit.limit(a.list))
	mux.HandleFunc("POST /api/v1/recommendations", a.picksLimit.limit(a.recommendations))
	mux.HandleFunc("GET /api/v1/genres", a.genres)
}

// problem is an error answer. The code is for the client and the message for its developer.
type problem struct {
	status     int
	Code       string `json:"code"`
	Message    string `json:"message"`
	RetryAfter int    `json:"retryAfterSeconds,omitempty"`
}

func badRequest(message string) problem {
	return problem{status: http.StatusBadRequest, Code: "bad_request", Message: message}
}

func busy(retryAfter time.Duration) problem {
	return problem{http.StatusServiceUnavailable, "busy", "The server is busy.", seconds(retryAfter)}
}

func listEmpty() problem {
	return problem{status: http.StatusUnprocessableEntity, Code: "list_empty", Message: "The list has no anime."}
}

// seconds rounds up, so that nobody comes back too early.
func seconds(d time.Duration) int { return int(math.Ceil(d.Seconds())) }

func (p problem) write(w http.ResponseWriter) {
	writeJSON(w, p.status, map[string]problem{"error": p})
}

func writeJSON(w http.ResponseWriter, status int, answer any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(answer) // Fails only when the visitor has left.
}

// readBody reads body, which is that of a request or something around it. When that fails, it
// answers the request itself and returns nil.
func readBody(w http.ResponseWriter, body io.ReadCloser, limit int64) []byte {
	data, err := io.ReadAll(http.MaxBytesReader(w, body, limit))
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		p := badRequest("The body is too large.")
		p.status = http.StatusRequestEntityTooLarge
		p.write(w)
		return nil
	}
	if errors.Is(err, errHeld) {
		busy(busyRetry).write(w)
		return nil
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		p := busy(busyRetry) // The connection is slow, so another try can work.
		p.status = http.StatusRequestTimeout
		p.write(w)
		return nil
	}
	if err != nil {
		badRequest("The body is incomplete.").write(w)
		return nil
	}
	return data
}

// decode reads the one JSON value in body. Its errors are for the client's developer and quote
// nothing from the body.
func decode(body []byte, to any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields() // A misspelled filter would otherwise do nothing.
	if decoder.Decode(to) != nil {
		return errors.New("The body isn't JSON with the right fields.")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("The body has more than one JSON value.")
	}
	return nil
}

var errHeld = errors.New("the bodies in memory are too large together")

// heldBody counts what is read from a body in total, and fails when that gets over
// maxHeldBodies. It counts what has arrived and not what is announced, so that a client that
// sends nothing takes no space from others.
type heldBody struct {
	io.ReadCloser
	total *atomic.Int64
	own   int64
}

func (b *heldBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.own += int64(n)
	if b.total.Add(int64(n)) > maxHeldBodies {
		return n, errHeld
	}
	return n, err
}

// release must be called when the body is no longer needed.
func (b *heldBody) release() { b.total.Add(-b.own) }
