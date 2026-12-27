package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/mal/maltest"
)

// None of these may reach the log or the database.
const (
	privateName  = "marker-username"
	privateAnime = 987654321 // On the visitor's list, but not in the catalogue.
	privateIP    = "203.0.113"
)

// TestPrivacy sends personal data through every success and error of the whole app, with a
// fake MAL. It uses synctest's fake clock, so the spacing of MAL calls takes no time.
func TestPrivacy(t *testing.T) {
	folder := t.TempDir()
	logs := &bytes.Buffer{}
	synctest.Test(t, func(t *testing.T) {
		fake := &maltest.Server{}
		var anime []maltest.Anime
		for i, id := range []int{16498, 1535, 5114, 9253, 30276, 11061, 1, 199, 431, 32281} {
			anime = append(anime, maltest.Anime{ID: id, JSON: fmt.Sprintf(
				`"mean":8.5,"popularity":%d,"num_list_users":100000,"media_type":"tv","status":"finished_airing","num_episodes":12,"start_date":"2010-01-01","genres":[{"id":1,"name":"Action"}]`, i+1)})
		}
		fake.SetCatalogue(anime...)
		list := []maltest.Entry{{ID: privateAnime, Status: "completed", Score: 9}}
		for _, a := range anime[:6] {
			list = append(list, maltest.Entry{ID: a.ID, Status: "completed", Score: 9})
		}
		fake.SetList(privateName, list...)
		fake.SetList(privateName + "-empty")
		fake.SetPrivate(privateName + "-private")
		fake.SetList(privateName+"-odd", maltest.Entry{ID: privateAnime, Status: privateName})

		log := slog.New(slog.NewJSONHandler(logs, nil))
		client := mal.New(log, "http://mal.test", maltest.ClientID)
		client.UseTransport(httptest.NewTestServer(t, fake).Client().Transport)
		server, service, err := assemble(t.Context(), log, client, filepath.Join(folder, "catalogue.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer service.Close()
		defer runUntilStopped(t.Context(), client.Run)()

		visitors := 0
		send := func(ctx context.Context, from int, path, body string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(ctx, "POST", "/api/v1/"+path+"?"+privateName, strings.NewReader(body))
			req.Header.Set("X-Forwarded-For", fmt.Sprintf("%s.%d", privateIP, from))
			req.Header.Set("User-Agent", privateName)
			req.RemoteAddr = privateIP + ".250:1234"
			res := httptest.NewRecorder()
			server.Handler.ServeHTTP(res, req)
			return res
		}
		// check sends body as another visitor and compares the error code, which is empty for a success.
		check := func(path, body, wantCode string) *httptest.ResponseRecorder {
			t.Helper()
			visitors++
			res := send(t.Context(), visitors, path, body)
			if got := errorCode(t, res); got != wantCode {
				t.Errorf("%s: code %q, want %q", path, got, wantCode)
			}
			if wantCode != "" && strings.Contains(res.Body.String(), privateName) {
				t.Errorf("%s: %s quotes the request: %s", path, wantCode, res.Body)
			}
			return res
		}
		username := func(suffix string) string { return `{"username":"` + privateName + suffix + `"}` }

		check("recommendations", `{"entries":[{"id":1,"status":"completed","score":9}]}`, "busy") // No catalogue yet.
		defer runUntilStopped(t.Context(), service.Run)()
		time.Sleep(5 * time.Minute) // Loads the catalogue and the relations.
		// The relations are used from the next refresh on.
		time.Sleep(24 * time.Hour)

		entries := check("list", username(""), "").Body.String()
		if !strings.Contains(entries, fmt.Sprint(privateAnime)) {
			t.Errorf("the list is incomplete: %s", entries)
		}
		picks := check("recommendations", entries, "").Body.String()
		if !strings.Contains(picks, `"because":[{`) {
			t.Errorf("no personal picks: %s", picks)
		}
		check("recommendations", strings.TrimSuffix(strings.TrimSpace(entries), "}")+fmt.Sprintf(`,"notInterested":[%d,1]}`, privateAnime), "")

		check("list", username("!"), "bad_request")
		check("list", `{"username":`+privateName, "bad_request")
		check("list", username(strings.Repeat("a", 2000)), "bad_request")
		check("list", username("-missing"), "user_not_found")
		check("list", username("-private"), "list_private")
		check("list", username("-empty"), "list_empty")
		check("list", username("-odd"), "mal_unavailable")
		check("recommendations", `{"`+privateName+`":1}`, "bad_request")
		check("recommendations", fmt.Sprintf(`{"entries":[{"id":%d,"status":"%s"}]}`, privateAnime, privateName), "bad_request")
		check("recommendations", `{"entries":[]}`, "list_empty")
		var last string
		for range 100 {
			last = errorCode(t, send(t.Context(), 200, "list", username("!")))
		}
		if last != "rate_limited" {
			t.Errorf("the last of 100 requests got %q", last)
		}

		// Visitors who leave, and others who wait too long.
		fake.Override(maltest.Hang)
		ctx, leave := context.WithTimeout(t.Context(), time.Second)
		send(ctx, 99, "list", username(""))
		leave()
		check("list", username(""), "mal_unavailable")
		fake.Override(nil)
		codes := make(chan string)
		for i := range 30 {
			go func() { codes <- errorCode(t, send(t.Context(), 100+i, "list", username(""))) }()
		}
		count := map[string]int{}
		for range 30 {
			count[<-codes]++
		}
		if count["busy"] == 0 || count[""] == 0 || count["busy"]+count[""] != 30 {
			t.Errorf("30 visitors at once got %v", count)
		}

		fake.Override(maltest.Answer(http.StatusTooManyRequests, privateName))
		check("list", username(""), "mal_unavailable")
		check("list", username(""), "mal_unavailable") // Calls are stopped now.
	})

	if !strings.Contains(logs.String(), "POST /api/v1/list") {
		t.Error("the requests are not in the log")
	}
	assertNothingPrivate(t, "the log", logs.Bytes())
	files, err := os.ReadDir(folder)
	if err != nil || len(files) == 0 {
		t.Fatalf("no database: %v", err)
	}
	for _, f := range files {
		data, err := os.ReadFile(filepath.Join(folder, f.Name()))
		if err != nil {
			t.Fatal(err)
		}
		assertNothingPrivate(t, f.Name(), data)
	}
}

func errorCode(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	var answer struct{ Error struct{ Code string } }
	if err := json.Unmarshal(res.Body.Bytes(), &answer); err != nil {
		t.Errorf("status %d and no JSON: %v", res.Code, err)
	}
	if (res.Code == http.StatusOK) != (answer.Error.Code == "") {
		t.Errorf("status %d with code %q", res.Code, answer.Error.Code)
	}
	return answer.Error.Code
}

func assertNothingPrivate(t *testing.T, where string, data []byte) {
	t.Helper()
	for _, private := range []string{privateName, fmt.Sprint(privateAnime), privateIP} {
		if i := bytes.Index(data, []byte(private)); i >= 0 {
			t.Errorf("%s contains %q: %q", where, private, data[max(0, i-200):min(len(data), i+100)])
		}
	}
}
