package scoring

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Adve1s/mal-assistant/server/internal/mal"
)

// tolerance allows for the fixtures being rounded to 4 decimals.
const tolerance = 0.0001

func loadModel(t testing.TB) *Model {
	t.Helper()
	m, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func near(a, b float64) bool {
	return math.Abs(a-b) <= tolerance
}

// best returns the indexes of the n highest scores, the highest first.
func best(scores []float64, n int) []int {
	order := make([]int, len(scores))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(scores[b], scores[a]) })
	return order[:n]
}

// The fixtures come from training/fixtures.py, which describes them.
func TestMatchesTraining(t *testing.T) {
	type reason struct {
		ID   int
		Adds float64
	}
	var lists map[string]struct {
		Entries []struct {
			ID     int
			Status string
			Score  int
		}
		Evidence []struct {
			ID         int
			Liked      bool
			Value      float64
			Preference float64
		}
		Top []struct {
			ID       int
			Score    float64
			Because  []reason
			Positive int
		}
	}
	data, err := os.ReadFile("testdata/lists.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &lists); err != nil {
		t.Fatal(err)
	}
	if len(lists) == 0 {
		t.Fatal("no lists")
	}

	m := loadModel(t)
	for name, list := range lists {
		t.Run(name, func(t *testing.T) {
			var entries []mal.ListEntry
			for _, e := range list.Entries {
				entries = append(entries, mal.ListEntry{AnimeID: e.ID, Status: e.Status, Score: e.Score})
			}
			result := m.Score(entries)

			var liked []int
			if len(result.evidence) != len(list.Evidence) {
				t.Fatalf("got %d entries that count, want %d", len(result.evidence), len(list.Evidence))
			}
			for i, want := range list.Evidence {
				got := result.evidence[i]
				if got.animeID != want.ID || got.liked != want.Liked || !near(got.value, want.Value) || !near(got.preference, want.Preference) {
					t.Errorf("evidence: got %+v, want %+v", got, want)
				}
				if want.Liked {
					liked = append(liked, want.ID)
				}
			}
			if !slices.Equal(result.Liked, liked) {
				t.Errorf("liked: got %v, want %v", result.Liked, liked)
			}

			picks := best(result.Scores, len(list.Top))
			reasons := result.Reasons(picks)
			for i, want := range list.Top {
				if id := m.Candidates[picks[i]]; id != want.ID || !near(result.Scores[picks[i]], want.Score) {
					t.Errorf("place %d: got anime %d with %f, want %d with %f", i+1, id, result.Scores[picks[i]], want.ID, want.Score)
					continue
				}
				if len(reasons[i]) != want.Positive {
					t.Errorf("anime %d: got %d reasons, want %d", want.ID, len(reasons[i]), want.Positive)
					continue
				}
				for k, because := range want.Because {
					if got := reasons[i][k]; got.AnimeID != because.ID || !near(got.Adds, because.Adds) {
						t.Errorf("anime %d, reason %d: got %+v, want %+v", want.ID, k+1, got, because)
					}
				}
			}
		})
	}
}

// Without any evidence there must still be a real score for everything.
func TestScoreOfEmptyList(t *testing.T) {
	result := loadModel(t).Score(nil)
	for i, score := range result.Scores {
		if math.IsNaN(score) || math.IsInf(score, 0) {
			t.Fatalf("candidate %d has score %f", i, score)
		}
	}
	if len(result.Liked) != 0 || len(result.Reasons([]int{0})[0]) != 0 {
		t.Error("an empty list has liked anime or reasons")
	}
}

