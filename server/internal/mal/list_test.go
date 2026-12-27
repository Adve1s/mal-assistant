package mal

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Adve1s/mal-assistant/server/internal/mal/maltest"
)

func TestUserList(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.SetList(marker,
			maltest.Entry{ID: 5114, Status: "completed", Score: 10},
			maltest.Entry{ID: 21, Status: "plan_to_watch"},
		)
		got, err := f.UserList(t.Context(), marker)
		if err != nil {
			t.Fatal(err)
		}
		want := []ListEntry{{5114, "completed", 10}, {21, "plan_to_watch", 0}}
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
		if q := f.mal.Requests()[0].Query; q.Get("nsfw") != "true" {
			t.Errorf("query = %v, want nsfw=true", q)
		}
	})
}

// completed returns a list of n anime, with the IDs from 1.
func completed(n int) []maltest.Entry {
	entries := make([]maltest.Entry, n)
	for i := range entries {
		entries[i] = maltest.Entry{ID: i + 1, Status: "completed"}
	}
	return entries
}

func TestUserListSizes(t *testing.T) {
	tests := []struct{ entries, wantRequests int }{
		{0, 1}, {999, 1}, {1000, 1}, {1001, 2}, {2500, 3},
	}
	for _, tt := range tests {
		run(t, func(t *testing.T, f fixture) {
			f.mal.SetList(marker, completed(tt.entries)...)

			got, err := f.UserList(t.Context(), marker)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != tt.entries {
				t.Fatalf("got %d entries, want %d", len(got), tt.entries)
			}
			for i, entry := range got {
				if entry.AnimeID != i+1 {
					t.Fatalf("entry %d has ID %d", i, entry.AnimeID)
				}
			}
			if n := len(f.mal.Requests()); n != tt.wantRequests {
				t.Errorf("%d entries took %d requests, want %d", tt.entries, n, tt.wantRequests)
			}
		})
	}
}

// MAL's next link can skip more positions than the page has entries. Anime 1 changes between the pages.
func TestUserListShortPages(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.Override(func(w http.ResponseWriter, r *http.Request) {
			maltest.Answer(200, map[string]string{
				"0":    `{"data":[{"node":{"id":1},"list_status":{"status":"watching","score":0}}],"paging":{"next":"https://mal.test/2"}}`,
				"1000": `{"data":[],"paging":{"next":"https://mal.test/3"}}`,
				"2000": `{"data":[{"node":{"id":2},"list_status":{"status":"dropped","score":3}},{"node":{"id":1},"list_status":{"status":"completed","score":9}}],"paging":{}}`,
			}[r.URL.Query().Get("offset")])(w, r)
		})
		got, err := f.UserList(t.Context(), marker)
		if err != nil {
			t.Fatal(err)
		}
		if want := []ListEntry{{1, "completed", 9}, {2, "dropped", 3}}; !slices.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

func TestUserListUnknownValues(t *testing.T) {
	for name, entry := range map[string]maltest.Entry{
		"no ID":          {Status: "completed"},
		"unknown status": {ID: 1, Status: "rewatching"},
		"negative score": {ID: 1, Status: "completed", Score: -1},
		"score over 10":  {ID: 1, Status: "completed", Score: 11},
	} {
		t.Run(name, func(t *testing.T) {
			run(t, func(t *testing.T, f fixture) {
				f.mal.SetList(marker, entry, maltest.Entry{ID: 2, Status: "dropped"})
				got, err := f.UserList(t.Context(), marker)
				if want := []ListEntry{{2, "dropped", 0}}; err != nil || !slices.Equal(got, want) {
					t.Errorf("got %v and error %v, want %v", got, err, want)
				}
				// When nothing is valid, the format has changed.
				f.mal.SetList(marker, entry)
				assertUnavailable(t, f.list(t), retryAfterFailure)
			})
		})
	}
}

func TestUserListWithoutEnd(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.Override(maltest.Answer(200, `{"data":[],"paging":{"next":"https://mal.test/more"}}`))
		assertUnavailable(t, f.list(t), retryAfterFailure)
		if n := len(f.mal.Requests()); n != maxPages {
			t.Errorf("sent %d requests, want %d", n, maxPages)
		}
	})
}

func TestUserListErrors(t *testing.T) {
	run(t, func(t *testing.T, f fixture) {
		f.mal.SetPrivate("private")
		tests := []struct {
			username string
			want     error
			wantSent bool
		}{
			{"private", ErrListPrivate, true},
			{"missing", ErrUserNotFound, true},
			{"", ErrUserNotFound, false},
			{"..", ErrUserNotFound, false},
			{"@me", ErrUserNotFound, false},
			{"a/b", ErrUserNotFound, false},
			{"a?b", ErrUserNotFound, false},
			{"a\n", ErrUserNotFound, false},
			{strings.Repeat("a", 51), ErrUserNotFound, false},
		}
		for _, tt := range tests {
			before := len(f.mal.Requests())
			_, err := f.UserList(t.Context(), tt.username)
			if !errors.Is(err, tt.want) {
				t.Errorf("%q: error = %v, want %v", tt.username, err, tt.want)
			}
			if sent := len(f.mal.Requests()) > before; sent != tt.wantSent {
				t.Errorf("%q: sent to MAL = %v, want %v", tt.username, sent, tt.wantSent)
			}
		}
		// Neither a private nor a missing list stops calls for others.
		if err := f.list(t); err != nil {
			t.Errorf("next visitor: %v", err)
		}
	})
}
