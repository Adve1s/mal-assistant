package recommend

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
)

// The rows of the short-list table.
func TestLevels(t *testing.T) {
	snapshot := withNew(nil)
	for _, test := range []struct {
		liked int
		want  Level
	}{{0, Popular}, {4, Popular}, {5, Basic}, {19, Basic}, {20, Personal}} {
		entries := []mal.ListEntry{
			// None of these is a liked anime that the models know.
			{AnimeID: unknownID, Status: "completed"},
			{AnimeID: model.Candidates[len(model.Candidates)-1], Status: "plan_to_watch"},
			{AnimeID: model.Candidates[len(model.Candidates)-2], Status: "dropped"},
		}
		for _, id := range model.Candidates[:test.liked] {
			entries = append(entries, mal.ListEntry{AnimeID: id, Status: "completed"})
		}
		got := recommendAll(snapshot, Request{Entries: entries})
		if got.Level != test.want || len(got.Main.Picks) != maxPicks || len(got.New.Picks) != maxNew {
			t.Errorf("%d liked: got %d %s picks and %d new ones, want %s", test.liked, len(got.Main.Picks), got.Level, len(got.New.Picks), test.want)
		}
		for _, p := range got.Main.Picks {
			if (len(p.Because) > 0) != (test.want != Popular) || len(p.Shared) > 0 {
				t.Errorf("%d liked: pick %d has reasons %v and genres %v", test.liked, p.Anime.ID, p.Because, p.Shared)
			}
		}
		for _, p := range got.New.Picks {
			if (len(p.Shared) > 0) != (test.want != Popular) || len(p.Because) > 0 {
				t.Errorf("%d liked: new pick %d has genres %v and reasons %v", test.liked, p.Anime.ID, p.Shared, p.Because)
			}
		}
	}
}

const (
	firstNewID = unknownID + 1
	allNew     = 15
)

// withNew is madeUp with anime for the New section, the most popular first.
func withNew(change func(byID map[int]*catalogue.Anime)) *catalogue.Snapshot {
	s := madeUp(nil)
	anime := s.Anime
	for i := range allNew {
		anime = append(anime, &catalogue.Anime{ID: firstNewID + i, Type: "tv", Status: "finished_airing", StartDate: "2025-01-01",
			Episodes: 12, ListUsers: 100_000 - 1000*i, Score: 7, Genres: []int{1}, RelationsKnown: true})
	}
	byID := map[int]*catalogue.Anime{}
	for _, a := range anime {
		byID[a.ID] = a
	}
	if change != nil {
		change(byID)
	}
	return catalogue.NewSnapshot(s.RefreshedAt, anime, nil)
}

// Each case changes the best new anime.
func TestNewRules(t *testing.T) {
	for _, test := range []struct {
		name    string
		change  func(a *catalogue.Anime)
		request Request
		gone    bool
	}{
		{name: "nothing"},
		{name: "too old", change: func(a *catalogue.Anime) { a.StartDate = "2024-12-31" }, gone: true},
		{name: "only the year known", change: func(a *catalogue.Anime) { a.StartDate = "2025" }},
		{name: "too few list users", change: func(a *catalogue.Anime) { a.ListUsers = 9_999 }, gone: true},
		{name: "no score", change: func(a *catalogue.Anime) { a.Score = 0 }, gone: true},
		{name: "not aired", change: func(a *catalogue.Anime) { a.Status = "not_yet_aired" }, gone: true},
		{name: "explicit", change: func(a *catalogue.Anime) { a.Rating = "rx" }, gone: true},
		{name: "relations unknown", change: func(a *catalogue.Anime) { a.RelationsKnown = false }, gone: true},
		{name: "sequel", change: func(a *catalogue.Anime) {
			a.Relations = []catalogue.Relation{{AnimeID: liked[0].AnimeID, Type: "prequel"}}
		}, gone: true},
		{name: "franchise on the list", change: func(a *catalogue.Anime) {
			a.Relations = []catalogue.Relation{{AnimeID: liked[0].AnimeID, Type: "alternative_version"}}
		}, request: Request{Entries: liked}, gone: true},
		{name: "in the franchise of a less popular one", change: func(a *catalogue.Anime) {
			a.Relations = []catalogue.Relation{{AnimeID: firstNewID + 1, Type: "alternative_version"}}
		}},
		{name: "on the list", request: Request{Entries: []mal.ListEntry{{AnimeID: firstNewID, Status: "watching"}}}, gone: true},
		{name: "planned", request: Request{Entries: []mal.ListEntry{{AnimeID: firstNewID, Status: "plan_to_watch"}}}},
		{name: "planned and hidden", request: Request{Entries: []mal.ListEntry{{AnimeID: firstNewID, Status: "plan_to_watch"}},
			Filters: Filters{HidePlanned: true}}, gone: true},
		{name: "not interested", request: Request{NotInterested: []int{firstNewID}}, gone: true},
		{name: "filtered", change: func(a *catalogue.Anime) { a.Type = "movie" }, request: Request{Filters: Filters{Length: Short}}, gone: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := recommendAll(withNew(func(byID map[int]*catalogue.Anime) {
				if test.change != nil {
					test.change(byID[firstNewID])
				}
			}), test.request).New
			first := firstNewID
			if test.gone {
				first++
			}
			if len(got.Picks) != maxNew || got.Picks[0].Anime.ID != first {
				t.Errorf("got %v, want %d first", ids(got.Picks), first)
			}
			want := allNew + firstNewID - first
			if test.name == "in the franchise of a less popular one" {
				want--
			}
			if got.Matching != want {
				t.Errorf("%d match, want %d", got.Matching, want)
			}
		})
	}
}

