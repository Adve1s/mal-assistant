package catalogue

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/mal"
)

// fakeMAL answers after the 10 seconds that the real client leaves between background
// requests. Tests change its fields only while the service is stopped or waiting.
type fakeMAL struct {
	anime     []mal.Anime
	relations map[int][]mal.Relation
	fail      func(request string) error // Can be nil.
	failing   time.Duration
	requests  []string // "page <offset>" or "relations <ID>"
}

func (f *fakeMAL) answer(ctx context.Context, request string) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Second):
	}
	f.requests = append(f.requests, request)
	if f.fail != nil {
		return f.fail(request)
	}
	return nil
}

func (f *fakeMAL) CataloguePage(ctx context.Context, offset int) ([]mal.Anime, bool, error) {
	if err := f.answer(ctx, fmt.Sprintf("page %d", offset)); err != nil {
		return nil, false, err
	}
	end := min(offset+mal.CataloguePageSize, len(f.anime))
	return f.anime[min(offset, end):end], end == len(f.anime), nil
}

func (f *fakeMAL) Relations(ctx context.Context, animeID int) ([]mal.Relation, error) {
	if err := f.answer(ctx, fmt.Sprintf("relations %d", animeID)); err != nil {
		return nil, err
	}
	return f.relations[animeID], nil
}

func (f *fakeMAL) FailingFor() time.Duration { return f.failing }

// count returns how many requests start with prefix.
func (f *fakeMAL) count(prefix string) int {
	n := 0
	for _, r := range f.requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

var unavailable = &mal.UnavailableError{RetryAfter: 30 * time.Second}

// tv returns anime with the given IDs, most popular first.
func tv(ids ...int) []mal.Anime {
	var anime []mal.Anime
	for i, id := range ids {
		anime = append(anime, mal.Anime{ID: id, Title: fmt.Sprintf("Anime %d", id), Mean: 7, Popularity: i + 1,
			Type: "tv", Status: "finished_airing"})
	}
	return anime
}

// music returns n anime that need no relations.
func music(n int) []mal.Anime {
	var anime []mal.Anime
	for i := range n {
		anime = append(anime, mal.Anime{ID: i + 1, Title: "Song", Popularity: i + 1, Type: "music"})
	}
	return anime
}

// runFor opens the database, runs the jobs for d and closes it again, like a server
// that starts and stops. It runs in synctest's fake time.
func runFor(t *testing.T, client MAL, path string, d time.Duration) *Service {
	t.Helper()
	s, err := Open(t.Context(), slog.New(slog.DiscardHandler), client, path, ignore)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()
	s.Run(ctx)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return s
}

func ignore(*Snapshot) {}

func dbPath(t *testing.T) string {
	// The odd name checks that the driver doesn't read it as options.
	return filepath.Join(t.TempDir(), "a ?_query_only=1#%.db")
}

func assertRequests(t *testing.T, f *fakeMAL, want ...string) {
	t.Helper()
	if !slices.Equal(f.requests, want) {
		t.Errorf("requests = %q, want %q", f.requests, want)
	}
}

func TestFirstRun(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		full := mal.Anime{ID: 9, Title: "Shingeki no Kyojin", StartDate: "2013-04-07", Mean: 8.58, Popularity: 1,
			ListUsers: 4468964, Type: "tv", Status: "finished_airing", Episodes: 25, Source: "manga", Rating: "r",
			Genres: []mal.Named{{ID: 1, Name: "Action"}, {ID: 8, Name: "Drama"}}, Studios: []mal.Named{{ID: 858, Name: "Wit Studio"}}}
		full.AlternativeTitles.English = "Attack on Titan"
		full.MainPicture.Large = "l.jpg"
		f := &fakeMAL{
			anime: []mal.Anime{full,
				{ID: 4, Title: "No score", Popularity: 2, Type: "tv"},
				{ID: 3, Title: "Music", Popularity: 3, Type: "music", Mean: 7},
				{ID: 2, Title: "Movie", Popularity: 4, Type: "movie", Mean: 7},
			},
			relations: map[int][]mal.Relation{9: {{AnimeID: 2, Type: "side_story"}, {AnimeID: 77, Type: "prequel"}}},
		}
		s := runFor(t, f, path, time.Hour)
		assertRequests(t, f, "page 0", "relations 9", "relations 2")
		if s.Current().ByID[9].RelationsKnown {
			t.Error("the copy in memory changed between refreshes")
		}

		// A restart reads everything back and has nothing left to fetch.
		s = runFor(t, f, path, time.Hour)
		if len(f.requests) != 3 {
			t.Errorf("requests after a restart: %q", f.requests[3:])
		}
		got := s.Current()
		if len(got.Anime) != 4 || got.Anime[0] != got.ByID[9] || got.Genres[8] != "Drama" {
			t.Errorf("snapshot = %+v", got)
		}
		want := "&{ID:9 Title:Shingeki no Kyojin EnglishTitle:Attack on Titan Picture:l.jpg StartDate:2013-04-07 " +
			"Score:8.58 Popularity:1 ListUsers:4468964 Type:tv Status:finished_airing Episodes:25 Source:manga " +
			"Rating:r Genres:[1 8] Studios:[858] RelationsKnown:true " +
			"Relations:[{AnimeID:2 Type:side_story} {AnimeID:77 Type:prequel}] Franchise:9 Recommendable:true " +
			"Sequels:{Count:0 Movies:0 Episodes:0 UnknownSeasons:0 Minimum:false}}"
		if a := fmt.Sprintf("%+v", got.ByID[9]); a != want {
			t.Errorf("got  %s\nwant %s", a, want)
		}
		if a := got.ByID[2]; !a.RelationsKnown || len(a.Relations) != 0 {
			t.Errorf("anime without relations = %+v", a)
		}
		if got.ByID[4].RelationsKnown {
			t.Error("relations that were never fetched count as known")
		}
	})
}

