package recommend

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
)

// realCatalogue reads a copy of the catalogue from CATALOGUE_PATH, or skips the test.
// training/README.md says how to get one.
func realCatalogue(t testing.TB) *catalogue.Snapshot {
	t.Helper()
	path := os.Getenv("CATALOGUE_PATH")
	if path == "" {
		t.Skip("CATALOGUE_PATH isn't set")
	}
	// A copy, because opening it changes the file.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(t.TempDir(), "catalogue.db")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	service, err := catalogue.Open(context.Background(), slog.New(slog.DiscardHandler), nil, path, func(*catalogue.Snapshot) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.Close() })
	return service.Current()
}

// The prequels of these were made later.
func TestFamousAnimeCanBeRecommended(t *testing.T) {
	snapshot := realCatalogue(t)
	for _, id := range []int{16498, 30276} { // Attack on Titan, One Punch Man
		if a := snapshot.ByID[id]; a == nil || !a.Recommendable || !slices.Contains(model.Candidates, id) {
			t.Errorf("anime %d can't be recommended", id)
		}
	}
}

// TestPrivateLists checks the picks for the lists in the folder PRIVATE_LISTS, and prints them
// with -v. Its output is as private as the lists.
//
//	CATALOGUE_PATH=~/Projects/mal-assistant-v2/training/data/catalogue.db \
//	PRIVATE_LISTS=~/Projects/research-mal-assistant/data \
//	go test ./internal/recommend -run PrivateLists -v
func TestPrivateLists(t *testing.T) {
	folder := os.Getenv("PRIVATE_LISTS")
	if folder == "" {
		t.Skip("PRIVATE_LISTS isn't set")
	}
	files, _ := filepath.Glob(filepath.Join(folder, "list_*.json"))
	if len(files) == 0 {
		t.Fatal("no lists")
	}
	snapshot := realCatalogue(t)
	var newPicks [][]int // For each list.
	for i, file := range files {
		// Not the file's name, which has the username.
		t.Run(fmt.Sprint(i+1), func(t *testing.T) {
			entries := readPrivateList(t, file)
			result := recommendAll(snapshot, Request{Entries: entries})
			if result.Level != Personal || len(result.Main.Picks) != maxPicks || len(result.New.Picks) != maxNew {
				t.Errorf("got %d %s and %d new picks", len(result.Main.Picks), result.Level, len(result.New.Picks))
			}
			for name, section := range map[string]Section{"main": result.Main, "new": result.New} {
				checkRules(t, snapshot, entries, section.Picks)
				t.Logf("%s: %d entries, %d matching", name, len(entries), section.Matching)
				for i, p := range section.Picks {
					if len(p.Because) == 0 && len(p.Shared) == 0 {
						t.Errorf("%s has no reason", p.Anime.Title)
					}
					t.Log(describe(snapshot, i+1, p))
				}
			}
			for i, other := range newPicks {
				shared := 0
				for _, id := range ids(result.New.Picks) {
					if slices.Contains(other, id) {
						shared++
					}
				}
				t.Logf("%d new picks shared with list %d", shared, i+1)
				if shared > maxNew*7/10 {
					t.Error("the new picks don't clearly differ")
				}
			}
			newPicks = append(newPicks, ids(result.New.Picks))
		})
	}
}

