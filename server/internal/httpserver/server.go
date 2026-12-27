// Package httpserver holds the routes and the HTTP server around them.
package httpserver

import (
	"io"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// New returns a server that is ready to Serve. website is the static site's root.
// dataHealth returns why the anime data is out of date, or nil. Its error is shown to
// anyone who asks. registerAPI adds the API's routes.
func New(logger *slog.Logger, website fs.FS, dataHealth func() error, registerAPI func(*http.ServeMux)) *http.Server {
	mux := http.NewServeMux()
	registerAPI(mux)
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("GET /health/data", func(w http.ResponseWriter, r *http.Request) {
		if err := dataHealth(); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		health(w, r)
	})
	mux.Handle("GET /", cached(http.FileServerFS(website)))

	return &http.Server{
		Handler: logRequests(logger, mux),
		// Covers headers and body. Without it, a client that never finishes its body
		// holds the connection open and blocks shutdown. Handlers may run for longer.
		ReadTimeout: 5 * time.Second,
		// Longer than the 2 minutes Caddy keeps idle connections, so that Caddy
		// rarely reuses a connection this side is closing.
		IdleTimeout: 3 * time.Minute,
		// net/http writes client addresses into some of its own messages. Discarding
		// them all also hides others, such as failures to accept connections.
		ErrorLog: log.New(io.Discard, "", 0),
	}
}

// cached tells browsers what they can keep. SvelteKit puts a hash of the content in the names
// under immutable, so those files never change. Embedded files have no date that a browser
// could ask about, so it gets the others, which are small, each time.
func cached(files http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := "no-cache"
		if strings.HasPrefix(r.URL.Path, "/_app/immutable/") {
			value = "max-age=31536000, immutable"
		}
		w.Header().Set("Cache-Control", value) // The file server removes it from errors.
		files.ServeHTTP(w, r)
	})
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	io.WriteString(w, "ok\n")
}
