package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/recommend"
	"github.com/Adve1s/mal-assistant/server/internal/scoring"
)

var model = func() *scoring.Model {
	m, err := scoring.Load()
	if err != nil {
		panic(err)
	}
	return m
}()

// fakeLists answers every username with the same list or error.
type fakeLists struct {
	list     []mal.ListEntry
	err      error
	username string // The latest one asked for.
}

func (f *fakeLists) UserList(_ context.Context, username string) ([]mal.ListEntry, error) {
	f.username = username
	return f.list, f.err
}

const newID = 1 << 30 // Not in the models.

func madeUp() *catalogue.Snapshot {
	var anime []*catalogue.Anime
	for i, id := range model.Candidates {
		anime = append(anime, &catalogue.Anime{ID: id, Title: fmt.Sprint("Anime ", id), EnglishTitle: fmt.Sprint("English ", id),
			Picture: "https://mal.test/l.jpg", Type: "tv", Status: "finished_airing", StartDate: "2015-04", Episodes: 12,
			Popularity: i + 1, ListUsers: 1_000_000 - 100*i, Score: 7, Genres: []int{1}, RelationsKnown: true})
	}
	anime = append(anime,
		&catalogue.Anime{ID: newID, Title: "Same", EnglishTitle: "Same", Type: "movie", Status: "currently_airing", StartDate: "2025",
			Popularity: 20_000, ListUsers: 20_000, Score: 8, Genres: []int{2, 1}, RelationsKnown: true},
		// Can't be picked, because nobody knows it.
		&catalogue.Anime{ID: newID + 2, Type: "tv", Status: "finished_airing", StartDate: "2010", Genres: []int{3}, RelationsKnown: true},
		&catalogue.Anime{ID: newID + 1, Type: "ova", Status: "finished_airing", Rating: "rx", Genres: []int{12}, RelationsKnown: true})
	return catalogue.NewSnapshot(time.Now(), anime, map[int]string{1: "Drama", 2: "Action", 3: "Racing", 12: "Hentai"})
}

func newTestAPI(lists Lists, snapshot *catalogue.Snapshot) (*API, http.Handler) {
	recommender := recommend.New(model)
	recommender.Use(snapshot)
	a := New(lists, recommender)
	mux := http.NewServeMux()
	a.Register(mux)
	return a, mux
}

func post(handler http.Handler, path string, body io.Reader) *httptest.ResponseRecorder {
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest("POST", path, body))
	return res
}

func assertProblem(t *testing.T, res *httptest.ResponseRecorder, status int, code string, retryAfter int) {
	t.Helper()
	var answer struct {
		Error struct {
			Code, Message     string
			RetryAfterSeconds int
		}
	}
	if err := json.Unmarshal(res.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	e := answer.Error
	if res.Code != status || e.Code != code || e.Message == "" || e.RetryAfterSeconds != retryAfter {
		t.Errorf("got %d %+v, want %d %s with retry after %d", res.Code, e, status, code, retryAfter)
	}
}

func TestList(t *testing.T) {
	lists := &fakeLists{list: []mal.ListEntry{{AnimeID: 1, Status: "completed", Score: 9}, {AnimeID: 21, Status: "plan_to_watch"}}}
	_, handler := newTestAPI(lists, madeUp())
	res := post(handler, "/api/v1/list", strings.NewReader(`{"username":" some_one "}`))
	want := `{"entries":[{"id":1,"status":"completed","score":9},{"id":21,"status":"plan_to_watch","score":0}]}`
	if res.Code != 200 || strings.TrimSpace(res.Body.String()) != want {
		t.Errorf("got %d %s, want %s", res.Code, res.Body, want)
	}
	if lists.username != "some_one" {
		t.Errorf("asked for %q", lists.username)
	}
	if got := res.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
}

func TestListProblems(t *testing.T) {
	const good = `{"username":"someone"}`
	for _, test := range []struct {
		name, body string
		err        error
		status     int
		code       string
		retryAfter int
	}{
		{"not found", good, mal.ErrUserNotFound, 404, "user_not_found", 0},
		{"private", good, mal.ErrListPrivate, 403, "list_private", 0},
		{"empty", good, nil, 422, "list_empty", 0},
		{"unavailable", good, &mal.UnavailableError{RetryAfter: 1500 * time.Millisecond}, 503, "mal_unavailable", 2},
		{"busy", good, &mal.BusyError{RetryAfter: 20 * time.Second}, 503, "busy", 20},
		{"visitor left", good, context.Canceled, 499, "busy", 5},
		{"no body", "", nil, 400, "bad_request", 0},
		{"no JSON", "someone", nil, 400, "bad_request", 0},
		{"unknown field", `{"username":"someone","name":"someone"}`, nil, 400, "bad_request", 0},
		{"no username", "{}", nil, 400, "bad_request", 0},
		{"invalid username", `{"username":"@me"}`, nil, 400, "bad_request", 0},
		{"too large", `{"username":"` + strings.Repeat("a", maxListBody) + `"}`, nil, 413, "bad_request", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, handler := newTestAPI(&fakeLists{err: test.err}, madeUp())
			assertProblem(t, post(handler, "/api/v1/list", strings.NewReader(test.body)), test.status, test.code, test.retryAfter)
		})
	}
}