func TestNewFavoursRecentAnime(t *testing.T) {
	const recent = firstNewID + allNew - 1 // The least popular.
	snapshot := withNew(func(byID map[int]*catalogue.Anime) { byID[recent].StartDate = "2026-10-01" })
	if got := ids(recommendAll(snapshot, Request{}).New.Picks); got[0] != recent {
		t.Errorf("got %v, want %d first", got, recent)
	}
}

func TestPopularIgnoresAge(t *testing.T) {
	want := ids(recommendAll(madeUp(nil), Request{}).Main.Picks)
	recent := madeUp(func(byID map[int]*catalogue.Anime) { byID[want[len(want)-1]].StartDate = "2026-10-01" })
	if got := ids(recommendAll(recent, Request{}).Main.Picks); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPlannedBadgeOnNew(t *testing.T) {
	entries := []mal.ListEntry{{AnimeID: firstNewID, Status: "plan_to_watch"}}
	for i, p := range recommendAll(withNew(nil), Request{Entries: entries}).New.Picks {
		if p.Planned != (i == 0) {
			t.Errorf("place %d: planned = %v", i+1, p.Planned)
		}
	}
}

// Two of the new anime are the only ones like what this visitor likes, or doesn't want.
func TestNewFollowsTaste(t *testing.T) {
	const special = 2
	alike := []int{firstNewID + allNew - 1, firstNewID + allNew - 2}
	// The visitor's favourites according to the models get the special genre.
	scores, usual := standardise(model.Score(liked).Scores), standardise(model.Score(completed(model.Candidates[:typicalSeen])).Scores)
	above := make([]float64, len(scores))
	for i := range scores {
		above[i] = scores[i] - usual[i]
	}
	snapshot := withNew(func(byID map[int]*catalogue.Anime) {
		for _, i := range highest(above, nearestKnown) {
			byID[model.Candidates[i]].Genres = []int{special}
		}
		for _, id := range alike {
			byID[id].Genres = []int{special}
		}
	})
	place := func(request Request) int {
		return slices.Index(ids(recommendAll(snapshot, request).New.Picks), alike[0])
	}

	if got := place(Request{}); got != -1 {
		t.Errorf("without a list it has place %d", got)
	}
	withList := place(Request{Entries: liked})
	if withList == -1 {
		t.Error("the list doesn't bring it in")
	}
	if got := place(Request{Entries: liked, NotInterested: []int{alike[1]}}); withList >= 0 && got >= 0 && got <= withList {
		t.Errorf("hiding a similar one changes its place from %d to %d", withList, got)
	}
}

func completed(animeIDs []int) []mal.ListEntry {
	var entries []mal.ListEntry
	for _, id := range animeIDs {
		entries = append(entries, mal.ListEntry{AnimeID: id, Status: "completed"})
	}
	return entries
}

// The popular list and the New section lose 0.25 x the standardised similarity.
func TestLowerSimilar(t *testing.T) {
	anime := []*catalogue.Anime{{ID: 1, Genres: []int{1}}, {ID: 2, Genres: []int{1}}, {ID: 3, Genres: []int{2}}, {ID: 4, Genres: []int{2}}}
	p := &prepared{snapshot: catalogue.NewSnapshot(madeUp(nil).RefreshedAt, anime, nil), rarity: newRarity(anime)}
	g := p.newGroup(anime, listUsers(anime))
	for _, test := range []struct {
		notInterested []int
		want          []float64
	}{
		{nil, []float64{0, 0, 0, 0}},
		{[]int{99}, []float64{0, 0, 0, 0}},
		{[]int{1}, []float64{-0.25, -0.25, 0.25, 0.25}},
		{[]int{1, 2}, []float64{-0.25, -0.25, 0.25, 0.25}}, // The average, not the sum.
	} {
		scores := make([]float64, len(anime))
		p.lowerSimilar(scores, g, test.notInterested)
		if !almostEqual(scores, test.want) {
			t.Errorf("%v: got %v, want %v", test.notInterested, scores, test.want)
		}
	}
}

// The same cases as in training/test_training.py.
func TestListUsersForAge(t *testing.T) {
	var anime []*catalogue.Anime
	for _, date := range []string{"2026-09-18", "2025-11-22", "2026-12-20", "2026-11-27", "2026-11", "2026"} {
		anime = append(anime, &catalogue.Anime{ListUsers: 10_000, StartDate: date})
	}
	got := listUsersForAge(anime, madeUp(nil).RefreshedAt)
	for i, days := range []float64{100, 400, 90, 90, 90, 360} {
		if want := math.Log(10_000 / math.Pow(days, 0.75)); math.Abs(got[i]-want) > 1e-9 {
			t.Errorf("%s: got %v, want %v", anime[i].StartDate, got[i], want)
		}
	}
}

// The same cases as in training/test_training.py.
func TestContentSimilarity(t *testing.T) {
	anime := []*catalogue.Anime{
		{ID: 1, Genres: []int{1, 2}, Studios: []int{1}, StartDate: "2020-01"},
		{ID: 2, Genres: []int{1, 2}, Studios: []int{1}, StartDate: "2020-01"},
		{ID: 3, Genres: []int{3}, Studios: []int{2}},
		{ID: 4, Genres: []int{1}, StartDate: "2030-04"},
	}
	p := &prepared{rarity: newRarity(anime)}
	g := p.newGroup(anime, listUsers(anime))
	common, rare := math.Log(4.0/3), math.Log(4.0/2)
	partly := 0.5*common/math.Hypot(common, rare) + 0.1/math.E
	// All have the same source, type and rating, which then count for nothing.
	if got, want := p.similarity(g, g.profiles[:1]), []float64{0.8, 0.8, 0, partly}; !almostEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got, want := p.similarity(g, g.profiles[1:3]), []float64{0.4, 0.4, 0.35, partly / 2}; !almostEqual(got, want) {
		t.Errorf("average: got %v, want %v", got, want)
	}
}

func TestSharedGenres(t *testing.T) {
	// Genre 1 is common, 2 and 3 are rarer, and 4 is on no liked anime.
	anime := []*catalogue.Anime{
		{ID: 1, Genres: []int{1, 2, 3}}, {ID: 2, Genres: []int{1, 2}}, {ID: 3, Genres: []int{1}},
		{ID: 4, Genres: []int{1, 3}}, {ID: 5, Genres: []int{1, 4}}, {ID: 6},
	}
	p := &prepared{snapshot: catalogue.NewSnapshot(madeUp(nil).RefreshedAt, anime, nil), rarity: newRarity(anime)}
	for _, test := range []struct {
		name   string
		genres []int
		liked  []int
		want   []int
	}{
		{"the two that say most", []int{1, 3, 2}, []int{1, 2, 3}, []int{2, 3}},
		{"only shared ones", []int{1, 4}, []int{1, 2}, []int{1}},
		{"nothing shared", []int{4}, []int{1}, nil},
		{"nothing liked", []int{1}, nil, nil},
	} {
		if got := p.sharedGenres(&catalogue.Anime{Genres: test.genres}, p.countGenres(test.liked)); !slices.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
}

func TestHighest(t *testing.T) {
	values := []float64{3, 1, 5, 3, 4}
	for n, want := range [][]int{{}, {2}, {2, 4}, {2, 4, 0}, {2, 4, 0, 3}, {2, 4, 0, 3, 1}, {2, 4, 0, 3, 1}} {
		if n > 0 {
			if got := highest(values, n); !slices.Equal(got, want) {
				t.Errorf("%d: got %v, want %v", n, got, want)
			}
		}
	}
}

func TestNothingMatches(t *testing.T) {
	for _, entries := range [][]mal.ListEntry{nil, liked} {
		got := recommendAll(withNew(nil), Request{Entries: entries, Filters: Filters{Genres: []int{99}}})
		if len(got.Main.Picks)+got.Main.Matching+len(got.New.Picks)+got.New.Matching > 0 {
			t.Errorf("%d entries: got %d and %d picks", len(entries), got.Main.Matching, got.New.Matching)
		}
	}
}

// Before the first refresh there is nothing to pick, which must not fail.
func TestEmptyCatalogue(t *testing.T) {
	got := recommendAll(catalogue.NewSnapshot(time.Time{}, nil, nil), Request{Entries: liked, NotInterested: []int{1}})
	if len(got.Main.Picks) > 0 || len(got.New.Picks) > 0 {
		t.Errorf("got %d and %d picks", len(got.Main.Picks), len(got.New.Picks))
	}
}

func almostEqual(a, b []float64) bool {
	return slices.EqualFunc(a, b, func(x, y float64) bool { return math.Abs(x-y) < 1e-9 })
}
