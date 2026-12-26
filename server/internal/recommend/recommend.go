// Package recommend turns a visitor's list into picks that follow the product rules.
package recommend

import (
	"cmp"
	"slices"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/scoring"
)

const (
	maxPicks          = 20
	notInterestedCost = 4 // Subtracted from the score x the average similarity to anime not interested in.
	namedReasons      = 2
)

// Request is what a visitor asks for. Entries and NotInterested must not have the same
// anime twice.
type Request struct {
	Entries       []mal.ListEntry
	NotInterested []int // MAL IDs.
	Filters       Filters
}

// Result has the best picks, the best first.
type Result struct {
	Picks    []Pick
	Matching int // How many picks there would be without a limit.
}

// Pick is a recommended anime.
type Pick struct {
	Anime   *catalogue.Anime
	Planned bool // It is on the visitor's plan-to-watch list.
	// Because has one or two liked anime that did most for the pick, and More counts the others.
	Because []*catalogue.Anime
	More    int
}

// candidate is an anime that may become a pick.
type candidate struct {
	anime *catalogue.Anime
	index int // In scoring.Model.Candidates.
	score float64
}

// Recommend picks from the anime the models know. Without any liked anime it finds nothing,
// because every pick needs a reason.
func Recommend(model *scoring.Model, snapshot *catalogue.Snapshot, request Request) Result {
	scored := model.Score(request.Entries)
	if len(scored.Liked) == 0 {
		return Result{}
	}
	list := readList(snapshot, request)
	candidates := findCandidates(model, snapshot, list, request, scored.Scores)
	result := Result{Matching: len(candidates)}
	// Nearly always the first batch is enough. The next ones grow, because each costs about the
	// same time however many anime are in it.
	for size := maxPicks; len(result.Picks) < maxPicks && len(candidates) > 0; size *= 4 {
		batch := candidates[:min(size, len(candidates))]
		candidates = candidates[len(batch):]
		indexes := make([]int, len(batch))
		for i, c := range batch {
			indexes[i] = c.index
		}
		for i, reasons := range scored.Reasons(indexes) {
			if len(result.Picks) == maxPicks {
				break
			}
			because, more := explain(snapshot, reasons)
			if len(because) == 0 {
				result.Matching--
				continue
			}
			a := batch[i].anime
			result.Picks = append(result.Picks, Pick{Anime: a, Planned: list.planned[a.ID], Because: because, More: more})
		}
	}
	return result
}

// list is what the rules need to know about a visitor's choices.
type list struct {
	planned           map[int]bool // Anime IDs.
	plannedFranchises map[int]bool
	hiddenFranchises  map[int]bool // Started, or not interested in.
}

func readList(snapshot *catalogue.Snapshot, request Request) list {
	l := list{planned: map[int]bool{}, plannedFranchises: map[int]bool{}, hiddenFranchises: map[int]bool{}}
	for _, e := range request.Entries {
		a := snapshot.ByID[e.AnimeID]
		switch {
		case a == nil:
		case e.Status == "plan_to_watch":
			l.planned[a.ID] = true
			l.plannedFranchises[a.Franchise] = true
		default:
			l.hiddenFranchises[a.Franchise] = true
		}
	}
	for _, id := range request.NotInterested {
		if a := snapshot.ByID[id]; a != nil {
			l.hiddenFranchises[a.Franchise] = true
		}
	}
	return l
}

// findCandidates returns the best anime of each franchise that has one the rules and filters
// allow, the highest score first.
func findCandidates(model *scoring.Model, snapshot *catalogue.Snapshot, list list, request Request, scores []float64) []candidate {
	average := mean(scores)
	similarity := model.Similarity(request.NotInterested) // Nil when there is nothing to compare with.

	best := map[int]candidate{} // By franchise.
	for i, id := range model.Candidates {
		a := snapshot.ByID[id]
		// The rules are checked again because the catalogue can be newer than the models.
		// Similarity only changes the order. Otherwise hiding an anime could bring in others,
		// because it raises the scores of those that are very different.
		if a == nil || !a.Recommendable || scores[i] <= average ||
			list.hiddenFranchises[a.Franchise] ||
			request.Filters.HidePlanned && list.plannedFranchises[a.Franchise] ||
			!request.Filters.match(a) {
			continue
		}
		score := scores[i]
		if similarity != nil {
			score -= notInterestedCost * similarity[i]
		}
		if other, ok := best[a.Franchise]; !ok || score > other.score {
			best[a.Franchise] = candidate{a, i, score}
		}
	}

	candidates := make([]candidate, 0, len(best))
	for _, c := range best {
		candidates = append(candidates, c)
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.index, b.index))
	})
	return candidates
}

// explain names the liked anime that add most, from different franchises, and counts the others.
func explain(snapshot *catalogue.Snapshot, reasons []scoring.Reason) (because []*catalogue.Anime, more int) {
	for _, r := range reasons {
		a := snapshot.ByID[r.AnimeID]
		if a == nil {
			continue // MAL no longer lists it, so there is no title to show.
		}
		if len(because) < namedReasons && !slices.ContainsFunc(because, func(b *catalogue.Anime) bool { return b.Franchise == a.Franchise }) {
			because = append(because, a)
		} else {
			more++
		}
	}
	return because, more
}

func mean(values []float64) float64 {
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}