// likedList is a list with n liked anime.
func likedList(n int) string {
	var entries []string
	for _, id := range model.Candidates[:n] {
		entries = append(entries, fmt.Sprintf(`{"id":%d,"status":"completed","score":8}`, id))
	}
	return strings.Join(entries, ",")
}

func TestRecommendations(t *testing.T) {
	_, handler := newTestAPI(nil, madeUp())
	ask := func(body string) map[string]any {
		t.Helper()
		res := post(handler, "/api/v1/recommendations", strings.NewReader(body))
		var answer map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &answer); err != nil || res.Code != 200 {
			t.Fatalf("got %d %s", res.Code, res.Body)
		}
		return answer
	}
	section := func(answer map[string]any, name string) (matching float64, picks []any) {
		s := answer[name].(map[string]any)
		return s["matching"].(float64), s["picks"].([]any) // Panics when picks is null.
	}

	planned := fmt.Sprintf(`{"id":%d,"status":"plan_to_watch","score":0}`, newID)
	answer := ask(`{"entries":[` + likedList(25) + "," + planned + `]}`)
	matching, picks := section(answer, "main")
	if answer["level"] != "personal" || len(picks) != 20 || matching < 20 {
		t.Errorf("got %v with %d picks of %v", answer["level"], len(picks), matching)
	}
	p := picks[0].(map[string]any)
	id := int(p["id"].(float64))
	because := p["because"].([]any)[0].(map[string]any)
	if p["title"] != fmt.Sprint("Anime ", id) || p["englishTitle"] != fmt.Sprint("English ", id) ||
		p["picture"] != "https://mal.test/l.jpg" || p["type"] != "tv" || p["episodes"] != 12.0 || p["year"] != 2015.0 ||
		p["planned"] != false || p["airing"] != false || because["title"] == "" || because["englishTitle"] == "" || p["more"].(float64) < 1 {
		t.Errorf("got %v", p)
	}

	_, picks = section(answer, "new")
	got, _ := json.Marshal(picks)
	want := fmt.Sprintf(`[{"airing":true,"id":%d,"planned":true,"sharedGenres":["Drama"],"title":"Same","type":"movie","year":2025}]`, newID)
	if string(got) != want {
		t.Errorf("new picks = %s, want %s", got, want)
	}

	// Each filter reaches the right field.
	for filters, wantNew := range map[string]float64{
		`{}`:                            1,
		`{"length":"","popularity":""}`: 1,
		`{"genres":[2]}`:                1,
		`{"genres":[3]}`:                0,
		`{"length":"movie"}`:            1,
		`{"length":"short"}`:            0,
		`{"length":"medium"}`:           0,
		`{"length":"long"}`:             0,
		`{"length":"very_long"}`:        0,
		`{"popularity":"hidden_gems"}`:  1,
		`{"popularity":"well_known"}`:   0,
		`{"hidePlanned":true}`:          0,
	} {
		answer := ask(`{"entries":[` + likedList(1) + "," + planned + `],"filters":` + filters + `}`)
		if matching, _ := section(answer, "new"); matching != wantNew || answer["level"] != "popular" {
			t.Errorf("%s: %v new ones match, want %v", filters, matching, wantNew)
		}
	}
	answer = ask(fmt.Sprintf(`{"entries":[%s],"notInterested":[%d]}`, likedList(5), newID))
	if matching, _ := section(answer, "new"); matching != 0 || answer["level"] != "basic" {
		t.Errorf("%v %v new ones match after hiding the only one", answer["level"], matching)
	}
}

