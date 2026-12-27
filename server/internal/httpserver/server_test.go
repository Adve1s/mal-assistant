package httpserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Adve1s/mal-assistant/server/internal/website"
)

// marker stands for personal data and must never reach the log.
const marker = "marker-username"

// noAPI registers no routes.
func noAPI(*http.ServeMux) {}

// healthy is a dataHealth without problems.
func healthy() error { return nil }

func newTestServer() (http.Handler, *bytes.Buffer) {
	logs := &bytes.Buffer{}
	files := fstest.MapFS{
		"index.html":  {Data: []byte("home page")},
		"_app/app.js": {Data: []byte("script")},
	}
	return New(slog.New(slog.NewJSONHandler(logs, nil)), files, healthy, noAPI).Handler, logs
}

func TestRoutes(t *testing.T) {
	tests := []struct {
		name, method, path string
		wantStatus         int
		wantBody           string
		wantRoute          string
	}{
		{"health", "GET", "/health", 200, "ok\n", "GET /health"},
		{"data health", "GET", "/health/data", 200, "ok\n", "GET /health/data"},
		{"home page", "GET", "/", 200, "home page", "GET /"},
		{"site file", "GET", "/_app/app.js", 200, "script", "GET /"},
		{"missing file", "GET", "/" + marker, 404, "", "GET /"},
		{"wrong method", "POST", "/" + marker, 405, "", "none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler, logs := newTestServer()
			req := httptest.NewRequest(tt.method, tt.path+"?user="+marker, strings.NewReader(marker))
			req.Header.Set("User-Agent", marker)
			req.Header.Set("X-Forwarded-For", "203.0.113.7")
			req.RemoteAddr = "203.0.113.8:1234"
			res := httptest.NewRecorder()

			handler.ServeHTTP(res, req)

			if res.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", res.Code, tt.wantStatus)
			}
			if tt.wantBody != "" && res.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", res.Body, tt.wantBody)
			}
			var entry struct {
				Route  string
				Status int
			}
			if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
				t.Fatalf("want one JSON log line, got %q: %v", logs, err)
			}
			if entry.Route != tt.wantRoute || entry.Status != tt.wantStatus {
				t.Errorf("logged %+v, want route %q and status %d", entry, tt.wantRoute, tt.wantStatus)
			}
			assertNoPersonalData(t, logs.String())
		})
	}
}

func TestCaching(t *testing.T) {
	handler := New(slog.New(slog.DiscardHandler), fstest.MapFS{
		"index.html":            {Data: []byte("home page")},
		"_app/immutable/app.js": {Data: []byte("script")},
	}, healthy, noAPI).Handler
	for path, want := range map[string]string{
		"/":                        "no-cache",
		"/_app/immutable/app.js":   "max-age=31536000, immutable",
		"/_app/immutable/older.js": "", // Missing, perhaps only during a deploy.
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
		if got := res.Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control = %q, want %q", path, got, want)
		}
	}
}

func TestDataHealthProblem(t *testing.T) {
	handler := New(slog.New(slog.DiscardHandler), fstest.MapFS{}, func() error {
		return errors.New("the catalogue is 80 hours old")
	}, noAPI).Handler
	for path, want := range map[string]int{"/health/data": 503, "/health": 200} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", path, nil))
		if res.Code != want {
			t.Errorf("%s: status = %d, want %d", path, res.Code, want)
		}
		if want == 503 && !strings.Contains(res.Body.String(), "80 hours old") {
			t.Errorf("%s: body = %q, want the reason", path, res.Body)
		}
	}
}

func TestPanicBeforeResponse(t *testing.T) {
	logs := &bytes.Buffer{}
	handler := logRequests(slog.New(slog.NewJSONHandler(logs, nil)), http.HandlerFunc(
		func(http.ResponseWriter, *http.Request) { panic("failed for " + marker) }))
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, httptest.NewRequest("GET", "/", nil))

	if res.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", res.Code)
	}
	if strings.Contains(res.Body.String(), marker) {
		t.Errorf("response contains the panic value: %q", res.Body)
	}
	if !strings.Contains(logs.String(), "server_test.go") {
		t.Errorf("log has no stack trace: %s", logs)
	}
	assertNoPersonalData(t, logs.String())
}

func TestPanicDuringResponse(t *testing.T) {
	logs := &bytes.Buffer{}
	handler := logRequests(slog.New(slog.NewJSONHandler(logs, nil)), http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, "half")
			panic(marker)
		}))

	defer func() {
		if got := recover(); got != http.ErrAbortHandler {
			t.Errorf("panic = %v, want http.ErrAbortHandler", got)
		}
		assertNoPersonalData(t, logs.String())
	}()
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
}

func TestServerSettings(t *testing.T) {
	server := New(slog.New(slog.DiscardHandler), fstest.MapFS{}, healthy, noAPI)

	if server.ReadTimeout <= 0 {
		t.Error("no ReadTimeout: an unfinished request body would block shutdown")
	}
	// A nil ErrorLog means the standard logger, which would print client addresses.
	if server.ErrorLog == nil || server.ErrorLog.Writer() != io.Discard {
		t.Error("net/http's own messages are not discarded")
	}
}

func TestEmbeddedWebsite(t *testing.T) {
	handler := New(slog.New(slog.DiscardHandler), website.Files(), healthy, noAPI).Handler
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, httptest.NewRequest("GET", "/", nil))

	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "<html") {
		t.Errorf("status = %d, body = %q, want the embedded page", res.Code, res.Body)
	}
}

func assertNoPersonalData(t *testing.T, logs string) {
	t.Helper()
	for _, private := range []string{marker, "203.0.113"} {
		if strings.Contains(logs, private) {
			t.Errorf("log contains %q: %s", private, logs)
		}
	}
}
