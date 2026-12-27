package recommend

import (
	"cmp"
	"slices"
	"testing"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/scoring"
)

var model = func() *scoring.Model {
	m, err := scoring.Load()
	if err != nil {
		panic(err)
	}
	return m
}()

// liked is a list of well-known anime, so there are plenty of picks with reasons. Five are
// liked, which is enough for personal picks.
var liked = []mal.ListEntry{
	{AnimeID: 16498, Status: "completed", Score: 10}, // Attack on Titan
	{AnimeID: 1535, Status: "completed", Score: 10},  // Death Note
	{AnimeID: 5114, Status: "completed", Score: 10},  // Fullmetal Alchemist: Brotherhood
	{AnimeID: 9253, Status: "completed", Score: 10},  // Steins;Gate
	{AnimeID: 30276, Status: "completed", Score: 8},  // One Punch Man
	{AnimeID: 11061, Status: "completed", Score: 10}, // Hunter x Hunter
}

func recommendAll(snapshot *catalogue.Snapshot, request Request) Result {
	r := New(model)
	r.Use(snapshot)
	return r.Recommend(request)
}

func recommendMain(snapshot *catalogue.Snapshot, request Request) Section {
	return recommendAll(snapshot, request).Main
}

const unknownID = 1 << 30 // In the made-up catalogue, but not in the models.

// madeUp returns a snapshot of all candidates and unknownID, where the rules and filters below
// allow everything. change can break that for some.
func madeUp(change func(byID map[int]*catalogue.Anime)) *catalogue.Snapshot {
	var anime []*catalogue.Anime
	byID := map[int]*catalogue.Anime{}
	for i, id := range append(slices.Clone(model.Candidates), unknownID) {
		a := &catalogue.Anime{ID: id, Type: "tv", Status: "finished_airing", StartDate: "2015", Episodes: 12,
			Popularity: i + 1, ListUsers: 1_000_000 - 100*i, Score: 7, Genres: []int{1}, RelationsKnown: true}
		anime = append(anime, a)
		byID[id] = a
	}
	if change != nil {
		change(byID)
	}
	return catalogue.NewSnapshot(time.Date(2026, 12, 27, 21, 0, 0, 0, time.UTC), anime, nil)
}

func ids(picks []Pick) []int {
	var ids []int
	for _, p := range picks {
		ids = append(ids, p.Anime.ID)
	}
	return ids
}