func TestRecommendationProblems(t *testing.T) {
	for _, test := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"no body", "", 400, "bad_request"},
		{"two values", `{"entries":[` + likedList(1) + `]} {}`, 400, "bad_request"},
		{"unknown field", `{"entries":[` + likedList(1) + `],"filters":{"hide_planned":true}}`, 400, "bad_request"},
		{"no entries", `{}`, 422, "list_empty"},
		{"no ID", `{"entries":[{"status":"completed","score":1}]}`, 400, "bad_request"},
		{"unknown status", `{"entries":[{"id":1,"status":"seen","score":1}]}`, 400, "bad_request"},
		{"score over 10", `{"entries":[{"id":1,"status":"completed","score":11}]}`, 400, "bad_request"},
		{"negative score", `{"entries":[{"id":1,"status":"completed","score":-1}]}`, 400, "bad_request"},
		{"same entry twice", `{"entries":[` + likedList(1) + "," + likedList(1) + `]}`, 400, "bad_request"},
		{"same not interested twice", `{"entries":[` + likedList(1) + `],"notInterested":[1,2,1]}`, 400, "bad_request"},
		{"not interested in no anime", `{"entries":[` + likedList(1) + `],"notInterested":[0]}`, 400, "bad_request"},
		{"same genre twice", `{"entries":[` + likedList(1) + `],"filters":{"genres":[1,1]}}`, 400, "bad_request"},
		{"too many genres", `{"entries":[` + likedList(1) + `],"filters":{"genres":[1` + manyGenres() + `]}}`, 400, "bad_request"},
		{"too many entries", `{"entries":[{}` + strings.Repeat(",{}", maxObjects) + `]}`, 400, "bad_request"},
		{"unknown length", `{"entries":[` + likedList(1) + `],"filters":{"length":"any"}}`, 400, "bad_request"},
		{"unknown popularity", `{"entries":[` + likedList(1) + `],"filters":{"popularity":"any"}}`, 400, "bad_request"},
		{"too large", strings.Repeat(" ", maxPicksBody+1), 413, "bad_request"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, handler := newTestAPI(nil, madeUp())
			assertProblem(t, post(handler, "/api/v1/recommendations", strings.NewReader(test.body)), test.status, test.code, 0)
		})
	}
	_, handler := newTestAPI(nil, madeUp())
	assertProblem(t, post(handler, "/api/v1/recommendations", iotest.ErrReader(errors.New("cut off"))), 400, "bad_request", 0)
	assertProblem(t, post(handler, "/api/v1/recommendations", iotest.ErrReader(os.ErrDeadlineExceeded)), 408, "busy", 5)
}

func manyGenres() string {
	var ids strings.Builder
	for id := range maxGenres {
		fmt.Fprintf(&ids, ",%d", id+2)
	}
	return ids.String()
}

func TestTooManyWaitingRequests(t *testing.T) {
	a, handler := newTestAPI(nil, madeUp())
	for range maxWaiting {
		a.waiting <- struct{}{}
	}
	body := `{"entries":[` + likedList(1) + `]}`
	assertProblem(t, post(handler, "/api/v1/recommendations", strings.NewReader(body)), 503, "busy", 5)
	<-a.waiting
	for range 2 { // The first one gives its place back.
		if res := post(handler, "/api/v1/recommendations", strings.NewReader(body)); res.Code != 200 {
			t.Errorf("status = %d after one has finished", res.Code)
		}
	}
}

func TestBodiesInMemory(t *testing.T) {
	a, handler := newTestAPI(nil, madeUp())
	body := `{"entries":[` + likedList(1) + `]}`
	a.held.Store(maxHeldBodies - int64(len(body)) + 1)
	assertProblem(t, post(handler, "/api/v1/recommendations", strings.NewReader(body)), 503, "busy", 5)
	a.held.Add(-1)
	for range 2 { // Both the refused and the answered request give their space back.
		if res := post(handler, "/api/v1/recommendations", strings.NewReader(body)); res.Code != 200 {
			t.Errorf("status = %d when the body fits", res.Code)
		}
	}
}

