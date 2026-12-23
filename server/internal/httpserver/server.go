// Package httpserver holds the routes and the HTTP server around them.
package httpserver

import (
	"io"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"time"
)

// New returns a server that is ready to Serve. website is the static site's root.
func New(logger *slog.Logger, website fs.FS) *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	mux.Handle("GET /", http.FileServerFS(website))

	return &http.Server{
		Handler:           logRequests(logger, mux),
		ReadHeaderTimeout: 5 * time.Second,
		// Longer than the 2 minutes Caddy keeps idle connections, so that Caddy
		// never sends a request on a connection this side is closing.
		IdleTimeout: 3 * time.Minute,
		// net/http writes client addresses into its own messages.
		ErrorLog: log.New(io.Discard, "", 0),
	}
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "ok\n")
}
