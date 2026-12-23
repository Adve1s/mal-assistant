package mal

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
)

// listPageSize is the most entries MAL returns per request.
const listPageSize = 1000

// validUsername also keeps "..", "/" and MAL's special name "@me" out of the URL.
var validUsername = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ListEntry is one anime on a visitor's list.
type ListEntry struct {
	AnimeID int
	Status  string // watching, completed, on_hold, dropped or plan_to_watch
	Score   int    // 1-10, or 0 when not scored
}

// UserList returns a user's whole anime list, which can be empty. Its errors are
// ErrUserNotFound, ErrListPrivate, *UnavailableError, *BusyError or ctx's error.
func (c *Client) UserList(ctx context.Context, username string) ([]ListEntry, error) {
	if !validUsername.MatchString(username) {
		return nil, ErrUserNotFound
	}
	entries := []ListEntry{}
	for p := visitor; ; p = nextPage {
		body, err := c.get(ctx, p, "/users/"+username+"/animelist", url.Values{
			"fields": {"list_status"},
			"limit":  {strconv.Itoa(listPageSize)},
			"offset": {strconv.Itoa(len(entries))},
			"nsfw":   {"true"}, // Without it, MAL leaves out some anime the visitor has seen.
		})
		if errors.Is(err, errNotFound) {
			return nil, ErrUserNotFound
		}
		if err != nil {
			return nil, err
		}

		var page struct {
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
		if err := json.Unmarshal(body, &page); err != nil || page.Data == nil {
			c.log.Warn("MAL sent a list in an unknown format") // err could quote the list.
			return nil, &UnavailableError{RetryAfter: retryAfterFailure}
		}
		for _, d := range page.Data {
			entries = append(entries, ListEntry{d.Node.ID, d.ListStatus.Status, d.ListStatus.Score})
		}
		if page.Paging.Next == "" || len(page.Data) == 0 {
			return entries, nil
		}
	}
}
