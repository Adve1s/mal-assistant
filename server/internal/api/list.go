package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Adve1s/mal-assistant/server/internal/mal"
)

// entry is one anime on a list, as both endpoints have it.
type entry struct {
	ID     int    `json:"id"`
	Status string `json:"status"`
	Score  int    `json:"score"` // 0 when not scored.
}

// statusLeft is only for the log. The visitor is gone, so nobody receives it.
const statusLeft = 499

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	body := readBody(w, r.Body, maxListBody)
	if body == nil {
		return
	}
	var request struct{ Username string }
	if json.Unmarshal(body, &request) != nil {
		badRequest("The body must be JSON with a username.").write(w)
		return
	}
	username := strings.TrimSpace(request.Username)
	if !mal.ValidUsername(username) {
		badRequest("A username has only letters, digits, - and _.").write(w)
		return
	}

	list, err := a.lists.UserList(r.Context(), username)
	if err != nil {
		listProblem(err).write(w)
		return
	}
	if len(list) == 0 {
		listEmpty().write(w)
		return
	}
	entries := make([]entry, len(list))
	for i, e := range list {
		entries[i] = entry{e.AnimeID, e.Status, e.Score}
	}
	writeJSON(w, http.StatusOK, map[string][]entry{"entries": entries})
}

func listProblem(err error) problem {
	if errors.Is(err, mal.ErrUserNotFound) {
		return problem{status: http.StatusNotFound, Code: "user_not_found", Message: "MyAnimeList has no user with this name."}
	}
	if errors.Is(err, mal.ErrListPrivate) {
		return problem{status: http.StatusForbidden, Code: "list_private", Message: "The list is private."}
	}
	if e, ok := errors.AsType[*mal.UnavailableError](err); ok {
		return problem{http.StatusServiceUnavailable, "mal_unavailable", "MyAnimeList isn't responding.", seconds(e.RetryAfter)}
	}
	if e, ok := errors.AsType[*mal.BusyError](err); ok {
		return busy(e.RetryAfter)
	}
	return left() // Only the request's context can have ended.
}

func left() problem {
	p := busy(busyRetry)
	p.status = statusLeft
	return p
}