func TestVisitorLeavesWhileWaiting(t *testing.T) {
	a, handler := newTestAPI(nil, madeUp())
	for range cap(a.working) {
		a.working <- struct{}{}
	}
	ctx, leave := context.WithCancel(t.Context())
	leave()
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequestWithContext(ctx, "POST", "/api/v1/recommendations", strings.NewReader(`{}`)))
	assertProblem(t, res, 499, "busy", 5)
	if len(a.waiting) != 0 || len(a.working) != cap(a.working) {
		t.Errorf("%d waiting and %d working after the visitor left", len(a.waiting), len(a.working))
	}
}

// A real connection, because the server's own timeout is shorter than the one for uploads.
func TestSlowUpload(t *testing.T) {
	_, handler := newTestAPI(nil, madeUp())
	server := httptest.NewUnstartedServer(handler)
	server.Config.ReadTimeout = 100 * time.Millisecond
	server.Start()
	defer server.Close()
	reader, writer := io.Pipe()
	go func() {
		io.WriteString(writer, `{"entries":[`)
		time.Sleep(300 * time.Millisecond)
		io.WriteString(writer, likedList(1)+`]}`)
		writer.Close()
	}()
	res, err := http.Post(server.URL+"/api/v1/recommendations", "application/json", reader)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Errorf("status = %d", res.StatusCode)
	}
}

func TestGenres(t *testing.T) {
	_, handler := newTestAPI(nil, madeUp())
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest("GET", "/api/v1/genres", nil))
	want := `{"genres":[{"id":2,"name":"Action"},{"id":1,"name":"Drama"}]}`
	if res.Code != 200 || strings.TrimSpace(res.Body.String()) != want {
		t.Errorf("got %d %s, want %s", res.Code, res.Body, want)
	}
}

func TestNoCatalogue(t *testing.T) {
	_, handler := newTestAPI(nil, catalogue.NewSnapshot(time.Time{}, nil, nil))
	assertProblem(t, post(handler, "/api/v1/recommendations", strings.NewReader(`{"entries":[`+likedList(1)+`]}`)), 503, "busy", 60)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest("GET", "/api/v1/genres", nil))
	assertProblem(t, res, 503, "busy", 60)
}

func TestSequelsInPicks(t *testing.T) {
	for _, test := range []struct {
		name  string
		anime catalogue.Anime
		want  string // The end of the JSON.
	}{
		{"none", catalogue.Anime{Type: "tv", Episodes: 12}, `"planned":false}`},
		{"known", catalogue.Anime{Type: "tv", Episodes: 12, Sequels: catalogue.Sequels{Count: 3, Movies: 1, Episodes: 37}},
			`"planned":false,"sequels":3,"sequelMovies":1,"totalEpisodes":49}`},
		{"announced", catalogue.Anime{Type: "tv", Episodes: 12, Sequels: catalogue.Sequels{Count: 1, UnknownSeasons: 1, Minimum: true}},
			`"planned":false,"sequels":1,"totalEpisodes":12,"totalIsMinimum":true}`},
		{"only movies", catalogue.Anime{Type: "tv", Episodes: 12, Sequels: catalogue.Sequels{Count: 2, Movies: 2, Episodes: 2}},
			`"planned":false,"sequels":2,"sequelMovies":2}`},
		{"series after a movie", catalogue.Anime{Type: "movie", Episodes: 1, Sequels: catalogue.Sequels{Count: 1, Episodes: 12}},
			`"planned":false,"sequels":1,"totalEpisodes":13}`},
		{"of a series of unknown length", catalogue.Anime{Type: "tv", Sequels: catalogue.Sequels{Count: 1, Episodes: 12}}, `"planned":false,"sequels":1}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := json.Marshal(newSection(recommend.Section{Picks: []recommend.Pick{{Anime: &test.anime}}}, nil).Picks[0])
			if err != nil || !strings.HasSuffix(string(got), test.want) {
				t.Errorf("got %s, want it to end with %s", got, test.want)
			}
		})
	}
}