func TestRefreshResumesAfterRestart(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: music(1200)}
		s := runFor(t, f, path, 25*time.Second) // Stops during the third page.
		if n := len(s.Current().Anime); n != 0 {
			t.Errorf("%d anime in use before the refresh finished", n)
		}
		s = runFor(t, f, path, time.Minute)
		assertRequests(t, f, "page 0", "page 500", "page 1000")
		if n := len(s.Current().Anime); n != 1200 {
			t.Errorf("%d anime, want 1200", n)
		}
	})
}

func TestOldPartialRefreshStartsOver(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: music(600)}
		runFor(t, f, path, 15*time.Second)
		time.Sleep(maxStagedAge + time.Hour)
		runFor(t, f, path, time.Minute)
		assertRequests(t, f, "page 0", "page 0", "page 500")
	})
}

// The server can stop between staging the last page and finishing the refresh. MAL then
// answers the request past the end with an empty page.
func TestRefreshFinishesFromStagedPages(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: music(600)}
		s, err := Open(t.Context(), slog.New(slog.DiscardHandler), f, path, ignore)
		if err != nil {
			t.Fatal(err)
		}
		for offset, page := range map[int][]mal.Anime{0: f.anime[:500], 500: f.anime[500:]} {
			if err := s.store.stagePage(t.Context(), time.Now(), offset, page); err != nil {
				t.Fatal(err)
			}
		}
		s.Close()
		s = runFor(t, f, path, time.Minute)
		assertRequests(t, f, "page 1000")
		if n := len(s.Current().Anime); n != 600 {
			t.Errorf("%d anime, want 600", n)
		}
	})
}

func TestRelationsResumeAfterRestart(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: tv(30, 20, 10)}
		runFor(t, f, path, 25*time.Second) // Stops during the second anime.
		runFor(t, f, path, time.Minute)
		assertRequests(t, f, "page 0", "relations 30", "relations 20", "relations 10")
	})
}

func TestDailyRefresh(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: music(1)}
		runFor(t, f, path, 5*24*time.Hour)
		if got := f.count("page"); got != 5 {
			t.Errorf("%d refreshes in 5 days, want 5", got)
		}
	})
}

func TestFailedRefreshKeepsPreviousData(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: music(1200)}
		runFor(t, f, path, time.Hour)

		f.anime[0].Title = "New title"
		f.fail = func(request string) error {
			if request == "page 500" {
				return unavailable
			}
			return nil
		}
		s := runFor(t, f, path, 24*time.Hour)
		if got := s.Current(); len(got.Anime) != 1200 || got.ByID[1].Title != "Song" {
			t.Errorf("%d anime, first is %q, want the previous ones", len(got.Anime), got.ByID[1].Title)
		}

		// It goes on with the failed page.
		f.fail, f.requests = nil, nil
		s = runFor(t, f, path, time.Hour)
		assertRequests(t, f, "page 500", "page 1000")
		if got := s.Current().ByID[1].Title; got != "New title" {
			t.Errorf("title = %q after the refresh", got)
		}
	})
}

func TestShrunkRefreshIsRejected(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: music(1200)}
		runFor(t, f, path, time.Hour)
		for _, broken := range []int{0, 500} {
			f.anime, f.requests = music(broken), nil
			s := runFor(t, f, path, 25*time.Hour)
			if got := len(f.requests); got > 35 {
				t.Errorf("%d requests in a day, want about one try per hour", got)
			}
			if got := len(s.Current().Anime); got != 1200 {
				t.Errorf("MAL sent %d anime: now %d, want the previous 1200", broken, got)
			}
		}
		f.anime = music(1100) // A small drop is normal.
		s := runFor(t, f, path, 2*time.Hour)
		if age := time.Since(s.Current().RefreshedAt); age > 2*time.Hour {
			t.Errorf("last refresh was %v ago, want a new one", age)
		}
	})
}

