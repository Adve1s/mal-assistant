package httpserver

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"
)

// logRequests logs each request and turns panics into a 500. It must never log
// anything the visitor sent: no path, query, headers, body or address.
func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}

		// Deferred, so it also runs when next panics.
		defer func() {
			panicked := recover()
			responseStarted := rec.status != 0
			if panicked != nil {
				// Only the type: the value could contain a username.
				logger.Error("panic", "type", fmt.Sprintf("%T", panicked), "stack", string(debug.Stack()))
				if !responseStarted {
					http.Error(rec, "internal server error", http.StatusInternalServerError)
				}
			}

			// The mux has filled in the pattern on r by now.
			route := r.Pattern
			if route == "" {
				route = "none"
			}
			status := rec.status
			if status == 0 {
				status = http.StatusOK // What net/http sends when a handler writes nothing.
			}
			logger.Info("request", "route", route, "status", status, "duration_ms", time.Since(start).Milliseconds())

			if panicked != nil && responseStarted {
				// Drops the connection, so the client can't mistake half a response for a whole one.
				panic(http.ErrAbortHandler)
			}
		}()

		next.ServeHTTP(rec, r)
	})
}

// statusRecorder remembers the status code, which http.ResponseWriter doesn't expose.
type statusRecorder struct {
	http.ResponseWriter
	status int // 0 until the response starts
}

func (rec *statusRecorder) WriteHeader(status int) {
	if rec.status == 0 {
		rec.status = status
	}
	rec.ResponseWriter.WriteHeader(status)
}

func (rec *statusRecorder) Write(b []byte) (int, error) {
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	return rec.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the original writer.
func (rec *statusRecorder) Unwrap() http.ResponseWriter {
	return rec.ResponseWriter
}