// Each case breaks a rule for the best pick, which must then be gone without changing the others.
func TestRules(t *testing.T) {
	before := recommendMain(madeUp(nil), Request{Entries: liked})
	if len(before.Picks) != maxPicks || before.Matching <= maxPicks {
		t.Fatalf("got %d picks of %d", len(before.Picks), before.Matching)
	}
	first, second, fourth := before.Picks[0].Anime.ID, before.Picks[1].Anime.ID, before.Picks[3].Anime.ID
	if first < second || fourth < second {
		t.Fatalf("the order of the IDs %d, %d and %d doesn't fit the cases below", first, second, fourth)
	}
	other := model.Candidates[slices.IndexFunc(model.Candidates, func(id int) bool {
		return !slices.Contains(ids(before.Picks), id) && !slices.ContainsFunc(liked, func(e mal.ListEntry) bool { return e.AnimeID == id })
	})]

	for _, test := range []struct {
		name    string
		change  func(byID map[int]*catalogue.Anime)
		entries []mal.ListEntry // Added to the list.
		filters Filters
		gone    int // The only one of the picks that must be gone, or 0.
	}{
		{name: "nothing"},
		{name: "explicit", change: func(byID map[int]*catalogue.Anime) { byID[first].Rating = "rx" }, gone: first},
		{name: "gone from the catalogue", change: func(byID map[int]*catalogue.Anime) { byID[first].ID = -1 }, gone: first},
		{name: "franchise on the list", change: func(byID map[int]*catalogue.Anime) {
			byID[first].Relations = []catalogue.Relation{{AnimeID: liked[0].AnimeID, Type: "side_story"}}
		}, gone: first},
		{name: "unscored and dropped", change: func(byID map[int]*catalogue.Anime) {
			byID[first].Relations = []catalogue.Relation{{AnimeID: other, Type: "side_story"}}
		}, entries: []mal.ListEntry{{AnimeID: other, Status: "dropped"}}, gone: first},
		{name: "unscored and on hold", change: func(byID map[int]*catalogue.Anime) {
			byID[first].Relations = []catalogue.Relation{{AnimeID: other, Type: "side_story"}}
		}, entries: []mal.ListEntry{{AnimeID: other, Status: "on_hold"}}, gone: first},
		{name: "franchise planned", change: func(byID map[int]*catalogue.Anime) {
			byID[first].Relations = []catalogue.Relation{{AnimeID: other, Type: "side_story"}}
		}, entries: []mal.ListEntry{{AnimeID: other, Status: "plan_to_watch"}}},
		{name: "franchise planned and hidden", change: func(byID map[int]*catalogue.Anime) {
			byID[first].Relations = []catalogue.Relation{{AnimeID: other, Type: "side_story"}}
		}, entries: []mal.ListEntry{{AnimeID: other, Status: "plan_to_watch"}}, filters: Filters{HidePlanned: true}, gone: first},
		{name: "planned", entries: []mal.ListEntry{{AnimeID: first, Status: "plan_to_watch"}}},
		{name: "planned and hidden", entries: []mal.ListEntry{{AnimeID: first, Status: "plan_to_watch"}}, filters: Filters{HidePlanned: true}, gone: first},
		{name: "in the franchise of a better one with a higher ID", change: func(byID map[int]*catalogue.Anime) {
			byID[second].Relations = []catalogue.Relation{{AnimeID: first, Type: "alternative_version"}}
		}, gone: second},
		{name: "in the franchise of a better one with a lower ID", change: func(byID map[int]*catalogue.Anime) {
			byID[fourth].Relations = []catalogue.Relation{{AnimeID: second, Type: "alternative_version"}}
		}, gone: fourth},
		{name: "in the franchise of a better one that is filtered", change: func(byID map[int]*catalogue.Anime) {
			byID[second].Relations = []catalogue.Relation{{AnimeID: first, Type: "alternative_version"}}
			byID[first].Genres = []int{2}
		}, filters: Filters{Genres: []int{1}}, gone: first},
		{name: "filtered", change: func(byID map[int]*catalogue.Anime) { byID[first].Genres = []int{2} }, filters: Filters{Genres: []int{1}}, gone: first},
	} {
		t.Run(test.name, func(t *testing.T) {
			after := recommendMain(madeUp(test.change), Request{Entries: append(slices.Clone(liked), test.entries...), Filters: test.filters})
			want := slices.DeleteFunc(ids(before.Picks), func(id int) bool { return id == test.gone })
			got := ids(after.Picks)
			if len(got) != maxPicks || !slices.Equal(got[:len(want)], want) {
				t.Errorf("got  %v\nwant %v", got, want)
			}
		})
	}
}

func TestPlannedBadge(t *testing.T) {
	first := recommendMain(madeUp(nil), Request{Entries: liked}).Picks[0].Anime.ID
	entries := append(slices.Clone(liked), mal.ListEntry{AnimeID: first, Status: "plan_to_watch"})
	for i, p := range recommendMain(madeUp(nil), Request{Entries: entries}).Picks {
		if p.Planned != (i == 0) {
			t.Errorf("place %d: planned = %v", i+1, p.Planned)
		}
	}
}