// Reasons must match scoring the list again without the anime. A single entry leaves nothing,
// which the net treats differently, and a long list must not lose precision.
func TestReasonsMatchScoringWithout(t *testing.T) {
	m := loadModel(t)
	for _, n := range []int{1, 2, 3000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			// The unknown anime moves the average away from the score of a single entry.
			entries := append(madeUpList(m, n), mal.ListEntry{AnimeID: -2, Status: "completed", Score: 1})
			result := m.Score(entries)
			picks := best(result.Scores, 20)
			checked := 0
			for i, reasons := range result.Reasons(picks) {
				if len(reasons) == 0 {
					continue
				}
				checked++
				// Planned entries wouldn't count for the average, but an unknown one does.
				without := slices.Clone(entries)
				at := slices.IndexFunc(without, func(e mal.ListEntry) bool { return e.AnimeID == reasons[0].AnimeID })
				without[at].AnimeID = -1
				fall := result.Scores[picks[i]] - m.Score(without).Scores[picks[i]]
				if math.Abs(reasons[0].Adds-fall) > 1e-9 {
					t.Errorf("place %d: anime %d adds %f, but the score falls by %f", i+1, reasons[0].AnimeID, reasons[0].Adds, fall)
				}
			}
			if checked == 0 {
				t.Error("no pick has a reason")
			}
		})
	}
}

func TestWithReason(t *testing.T) {
	m := loadModel(t)
	for _, n := range []int{0, 1, 5, 100} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			result := m.Score(madeUpList(m, n))
			picks := best(result.Scores, 1000)
			var want []int
			for i, reasons := range result.Reasons(picks) {
				if len(reasons) > 0 {
					want = append(want, picks[i])
				}
			}
			if got := result.WithReason(picks); !slices.Equal(got, want) {
				t.Errorf("got %d picks, want %d", len(got), len(want))
			}
		})
	}
}

func TestSilu(t *testing.T) {
	for x := -20.0; x <= 20; x += 0.0007 {
		if got, want := silu(x), x/(1+math.Exp(-x)); math.Abs(got-want) > 1e-6 {
			t.Fatalf("silu(%f) = %f, want %f", x, got, want)
		}
	}
	for _, x := range []float64{-16, 16} {
		if got, want := silu(x), x/(1+math.Exp(-x)); math.Abs(got-want) > 1e-12 {
			t.Errorf("silu(%f) = %f, want %f", x, got, want)
		}
	}
}

// Score and weight index with the columns, and weight searches them.
func TestColumnsAreAscendingAndKnown(t *testing.T) {
	m := loadModel(t)
	for row := range m.linear.scales {
		last := -1
		for k := range m.linear.kept {
			c := column(m.linear.columns, row*m.linear.kept+k)
			if c <= last || c >= len(m.linear.scales) {
				t.Fatalf("row %d has column %d after %d", row, c, last)
			}
			last = c
		}
	}
}

func TestLoadRefusesBrokenFiles(t *testing.T) {
	otherID := linearFile[:16] + "\xff\xff\xff\x00" + linearFile[20:]
	for _, test := range []struct{ name, linear, net, want string }{
		{"empty", "", netFile, "model.bin: the file is too short"},
		{"cut off", linearFile, netFile[:len(netFile)-1], "net.bin: the file is too short"},
		{"too long", linearFile + "x", netFile, "model.bin: the file is too long"},
		{"swapped", netFile, linearFile, "model.bin: unknown file format"},
		{"other anime", otherID, netFile, "same training"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := load(test.linear, test.net); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got error %v, want one with %q", err, test.want)
			}
		})
	}
}

// madeUpList returns a list with n anime spread over all that the models know.
func madeUpList(m *Model, n int) []mal.ListEntry {
	ids := make([]int, 0, len(m.rowOf))
	for id := range m.rowOf {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	entries := make([]mal.ListEntry, n)
	for i := range entries {
		entries[i] = mal.ListEntry{AnimeID: ids[i*len(ids)/n], Status: "completed", Score: 5 + i%6}
	}
	return entries
}

func BenchmarkLoad(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		loadModel(b)
	}
}

func BenchmarkScore(b *testing.B) {
	m := loadModel(b)
	for _, n := range []int{20, 300, 1000, 3000} {
		entries := madeUpList(m, n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				m.Score(entries)
			}
		})
	}
}

func BenchmarkReasons(b *testing.B) {
	m := loadModel(b)
	for _, n := range []int{20, 300, 1000, 3000} {
		result := m.Score(madeUpList(m, n))
		picks := best(result.Scores, 20)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				result.Reasons(picks)
			}
		})
	}
}
