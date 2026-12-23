// Package maltest is a fake MAL API for tests.
package maltest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// ClientID is the only one the fake accepts.
const ClientID = "test-client-id"

// Entry is one anime on a fake list.
type Entry struct {
	ID     int
	Status string
	Score  int
}

// Request is one request the fake received.
type Request struct {
	At    time.Time
	Path  string
	Query url.Values
}

// Server is an http.Handler that answers like the MAL API.
type Server struct {
	mu       sync.Mutex
	lists    map[string][]Entry
	private  map[string]bool
	override http.HandlerFunc
	requests []Request
}

// SetList adds a user with a public list.
func (s *Server) SetList(username string, entries ...Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lists == nil {
		s.lists = map[string][]Entry{}
	}
	s.lists[username] = entries
}

// SetPrivate adds a user with a private list.
func (s *Server) SetPrivate(username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.private == nil {
		s.private = map[string]bool{}
	}
	s.private[username] = true
}

// Override answers every request with h until it is called with nil.
func (s *Server) Override(h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.override = h
}

// Requests returns everything received so far.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Answer always gives the same response.
func Answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=UTF-8")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

// Hang never answers.
func Hang(_ http.ResponseWriter, r *http.Request) {
	<-r.Context().Done()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.requests = append(s.requests, Request{time.Now(), r.URL.Path, r.URL.Query()})
	override := s.override
	s.mu.Unlock()

	if override != nil {
		override(w, r)
		return
	}
	if r.Header.Get("X-MAL-CLIENT-ID") != ClientID {
		Answer(http.StatusBadRequest, `{"message":"","error":"bad_request"}`)(w, r)
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{username}/animelist", s.animeList)
	mux.HandleFunc("GET /anime/ranking", Answer(http.StatusOK, `{"data":[],"paging":{}}`))
	mux.ServeHTTP(w, r)
}

func (s *Server) animeList(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	s.mu.Lock()
	entries, found := s.lists[username]
	private := s.private[username]
	s.mu.Unlock()

	// Both bodies were recorded from the real API in December 2026.
	if private {
		Answer(http.StatusForbidden, `{"message":"Access to this list has been restricted by the owner.","error":"not_permitted"}`)(w, r)
		return
	}
	if !found {
		Answer(http.StatusNotFound, `{"message":"","error":"not_found"}`)(w, r)
		return
	}

	query := r.URL.Query()
	limit, _ := strconv.Atoi(query.Get("limit"))
	limit = min(limit, 1000)
	offset, _ := strconv.Atoi(query.Get("offset"))
	start := min(offset, len(entries))
	end := min(start+limit, len(entries))

	data := []any{}
	for _, e := range entries[start:end] {
		data = append(data, map[string]any{
			"node":        map[string]any{"id": e.ID, "title": "Anime " + strconv.Itoa(e.ID)},
			"list_status": map[string]any{"status": e.Status, "score": e.Score},
		})
	}
	paging := map[string]string{}
	if end < len(entries) {
		query.Set("offset", strconv.Itoa(end))
		paging["next"] = "https://" + r.Host + r.URL.Path + "?" + query.Encode()
	}
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	json.NewEncoder(w).Encode(map[string]any{"data": data, "paging": paging})
}