func TestNotInterested(t *testing.T) {
	snapshot := madeUp(nil)
	before := recommendMain(snapshot, Request{Entries: liked})
	first := before.Picks[0].Anime.ID

	// A second anime of the franchise, which would be a pick without the first.
	sibling := before.Picks[1].Anime.ID
	related := madeUp(func(byID map[int]*catalogue.Anime) {
		byID[sibling].Relations = []catalogue.Relation{{AnimeID: first, Type: "sequel"}}
	})
	after := ids(recommendMain(related, Request{Entries: liked, NotInterested: []int{first}}).Picks)
	if slices.Contains(after, first) || slices.Contains(after, sibling) {
		t.Error("the franchise is still there")
	}

	// The others lose 4 x the similarity.
	scores := model.Score(liked).Scores
	similarity := model.Similarity([]int{first})
	var want []int
	for i, id := range model.Candidates {
		scores[i] -= 4 * similarity[i]
		if id != first && !slices.ContainsFunc(liked, func(e mal.ListEntry) bool { return e.AnimeID == id }) {
			want = append(want, id)
		}
	}
	score := func(id int) float64 {
		i, _ := slices.BinarySearch(model.Candidates, id)
		return scores[i]
	}
	slices.SortFunc(want, func(a, b int) int { return cmp.Compare(score(b), score(a)) })
	if got := ids(recommendMain(snapshot, Request{Entries: liked, NotInterested: []int{first}}).Picks); !slices.Equal(got, want[:maxPicks]) {
		t.Errorf("got  %v\nwant %v", got, want[:maxPicks])
	}

	// One that the net doesn't know only hides its franchise.
	withUnknown := madeUp(func(byID map[int]*catalogue.Anime) {
		byID[first].Relations = []catalogue.Relation{{AnimeID: unknownID, Type: "sequel"}}
	})
	got := ids(recommendMain(withUnknown, Request{Entries: liked, NotInterested: []int{unknownID}}).Picks)
	if !slices.Equal(got[:maxPicks-1], ids(before.Picks)[1:]) {
		t.Errorf("got  %v\nwant %v without the first", got, ids(before.Picks))
	}
}

// "Not interested" changes the order, but never which others can be picks.
func TestNotInterestedHidesNothingElse(t *testing.T) {
	snapshot := madeUp(nil)
	before := recommendMain(snapshot, Request{Entries: liked})
	for _, p := range before.Picks[:3] {
		if got := recommendMain(snapshot, Request{Entries: liked, NotInterested: []int{p.Anime.ID}}).Matching; got != before.Matching-1 {
			t.Errorf("without %d: %d match, want %d", p.Anime.ID, got, before.Matching-1)
		}
	}
}

func TestReasons(t *testing.T) {
	// Attack on Titan and Death Note become one franchise.
	snapshot := madeUp(func(byID map[int]*catalogue.Anime) {
		byID[liked[0].AnimeID].Relations = []catalogue.Relation{{AnimeID: liked[1].AnimeID, Type: "sequel"}}
	})
	both := 0
	for _, p := range recommendMain(snapshot, Request{Entries: liked}).Picks {
		if len(p.Because) == 0 || len(p.Because) > 2 || len(p.Because)+p.More > len(liked) {
			t.Errorf("anime %d has %d reasons and %d more", p.Anime.ID, len(p.Because), p.More)
		}
		if len(p.Because) == 2 {
			both++
			if p.Because[0].Franchise == p.Because[1].Franchise {
				t.Errorf("anime %d has two reasons from one franchise", p.Anime.ID)
			}
		}
	}
	if both == 0 {
		t.Error("no pick has two reasons")
	}
}

func TestExplain(t *testing.T) {
	a := &catalogue.Anime{ID: 1}
	b := &catalogue.Anime{ID: 2, Relations: []catalogue.Relation{{AnimeID: 1, Type: "prequel"}}}
	c, d := &catalogue.Anime{ID: 3}, &catalogue.Anime{ID: 4}
	snapshot := catalogue.NewSnapshot(time.Time{}, []*catalogue.Anime{a, b, c, d}, nil)
	for _, test := range []struct {
		name    string
		reasons []int
		because []*catalogue.Anime
		more    int
	}{
		{"none", nil, nil, 0},
		{"one", []int{1}, []*catalogue.Anime{a}, 0},
		{"two", []int{3, 1}, []*catalogue.Anime{c, a}, 0},
		{"more", []int{3, 1, 4}, []*catalogue.Anime{c, a}, 1},
		{"one franchise", []int{1, 2}, []*catalogue.Anime{a}, 1},
		{"second from another franchise", []int{1, 2, 3}, []*catalogue.Anime{a, c}, 1},
		{"no longer listed", []int{99, 1}, []*catalogue.Anime{a}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reasons []scoring.Reason
			for _, id := range test.reasons {
				reasons = append(reasons, scoring.Reason{AnimeID: id, Adds: 1})
			}
			because, more := explain(snapshot, reasons)
			if !slices.Equal(because, test.because) || more != test.more {
				t.Errorf("got %v and %d more", because, more)
			}
		})
	}
}

