package mal

import (
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/mal/maltest"
)

func TestCataloguePage(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		// The first one has every field, as recorded from the real API in December 2026.
		catalogue := []maltest.Anime{{ID: 16498, JSON: `"main_picture":{"medium":"m.jpg","large":"l.jpg"},
			"alternative_titles":{"synonyms":["AoT"],"en":"Attack on Titan","ja":"進撃の巨人"},
			"start_date":"2013-04-07","mean":8.58,"popularity":1,"num_list_users":4468964,
			"media_type":"tv","status":"finished_airing","genres":[{"id":1,"name":"Action"}],
			"num_episodes":25,"source":"manga","rating":"r","studios":[{"id":858,"name":"Wit Studio"}]`}}
		for id := 1; id <= CataloguePageSize; id++ {
			catalogue = append(catalogue, maltest.Anime{ID: id})
		}
		f.mal.SetCatalogue(catalogue...)

		first, last, err := f.CataloguePage(t.Context(), 0)
		if err != nil || last || len(first) != CataloguePageSize {
			t.Fatalf("first page: %d anime, last = %v, error = %v", len(first), last, err)
		}
		want := Anime{ID: 16498, Title: "Anime 16498", StartDate: "2013-04-07", Mean: 8.58, Popularity: 1,
			ListUsers: 4468964, Type: "tv", Status: "finished_airing", Episodes: 25, Source: "manga", Rating: "r",
			Genres: []Named{{1, "Action"}}, Studios: []Named{{858, "Wit Studio"}}}
		want.MainPicture.Medium, want.MainPicture.Large = "m.jpg", "l.jpg"
		want.AlternativeTitles.English, want.AlternativeTitles.Japanese = "Attack on Titan", "進撃の巨人"
		want.AlternativeTitles.Synonyms = []string{"AoT"}
		if !reflect.DeepEqual(first[0], want) {
			t.Errorf("got  %+v\nwant %+v", first[0], want)
		}

		second, last, err := f.CataloguePage(t.Context(), CataloguePageSize)
		if err != nil || !last || len(second) != 1 {
			t.Errorf("second page: %d anime, last = %v, error = %v", len(second), last, err)
		}
		if q := f.mal.Requests()[0].Query; q.Get("nsfw") != "true" {
			t.Errorf("query = %v, want nsfw=true", q)
		}
		assertReceived(t, f, "0s "+rankingPath, "10s "+rankingPath) // Background spacing.
	})
}

func TestRelations(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.SetCatalogue(
			maltest.Anime{ID: 1, Relations: []maltest.Relation{{ID: 5, Type: "side_story"}, {ID: 7, Type: "sequel"}}},
			maltest.Anime{ID: 2},
		)
		got, err := f.Relations(t.Context(), 1)
		if want := []Relation{{5, "side_story"}, {7, "sequel"}}; err != nil || !slices.Equal(got, want) {
			t.Errorf("got %v, %v, want %v", got, err, want)
		}
		if got, err := f.Relations(t.Context(), 2); err != nil || len(got) != 0 {
			t.Errorf("without relations: got %v, %v", got, err)
		}
		if _, err := f.Relations(t.Context(), 3); !errors.Is(err, ErrAnimeNotFound) {
			t.Errorf("missing anime: error = %v, want ErrAnimeNotFound", err)
		}
	})
}

func TestCatalogueUnknownFormat(t *testing.T) {
	for _, body := range []string{"", "{}", `{"data":"x"}`, `{"data":[{"node":{}}]}`, `{"id":1}`,
		`{"related_anime":[{"node":{},"relation_type":"sequel"}]}`, `{"related_anime":[{"node":{"id":2}}]}`} {
		run(t, func(t *testing.T, f fixture) {
			f.mal.Override(maltest.Answer(200, body))
			_, _, err := f.CataloguePage(t.Context(), 0)
			assertUnavailable(t, err, retryAfterFailure)
			_, err = f.Relations(t.Context(), 1)
			assertUnavailable(t, err, retryAfterFailure)
		})
	}
}

func TestFailingFor(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		assertFailingFor := func(want time.Duration) {
			t.Helper()
			if got := f.FailingFor(); got != want {
				t.Errorf("FailingFor = %v, want %v", got, want)
			}
		}
		f.mal.Override(maltest.Answer(http.StatusServiceUnavailable, ""))
		f.list(t)
		time.Sleep(7 * time.Hour)
		assertFailingFor(0) // One failure and no reason to call since.
		f.list(t)
		assertFailingFor(7 * time.Hour)

		// Answers that are about one visitor show that MAL works.
		f.mal.Override(nil)
		f.mal.SetPrivate(marker)
		f.list(t)
		assertFailingFor(0)

		// Probes count too: after the block at 0, they fail at 1, 3, 7 and 15 minutes.
		f.mal.Override(maltest.Answer(http.StatusTooManyRequests, ""))
		f.list(t)
		time.Sleep(16 * time.Minute)
		assertFailingFor(15 * time.Minute)
		f.mal.Override(nil)
		time.Sleep(10 * time.Minute)
		assertFailingFor(0)
	})
}
