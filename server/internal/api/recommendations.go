package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/recommend"
)

type picksRequest struct {
	Entries       []entry `json:"entries"`
	NotInterested []int   `json:"notInterested"`
	Filters       struct {
		Genres      []int  `json:"genres"`
		Length      string `json:"length"`
		Popularity  string `json:"popularity"`
		HidePlanned bool   `json:"hidePlanned"`
	} `json:"filters"`
}

type picksAnswer struct {
	Level recommend.Level `json:"level"`
	Main  section         `json:"main"`
	New   section         `json:"new"`
}

type section struct {
	Matching int    `json:"matching"`
	Picks    []pick `json:"picks"`
}

type titles struct {
	ID           int    `json:"id"`
	Title        string `json:"title"`
	EnglishTitle string `json:"englishTitle,omitempty"` // Only when it differs.
}

type pick struct {
	titles
	Picture  string `json:"picture,omitempty"`
	Type     string `json:"type"`
	Episodes int    `json:"episodes,omitempty"`
	Year     int    `json:"year,omitempty"`
	Airing   bool   `json:"airing"` // Still airing.
	Planned  bool   `json:"planned"`

	Sequels        int  `json:"sequels,omitempty"`
	SequelMovies   int  `json:"sequelMovies,omitempty"`   // How many of them are movies.
	TotalEpisodes  int  `json:"totalEpisodes,omitempty"`  // With the sequels, unless all of those are movies.
	TotalIsMinimum bool `json:"totalIsMinimum,omitempty"` // A sequel has an unknown number of episodes.

	Because      []titles `json:"because,omitempty"`
	More         int      `json:"more,omitempty"`
	SharedGenres []string `json:"sharedGenres,omitempty"`
}

func (a *API) recommendations(w http.ResponseWriter, r *http.Request) {
	// Longer than the server's ReadTimeout. It fails only in tests, which have no connection.
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadTime))
	held := &heldBody{ReadCloser: r.Body, total: &a.held}
	defer held.release()
	body := readBody(w, held, maxPicksBody)
	if body == nil {
		return
	}
	answer, p := a.takeTurn(r.Context(), body)
	if p != nil {
		p.write(w)
		return
	}
	writeJSON(w, http.StatusOK, answer)
}

// takeTurn finds the picks when a processor is free. Taking turns gives most visitors their
// picks sooner than doing all at once, and needs less memory.
func (a *API) takeTurn(ctx context.Context, body []byte) (*picksAnswer, *problem) {
	select {
	case a.waiting <- struct{}{}:
		defer func() { <-a.waiting }()
	default:
		p := busy(busyRetry)
		return nil, &p
	}
	select {
	case a.working <- struct{}{}:
		defer func() { <-a.working }()
	case <-ctx.Done():
	}
	if ctx.Err() != nil { // The website drops a request when a filter changes again.
		p := left()
		return nil, &p
	}
	return a.findPicks(body)
}

func (a *API) findPicks(body []byte) (*picksAnswer, *problem) {
	request, err := readPicksRequest(body)
	if err != nil {
		p := badRequest(err.Error())
		return nil, &p
	}
	if len(request.Entries) == 0 {
		p := listEmpty()
		return nil, &p
	}
	if a.recommender.Snapshot().RefreshedAt.IsZero() {
		p := busy(noCatalogueRetry)
		return nil, &p
	}
	result := a.recommender.Recommend(request)
	// Names of genres don't change, so a newer snapshot than the result's does no harm.
	genres := a.recommender.Snapshot().Genres
	return &picksAnswer{result.Level, newSection(result.Main, genres), newSection(result.New, genres)}, nil
}

