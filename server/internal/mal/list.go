package mal

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
)

// listPageSize is the most entries MAL returns per request.
const listPageSize = 1000

// urgentPages is how many pages of a list go ahead of new visitors.
const urgentPages = 5

// maxPages is far above any real list. It ends the loop if MAL's paging breaks.
const maxPages = 100

// validUsername also keeps "..", "/" and MAL's special name "@me" out of the URL.
// MAL's own length limit is lower. This one only keeps URLs short, because MAL could
// answer a huge one with a 403, which stops calls for everyone.
var validUsername = regexp.MustCompile(`^[A-Za-z0-9_-]{1,50}$`)

// ValidUsername says whether MAL can have a user with this name.
func ValidUsername(username string) bool { return validUsername.MatchString(username) }

// ListEntry is one anime on a visitor's list.
type ListEntry struct {
	AnimeID int
	Status  string // One of statuses.
	Score   int    // 1-10, or 0 when not scored
}

var statuses = []string{"watching", "completed", "on_hold", "dropped", "plan_to_watch"}

// Valid says whether e can be on a list.
func (e ListEntry) Valid() bool {
	return e.AnimeID > 0 && slices.Contains(statuses, e.Status) && e.Score >= 0 && e.Score <= 10
}

// UserList returns a user's whole anime list, which can be empty. Every entry is valid and
// no anime is on it twice. Entries that aren't valid are left out. Its errors are ErrUserNotFound, ErrListPrivate, *UnavailableError, *BusyError or ctx's error.
func (c *Client) UserList(ctx context.Context, username string) ([]ListEntry, error) {
	if !ValidUsername(username) {
		return nil, ErrUserNotFound
	}
	entries := []ListEntry{}
	indexOf := map[int]int{} // By anime ID.
	for page := range maxPages {
		p := nextPage
		switch {
		case page == 0:
			p = visitor
		case page >= urgentPages:
			p = latePage
		}
		body, err := c.get(ctx, p, "/users/"+username+"/animelist", url.Values{
			"fields": {"list_status"},
			"limit":  {strconv.Itoa(listPageSize)},
			"offset": {strconv.Itoa(page * listPageSize)}, // Right even if MAL left entries out of a page.
			"nsfw":   {"true"},                            // Without it, MAL leaves out some anime the visitor has seen.
		})
		if errors.Is(err, errNotFound) {
			return nil, ErrUserNotFound
		}
		if err != nil {
			return nil, err
		}

		var answer struct {
			Data []struct {
				Node       struct{ ID int }
				ListStatus struct {
					Status string
					Score  int
				} `json:"list_status"`
			}
			Paging struct{ Next string }
		}
		// Data is nil when the field is missing. An empty list has a non-nil Data.
		if err := json.Unmarshal(body, &answer); err != nil || answer.Data == nil {
			c.log.Warn("MAL sent a list in an unknown format") // err could quote the list.
			return nil, &UnavailableError{RetryAfter: retryAfterFailure}
		}
		invalid := 0
		for _, d := range answer.Data {
			e := ListEntry{d.Node.ID, d.ListStatus.Status, d.ListStatus.Score}
			if !e.Valid() {
				invalid++
				continue
			}
			// MAL repeats an entry when the list changes between two pages. The later one is newer.
			if i, repeated := indexOf[e.AnimeID]; repeated {
				entries[i] = e
				continue
			}
			indexOf[e.AnimeID] = len(entries)
			entries = append(entries, e)
		}
		if invalid > 0 {
			c.log.Warn("MAL sent list entries with unknown values", "entries", invalid)
			if invalid == len(answer.Data) { // Then it's the format, and not one odd entry.
				return nil, &UnavailableError{RetryAfter: retryAfterFailure}
			}
		}
		if answer.Paging.Next == "" {
			return entries, nil
		}
	}
	c.log.Warn("MAL sent a list without an end")
	return nil, &UnavailableError{RetryAfter: retryAfterFailure}
}
