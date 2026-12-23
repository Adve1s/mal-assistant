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

// Anime is one anime in the fake catalogue. JSON holds more of MAL's fields, such as
// `"mean":8.5`, and can be empty.
type Anime struct {
	ID        int
	JSON      string
	Relations []Relation
}

// Relation links an anime to another one.
type Relation struct {
	ID   int
	Type string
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
	anime    []Anime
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

// SetCatalogue replaces the catalogue. The order is that of the ranking.
func (s *Server) SetCatalogue(anime ...Anime) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.anime = anime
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
	mux.HandleFunc("GET /anime/ranking", s.ranking)
	mux.HandleFunc("GET /anime/{id}", s.details)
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

	start, end := page(r, 1000, len(entries))
	data := []any{}
	for _, e := range entries[start:end] {
		data = append(data, map[string]any{
			"node":        map[string]any{"id": e.ID, "title": "Anime " + strconv.Itoa(e.ID)},
			"list_status": map[string]any{"status": e.Status, "score": e.Score},
		})
	}
	writePage(w, r, data, end, len(entries))
}

func (s *Server) ranking(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	anime := s.anime
	s.mu.Unlock()

	start, end := page(r, 500, len(anime))
	data := []any{}
	for i, a := range anime[start:end] {
		data = append(data, map[string]any{"node": a.node(""), "ranking": map[string]any{"rank": start + i + 1}})
	}
	writePage(w, r, data, end, len(anime))
}

func (s *Server) details(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	anime := s.anime
	s.mu.Unlock()

	for _, a := range anime {
		if strconv.Itoa(a.ID) != r.PathValue("id") {
			continue
		}
		related := []any{}
		for _, to := range a.Relations {
			related = append(related, map[string]any{
				"node":          Anime{ID: to.ID}.node(""),
				"relation_type": to.Type,
			})
		}
		list, _ := json.Marshal(related)
		Answer(http.StatusOK, string(a.node(`"related_anime":`+string(list))))(w, r)
		return
	}
	Answer(http.StatusNotFound, `{"message":"","error":"not_found"}`)(w, r)
}

// node is the anime as a JSON object, with more fields added when they aren't empty.
func (a Anime) node(more string) json.RawMessage {
	id := strconv.Itoa(a.ID)
	fields := `"id":` + id + `,"title":"Anime ` + id + `"`
	for _, f := range []string{a.JSON, more} {
		if f != "" {
			fields += "," + f
		}
	}
	return json.RawMessage("{" + fields + "}")
}

// page returns the part of total items that r asks for.
func page(r *http.Request, maxLimit, total int) (start, end int) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	start = min(offset, total)
	return start, min(start+min(limit, maxLimit), total)
}

func writePage(w http.ResponseWriter, r *http.Request, data []any, end, total int) {
	paging := map[string]string{}
	if end < total {
		query := r.URL.Query()
		query.Set("offset", strconv.Itoa(end))
		paging["next"] = "https://" + r.Host + r.URL.Path + "?" + query.Encode()
	}
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	json.NewEncoder(w).Encode(map[string]any{"data": data, "paging": paging})
}