func TestMissingAnimeIsRemovedLater(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		ids := []int{99}
		for id := range 20 {
			ids = append(ids, id+1)
		}
		f := &fakeMAL{anime: tv(ids...), relations: map[int][]mal.Relation{99: {{AnimeID: 1, Type: "sequel"}}}}
		runFor(t, f, path, time.Hour)

		f.anime = tv(ids[1:]...)
		s := runFor(t, f, path, 3*24*time.Hour)
		if a := s.Current().ByID[99]; a == nil || !a.RelationsKnown {
			t.Errorf("after 3 days: %+v, want it kept with its relations", a)
		}
		s = runFor(t, f, path, 6*24*time.Hour)
		if s.Current().ByID[99] != nil {
			t.Error("still there after 9 days")
		}
		// Its relations are gone too, so it counts as new if it comes back.
		f.anime, f.requests = tv(ids...), nil
		runFor(t, f, path, 25*time.Hour)
		if f.count("relations 99") != 1 {
			t.Error("relations not fetched again after it came back")
		}
	})
}

func TestRelationsOrderAndAge(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: tv(1, 2, 3)}
		f.anime[1].Status = "currently_airing"
		start := time.Now()
		runFor(t, f, path, 29*24*time.Hour)
		// Fetched at first and then every 7 days, up to day 28.
		if got := f.count("relations 2"); got != 5 {
			t.Errorf("airing anime fetched %d times in 29 days, want 5", got)
		}
		if a, b := f.count("relations 1"), f.count("relations 3"); a != 1 || b != 1 {
			t.Errorf("finished anime fetched %d and %d times in 29 days, want once", a, b)
		}

		// With everything due at once: new, then airing, then the rest.
		time.Sleep(time.Until(start.Add(100 * 24 * time.Hour)))
		f.anime, f.requests = append(f.anime, tv(4)...), nil
		f.anime[3].Popularity = 4
		runFor(t, f, path, time.Hour)
		assertRequests(t, f, "page 0", "relations 4", "relations 2", "relations 1", "relations 3")
	})
}

// All relations are first fetched on the same day. Later fetches must not be.
func TestFinishedRelationsAreSpreadOut(t *testing.T) {
	t.Parallel()
	s, err := openStore(t.Context(), dbPath(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.db.Close()
	const count = 122 // 2 for each of the 61 possible ages.
	var ids []int
	for id := range count {
		ids = append(ids, id+1)
	}
	start := time.Now()
	if err := errors.Join(s.stagePage(t.Context(), start, 0, tv(ids...)), s.finishRefresh(t.Context(), start)); err != nil {
		t.Fatal(err)
	}

	total := 0
	for day := range 121 {
		now, fetched := start.Add(time.Duration(day)*24*time.Hour), 0
		for {
			id, found, err := s.nextRelations(t.Context(), now)
			if err != nil {
				t.Fatal(err)
			}
			if !found {
				break
			}
			if err := s.saveRelations(t.Context(), now, id, nil); err != nil {
				t.Fatal(err)
			}
			fetched++
		}
		want := 2
		switch {
		case day == 0:
			want = count
		case day < 60:
			want = 0
		case day == 120:
			want = 4 // Those with the longest age, and again those with the shortest.
		}
		if fetched != want {
			t.Errorf("day %d: %d fetched, want %d", day, fetched, want)
		}
		total += fetched
	}
	if total != 2*count+2 {
		t.Errorf("%d fetched in total, want %d", total, 2*count+2)
	}
}

func TestFailedRelations(t *testing.T) {
	t.Parallel()
	failures := map[string]struct {
		err      error
		wantWait time.Duration // Before the next anime.
	}{
		"unavailable": {unavailable, 30 * time.Second},
		"blocked":     {&mal.UnavailableError{RetryAfter: 75 * time.Second}, 75 * time.Second},
		"deleted":     {mal.ErrAnimeNotFound, 0},
	}
	for name, tt := range failures {
		t.Run(name, func(t *testing.T) {
			path := dbPath(t)
			synctest.Test(t, func(t *testing.T) {
				f := &fakeMAL{anime: tv(1, 2), relations: map[int][]mal.Relation{1: {{AnimeID: 2, Type: "sequel"}}}}
				runFor(t, f, path, time.Hour)

				// The next time they are due, the first one fails.
				time.Sleep(finishedMaxAge)
				f.requests = nil
				began := time.Now()
				var secondAt time.Duration
				f.fail = func(request string) error {
					if request == "relations 1" {
						return tt.err
					}
					if request == "relations 2" {
						secondAt = time.Since(began)
					}
					return nil
				}
				runFor(t, f, path, 30*time.Minute)
				assertRequests(t, f, "page 0", "relations 1", "relations 2")
				if want := 30*time.Second + tt.wantWait; secondAt != want {
					t.Errorf("second anime fetched after %v, want %v", secondAt, want)
				}

				// The old relations stay, and a later try succeeds.
				f.fail = nil
				s := runFor(t, f, path, 23*time.Hour+45*time.Minute)
				if a := s.Current().ByID[1]; !a.RelationsKnown || len(a.Relations) != 1 {
					t.Errorf("after the failure: %+v, want the previous relations", a)
				}
				assertRequests(t, f, "page 0", "relations 1", "relations 2", "page 0", "relations 1")
			})
		})
	}
}

func TestStoppedCallsDoNotPutAnimeOff(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: tv(1, 2, 3)}
		runFor(t, f, path, 15*time.Second)
		f.requests = nil
		f.fail = func(string) error { return &mal.UnavailableError{RetryAfter: time.Minute, NotSent: true} }
		runFor(t, f, path, 5*time.Minute)
		f.fail, f.requests = nil, nil
		runFor(t, f, path, time.Minute)
		assertRequests(t, f, "relations 1", "relations 2", "relations 3")
	})
}

