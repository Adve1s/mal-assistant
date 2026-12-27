// Package api answers the requests of the website and future apps. docs/SPEC.md describes it.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"runtime"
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

	maxOpen   = 32 // Requests for picks at the same time. Their bodies must fit in memory.
	busyRetry = 5 * time.Second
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
	open        chan struct{} // Holds a value for each open request for picks.
	working     chan struct{} // Holds a value for each one that uses the processor.
}

// New returns an API that uses recommender, which must have a catalogue.
func New(lists Lists, recommender *recommend.Recommender) *API {
	return &API{
		lists:       lists,
		recommender: recommender,
		listLimit:   newLimiter(listBurst, listEvery),
		picksLimit:  newLimiter(picksBurst, picksEvery),
		open:        make(chan struct{}, maxOpen),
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

// readBody returns nil and answers the request itself when the body is too large or incomplete.
func readBody(w http.ResponseWriter, r *http.Request, limit int64) []byte {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
		p := badRequest("The body is too large.")
		p.status = http.StatusRequestEntityTooLarge
		p.write(w)
		return nil
	}
	if err != nil {
		badRequest("The body is incomplete.").write(w)
		return nil
	}
	return body
}