// Without a limit there are Matching picks, all above the average score and each with a reason.
func TestFewMatches(t *testing.T) {
	const rare = 2
	all := recommendMain(madeUp(nil), Request{Entries: liked})
	scores := model.Score(liked).Scores
	average := mean(scores)
	above, below := all.Picks[5].Anime.ID, 0
	for i, s := range scores {
		if s < average {
			below = model.Candidates[i]
			break
		}
	}
	got := recommendMain(madeUp(func(byID map[int]*catalogue.Anime) {
		byID[above].Genres = []int{1, rare}
		byID[below].Genres = []int{1, rare}
	}), Request{Entries: liked, Filters: Filters{Genres: []int{rare}}})
	if got.Matching != 1 || !slices.Equal(ids(got.Picks), []int{above}) {
		t.Errorf("got %v of %d, want %d", ids(got.Picks), got.Matching, above)
	}
}

// Without the 5 liked anime that personal picks need, everyone gets the most popular ones.
func TestPopular(t *testing.T) {
	snapshot := madeUp(nil)
	all := recommendMain(snapshot, Request{})
	if want := model.Candidates[:maxPicks]; !slices.Equal(ids(all.Picks), want) { // madeUp gives the first ones the most list users.
		t.Errorf("got  %v\nwant %v", ids(all.Picks), want)
	}
	if all.Matching <= maxPicks || all.Matching >= len(model.Candidates) {
		t.Errorf("%d of %d are better than average", all.Matching, len(model.Candidates))
	}
	first, second, third := all.Picks[0].Anime.ID, all.Picks[1].Anime.ID, all.Picks[2].Anime.ID
	got := recommendMain(snapshot, Request{
		Entries:       []mal.ListEntry{{AnimeID: first, Status: "dropped"}, {AnimeID: third, Status: "plan_to_watch"}},
		NotInterested: []int{second},
	})
	if got.Picks[0].Anime.ID != third || !got.Picks[0].Planned || got.Matching != all.Matching-2 {
		t.Errorf("got %v of %d", ids(got.Picks), got.Matching)
	}
}