// readPicksRequest checks everything that recommend relies on. Its errors are for the client's
// developer and quote nothing from the body.
func readPicksRequest(body []byte) (recommend.Request, error) {
	var none recommend.Request
	// Checked before decoding, because an empty entry takes ten times as much memory as text.
	if bytes.Count(body, []byte("{")) > maxObjects {
		return none, errors.New("There are too many entries.")
	}
	var in picksRequest
	if err := decode(body, &in); err != nil {
		return none, err
	}

	request := recommend.Request{
		Entries:       make([]mal.ListEntry, len(in.Entries)),
		NotInterested: in.NotInterested,
		Filters: recommend.Filters{
			Genres:      in.Filters.Genres,
			Length:      recommend.Length(in.Filters.Length),
			Popularity:  recommend.Popularity(in.Filters.Popularity),
			HidePlanned: in.Filters.HidePlanned,
		},
	}
	ids := make([]int, len(in.Entries))
	for i, e := range in.Entries {
		request.Entries[i] = mal.ListEntry{AnimeID: e.ID, Status: e.Status, Score: e.Score}
		if !request.Entries[i].Valid() {
			return none, errors.New("An entry has an unknown id, status or score.")
		}
		ids[i] = e.ID
	}
	if !validIDs(ids) {
		return none, errors.New("An anime is in entries twice.")
	}
	if !validIDs(in.NotInterested) {
		return none, errors.New("An anime is in notInterested twice or has no valid id.")
	}
	if len(in.Filters.Genres) > maxGenres || !validIDs(in.Filters.Genres) {
		return none, errors.New("There are too many genres, or one is there twice or has no valid id.")
	}
	if !request.Filters.Valid() {
		return none, errors.New("Unknown length or popularity.")
	}
	return request, nil
}

// maxObjects is more than there are anime on MAL.
const maxObjects = 50_000

// maxGenres is more than MAL has. Each one makes the filter slower.
const maxGenres = 200

// validIDs says whether all are positive and none is there twice.
func validIDs(ids []int) bool {
	seen := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func newSection(s recommend.Section, genres map[int]string) section {
	out := section{Matching: s.Matching, Picks: make([]pick, len(s.Picks))} // Never null in JSON.
	for i, p := range s.Picks {
		out.Picks[i] = pick{
			titles:   newTitles(p.Anime),
			Picture:  p.Anime.Picture,
			Type:     p.Anime.Type,
			Episodes: p.Anime.Episodes,
			Year:     year(p.Anime),
			Airing:   p.Anime.Status == "currently_airing",
			Planned:  p.Planned,
			More:     p.More,

			Sequels:      p.Anime.Sequels.Count,
			SequelMovies: p.Anime.Sequels.Movies,
		}
		if s := p.Anime.Sequels; s.Count > s.Movies && p.Anime.Episodes > 0 {
			out.Picks[i].TotalEpisodes = p.Anime.Episodes + s.Episodes
			out.Picks[i].TotalIsMinimum = s.Minimum
		}
		for _, b := range p.Because {
			out.Picks[i].Because = append(out.Picks[i].Because, newTitles(b))
		}
		for _, id := range p.Shared {
			out.Picks[i].SharedGenres = append(out.Picks[i].SharedGenres, genres[id])
		}
	}
	return out
}

func newTitles(a *catalogue.Anime) titles {
	t := titles{ID: a.ID, Title: a.Title}
	if a.EnglishTitle != a.Title {
		t.EnglishTitle = a.EnglishTitle
	}
	return t
}

// year returns 0 when the year is unknown.
func year(a *catalogue.Anime) int {
	year, _ := strconv.Atoi(a.StartDate[:min(4, len(a.StartDate))])
	return year
}

type genre struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// genres lists the genres that a pick can have, by name.
func (a *API) genres(w http.ResponseWriter, _ *http.Request) {
	snapshot := a.recommender.Snapshot()
	if snapshot.RefreshedAt.IsZero() {
		busy(noCatalogueRetry).write(w)
		return
	}
	genres := []genre{}
	for _, id := range a.recommender.Genres() {
		genres = append(genres, genre{id, snapshot.Genres[id]})
	}
	slices.SortFunc(genres, func(a, b genre) int { return cmp.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, map[string][]genre{"genres": genres})
}