func readPrivateList(t *testing.T, file string) []mal.ListEntry {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var list []struct {
		Node       struct{ ID int }
		ListStatus struct {
			Status string
			Score  int
		} `json:"list_status"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	var entries []mal.ListEntry
	for _, e := range list {
		entries = append(entries, mal.ListEntry{AnimeID: e.Node.ID, Status: e.ListStatus.Status, Score: e.ListStatus.Score})
	}
	return entries
}

// checkRules follows the relations itself instead of using what the catalogue made of them.
func checkRules(t *testing.T, snapshot *catalogue.Snapshot, entries []mal.ListEntry, picks []Pick) {
	t.Helper()
	const all = "sequel prequel side_story parent_story summary full_story alternative_version"
	linked := map[int][]int{}
	for _, a := range snapshot.Anime {
		for _, r := range a.Relations {
			if slices.Contains(strings.Fields(all), r.Type) {
				linked[a.ID] = append(linked[a.ID], r.AnimeID)
				linked[r.AnimeID] = append(linked[r.AnimeID], a.ID)
			}
		}
	}
	taken := map[int]string{}
	var take func(id int, why string)
	take = func(id int, why string) {
		if taken[id] == "" {
			taken[id] = why
			for _, other := range linked[id] {
				take(other, why)
			}
		}
	}
	for _, e := range entries {
		if e.Status != "plan_to_watch" {
			take(e.AnimeID, "is in a franchise on the list")
		}
	}
	for _, p := range picks {
		a := p.Anime
		if why := taken[a.ID]; why != "" {
			t.Errorf("%s %s", a.Title, why)
		}
		take(a.ID, "is in the franchise of another pick")
		if a.Rating == "rx" || slices.Contains(a.Genres, 12) || slices.Contains(a.Genres, 49) {
			t.Errorf("%s is explicit", a.Title)
		}
		reached := map[int]bool{}
		var follow func(from *catalogue.Anime)
		follow = func(from *catalogue.Anime) {
			if from == nil || reached[from.ID] {
				return
			}
			reached[from.ID] = true
			// The exact rule for previews has its own test.
			mayBePreview := from.Episodes == 1 && from.Type != "movie" || slices.Contains([]string{"pv", "cm", "music"}, from.Type)
			if !mayBePreview && from.StartDate != "" && from.StartDate < a.StartDate && !strings.HasPrefix(a.StartDate, from.StartDate) {
				t.Errorf("%s comes after %s", a.Title, from.Title)
			}
			for _, r := range from.Relations {
				if slices.Contains([]string{"prequel", "parent_story", "full_story"}, r.Type) {
					follow(snapshot.ByID[r.AnimeID])
				}
			}
		}
		follow(a)
	}
}

func title(a *catalogue.Anime) string {
	if a.EnglishTitle != "" {
		return a.EnglishTitle
	}
	return a.Title
}

func describe(snapshot *catalogue.Snapshot, place int, p Pick) string {
	var because []string
	for _, a := range p.Because {
		because = append(because, title(a))
	}
	for _, id := range p.Shared {
		because = append(because, snapshot.Genres[id])
	}
	text := fmt.Sprintf("%d. %s (%s %.4s, #%d): %s", place, title(p.Anime), p.Anime.Type, p.Anime.StartDate, p.Anime.Popularity, strings.Join(because, " | "))
	if p.More > 0 {
		text += fmt.Sprintf(" | +%d", p.More)
	}
	if p.Planned {
		text += " [planned]"
	}
	return text
}

func BenchmarkRecommend(b *testing.B) {
	snapshot := realCatalogue(b)
	recommender := New(model)
	recommender.Use(snapshot)
	var known []*catalogue.Anime
	for _, a := range snapshot.Anime {
		if slices.Contains(model.Candidates, a.ID) {
			known = append(known, a)
		}
	}
	for _, n := range []int{20, 300, 1000, 3000} {
		var entries []mal.ListEntry
		among := min(3*n, len(known)) // The most popular, as on real lists.
		for i := range n {
			entries = append(entries, mal.ListEntry{AnimeID: known[i*among/n].ID, Status: "completed", Score: 5 + i%6})
		}
		first := recommender.Recommend(Request{Entries: entries})
		if len(first.Main.Picks) < 3 {
			b.Fatalf("%d entries: only %d picks", n, len(first.Main.Picks))
		}
		for name, request := range map[string]Request{
			"plain":          {Entries: entries},
			"not_interested": {Entries: entries, NotInterested: ids(first.Main.Picks[:3])},
		} {
			b.Run(fmt.Sprintf("%d/%s", n, name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					recommender.Recommend(request)
				}
			})
		}
	}
}

// BenchmarkPrepare measures what happens after the start and before a refreshed catalogue is used.
func BenchmarkPrepare(b *testing.B) {
	snapshot := realCatalogue(b)
	for b.Loop() {
		prepare(model, snapshot)
	}
}

func BenchmarkNewSnapshot(b *testing.B) {
	s := realCatalogue(b)
	for b.Loop() {
		catalogue.NewSnapshot(s.RefreshedAt, s.Anime, s.Genres)
	}
}
