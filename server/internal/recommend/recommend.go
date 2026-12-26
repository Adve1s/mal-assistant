// Package recommend turns a visitor's list into picks that follow the product rules.
package recommend

import (
	"cmp"
	"maps"
	"slices"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/scoring"
)

const (
	maxPicks          = 20
	notInterestedCost = 4 // Subtracted from the score x the average similarity to anime not interested in.
	namedReasons      = 2

	// With this many liked anime, in practice every candidate has a reason. Checking them all
	// would then only take time: about as much as everything else together.
	enoughLiked = 50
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
	// Because has the one or two liked anime that did most for the pick, and More counts the others.
	Because []*catalogue.Anime
	More    int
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
	if len(scored.Liked) < enoughLiked {
		candidates = scored.WithReason(candidates)
	}
	result := Result{Matching: len(candidates)}
	candidates = candidates[:min(maxPicks, len(candidates))]
	for i, reasons := range scored.Reasons(candidates) {
		because, more := explain(snapshot, reasons)
		if len(because) == 0 { // Very rare here.
			result.Matching--
			continue
		}
		a := snapshot.ByID[model.Candidates[candidates[i]]]
		result.Picks = append(result.Picks, Pick{Anime: a, Planned: list.planned[a.ID], Because: because, More: more})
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
// allow, the highest score first, as indexes in scoring.Model.Candidates.
func findCandidates(model *scoring.Model, snapshot *catalogue.Snapshot, list list, request Request, scores []float64) []int {
	average := mean(scores)
	adjusted := slices.Clone(scores)
	for i, similarity := range model.Similarity(request.NotInterested) {
		adjusted[i] -= notInterestedCost * similarity
	}

	best := map[int]int{} // Candidate by franchise.
	for i, id := range model.Candidates {
		a := snapshot.ByID[id]
		// The rules are checked again because the catalogue can be newer than the models.
		// The average is compared with the score before "Not interested", which also raises the
		// scores of very different anime. Otherwise hiding one anime could bring in others.
		if a == nil || !a.Recommendable || scores[i] <= average ||
			list.hiddenFranchises[a.Franchise] ||
			request.Filters.HidePlanned && list.plannedFranchises[a.Franchise] ||
			!request.Filters.match(a) {
			continue
		}
		if other, ok := best[a.Franchise]; !ok || adjusted[i] > adjusted[other] {
			best[a.Franchise] = i
		}
	}
	return slices.SortedFunc(maps.Values(best), func(a, b int) int {
		return cmp.Or(cmp.Compare(adjusted[b], adjusted[a]), cmp.Compare(a, b))
	})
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