func TestMissingAnimeIsKeptAfterLongGap(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: music(20)}
		runFor(t, f, path, time.Hour)
		time.Sleep(2 * keepMissing)
		f.anime = music(19)
		s := runFor(t, f, path, time.Hour)
		if s.Current().ByID[20] == nil {
			t.Error("removed the first time it was missing")
		}
		s = runFor(t, f, path, keepMissing+48*time.Hour)
		if s.Current().ByID[20] != nil {
			t.Error("never removed")
		}
	})
}

func TestFailingRefreshDoesNotStopRelations(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: tv(1, 2, 3)}
		runFor(t, f, path, 15*time.Second)
		time.Sleep(25 * time.Hour)
		f.fail = func(request string) error {
			if strings.HasPrefix(request, "page") {
				return unavailable
			}
			return nil
		}
		f.requests = nil
		runFor(t, f, path, 10*time.Minute)
		if got := f.count("relations"); got != 3 {
			t.Errorf("relations of %d anime fetched, want 3", got)
		}
	})
}

func TestOutageIsNotHammered(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: tv(1, 2, 3)}
		runFor(t, f, path, 15*time.Second)
		f.requests = nil
		f.fail = func(string) error { return unavailable }
		runFor(t, f, path, 24*time.Hour)
		if got := len(f.requests); got > 24*6+30 {
			t.Errorf("%d requests during a day without answers, want about one per 10 minutes at most", got)
		}
	})
}

func TestHealth(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		f := &fakeMAL{anime: music(1)}
		s := runFor(t, f, path, time.Second)
		if err := s.Health(); err == nil {
			t.Error("healthy without a catalogue")
		}
		s = runFor(t, f, path, time.Minute)
		if err := s.Health(); err != nil {
			t.Error(err)
		}
		f.failing = maxFailing - time.Second
		if err := s.Health(); err != nil {
			t.Error(err)
		}
		f.failing = maxFailing
		if err := s.Health(); err == nil {
			t.Error("healthy although MAL calls fail")
		}
		f.failing = 0
		time.Sleep(maxDataAge)
		if err := s.Health(); err == nil {
			t.Error("healthy with an old catalogue")
		}
	})
}

func TestDatabaseErrorsAreReported(t *testing.T) {
	t.Parallel()
	if _, err := Open(t.Context(), slog.New(slog.DiscardHandler), &fakeMAL{}, filepath.Join(t.TempDir(), "missing", "a.db"), ignore); err == nil {
		t.Error("opened a database in a missing directory")
	}

	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		logs := &bytes.Buffer{}
		f := &fakeMAL{anime: tv(1)}
		s, err := Open(t.Context(), slog.New(slog.NewJSONHandler(logs, nil)), f, path, ignore)
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		s.Run(ctx) // Would never return if it retried without waiting.
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) || !strings.Contains(logs.String(), "database is closed") {
			t.Errorf("logs = %s", logs)
		}
	})
}

// Requests must not get a catalogue that hasn't been prepared.
func TestCatalogueIsPreparedBeforeUse(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	synctest.Test(t, func(t *testing.T) {
		var s *Service
		var sizes []int
		s, err := Open(t.Context(), slog.New(slog.DiscardHandler), &fakeMAL{anime: music(3)}, path, func(snapshot *Snapshot) {
			sizes = append(sizes, len(snapshot.Anime))
			if s != nil && s.Current() == snapshot {
				t.Error("already in use")
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		s.Run(ctx)
		if !slices.Equal(sizes, []int{0, 3}) {
			t.Errorf("prepared catalogues of %v anime, want 0 and 3", sizes)
		}
	})
}