func TestFilters(t *testing.T) {
	for _, test := range []struct {
		name    string
		filters Filters
		anime   catalogue.Anime
		want    bool
	}{
		{"none", Filters{}, catalogue.Anime{Type: "tv"}, true},
		{"one of the genres", Filters{Genres: []int{1, 2}}, catalogue.Anime{Genres: []int{2, 3}}, true},
		{"other genres", Filters{Genres: []int{1, 2}}, catalogue.Anime{Genres: []int{3}}, false},
		{"movie", Filters{Length: Movie}, catalogue.Anime{Type: "movie", Episodes: 1}, true},
		{"not a movie", Filters{Length: Movie}, catalogue.Anime{Type: "ova", Episodes: 1}, false},
		{"movie isn't short", Filters{Length: Short}, catalogue.Anime{Type: "movie", Episodes: 1}, false},
		{"movie isn't medium", Filters{Length: Medium}, catalogue.Anime{Type: "movie", Episodes: 20}, false},
		{"14 is short", Filters{Length: Short}, catalogue.Anime{Type: "tv", Episodes: 14}, true},
		{"14 isn't medium", Filters{Length: Medium}, catalogue.Anime{Type: "tv", Episodes: 14}, false},
		{"15 is medium", Filters{Length: Medium}, catalogue.Anime{Type: "tv", Episodes: 15}, true},
		{"30 is medium", Filters{Length: Medium}, catalogue.Anime{Type: "tv", Episodes: 30}, true},
		{"31 isn't medium", Filters{Length: Medium}, catalogue.Anime{Type: "tv", Episodes: 31}, false},
		{"30 isn't long", Filters{Length: Long}, catalogue.Anime{Type: "tv", Episodes: 30}, false},
		{"31 is long", Filters{Length: Long}, catalogue.Anime{Type: "tv", Episodes: 31}, true},
		{"60 is long", Filters{Length: Long}, catalogue.Anime{Type: "tv", Episodes: 60}, true},
		{"61 isn't long", Filters{Length: Long}, catalogue.Anime{Type: "tv", Episodes: 61}, false},
		{"60 isn't very long", Filters{Length: VeryLong}, catalogue.Anime{Type: "tv", Episodes: 60}, false},
		{"61 is very long", Filters{Length: VeryLong}, catalogue.Anime{Type: "tv", Episodes: 61}, true},
		{"12 with a short sequel is short", Filters{Length: Short}, catalogue.Anime{Type: "tv", Episodes: 12, Sequels: catalogue.Sequels{Count: 1, Episodes: 2}}, true},
		{"12 with a season isn't short", Filters{Length: Short}, catalogue.Anime{Type: "tv", Episodes: 12, Sequels: catalogue.Sequels{Count: 1, Episodes: 12}}, false},
		{"12 with a season is medium", Filters{Length: Medium}, catalogue.Anime{Type: "tv", Episodes: 12, Sequels: catalogue.Sequels{Count: 1, Episodes: 12}}, true},
		{"12 with an unknown season is medium", Filters{Length: Medium}, catalogue.Anime{Type: "tv", Episodes: 12, Sequels: catalogue.Sequels{Count: 1, UnknownSeasons: 1}}, true},
		{"12 with two unknown seasons is long", Filters{Length: Long}, catalogue.Anime{Type: "tv", Episodes: 12, Sequels: catalogue.Sequels{Count: 2, UnknownSeasons: 2}}, true},
		{"movie with a season is a movie", Filters{Length: Movie}, catalogue.Anime{Type: "movie", Episodes: 1, Sequels: catalogue.Sequels{Count: 1, Episodes: 12}}, true},
		{"15 isn't short", Filters{Length: Short}, catalogue.Anime{Type: "tv", Episodes: 15}, false},
		{"unknown isn't short", Filters{Length: Short}, catalogue.Anime{Type: "tv"}, false},
		{"unknown isn't very long", Filters{Length: VeryLong}, catalogue.Anime{Type: "tv", Sequels: catalogue.Sequels{Count: 1, Episodes: 99}}, false},
		{"500 is well-known", Filters{Popularity: WellKnown}, catalogue.Anime{Popularity: 500}, true},
		{"501 isn't well-known", Filters{Popularity: WellKnown}, catalogue.Anime{Popularity: 501}, false},
		{"500 isn't lesser-known", Filters{Popularity: LesserKnown}, catalogue.Anime{Popularity: 500}, false},
		{"2000 is lesser-known", Filters{Popularity: LesserKnown}, catalogue.Anime{Popularity: 2000}, true},
		{"2001 isn't lesser-known", Filters{Popularity: LesserKnown}, catalogue.Anime{Popularity: 2001}, false},
		{"2001 is a hidden gem", Filters{Popularity: HiddenGems}, catalogue.Anime{Popularity: 2001}, true},
		{"2000 isn't a hidden gem", Filters{Popularity: HiddenGems}, catalogue.Anime{Popularity: 2000}, false},
		{"both must match", Filters{Length: Short, Popularity: HiddenGems}, catalogue.Anime{Type: "tv", Episodes: 12, Popularity: 5}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.filters.match(&test.anime); got != test.want {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
}

// On a short list many anime score above average without a reason, and those don't count.
func TestMatchingCountsOnlyPicksWithReasons(t *testing.T) {
	scored := model.Score(liked)
	average := mean(scored.Scores)
	above, want := 0, 0
	all := make([]int, len(model.Candidates))
	for i := range all {
		all[i] = i
	}
	for i, reasons := range scored.Reasons(all) {
		onList := slices.ContainsFunc(liked, func(e mal.ListEntry) bool { return e.AnimeID == model.Candidates[i] })
		if scored.Scores[i] <= average || onList {
			continue
		}
		above++
		if len(reasons) > 0 {
			want++
		}
	}
	if got := recommendMain(madeUp(nil), Request{Entries: liked}).Matching; got != want || want == above {
		t.Errorf("got %d, want %d of %d", got, want, above)
	}
}
