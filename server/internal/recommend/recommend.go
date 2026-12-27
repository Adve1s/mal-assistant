// Package recommend turns a visitor's list into picks that follow the product rules.
package recommend

import (
	"cmp"
	"maps"
	"slices"
	"sync/atomic"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/scoring"
)

const (
	maxPicks          = 20
	maxNew            = 10
	notInterestedCost = 4 // Subtracted from the score x the average similarity to anime not interested in.
	namedReasons      = 2
	namedGenres       = 2

	// How many liked anime a list needs.
	enoughForPicks = 5
	enoughForGood  = 20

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

// Result has the picks for both tabs.
type Result struct {
	Level Level
	Main  Section
	New   Section // Recent anime that the models don't cover.
}

// Level says how personal the picks are. It depends on how many liked anime the models know.
type Level string

const (
	Popular  Level = "popular"  // Not personal and without reasons.
	Basic    Level = "basic"    // Personal, but more ratings improve it.
	Personal Level = "personal" // Personal.
)

// Section has the best picks, the best first.
type Section struct {
	Picks    []Pick
	Matching int // How many picks there would be without a limit.
}

// Pick is a recommended anime.
type Pick struct {
	Anime   *catalogue.Anime
	Planned bool // It is on the visitor's plan-to-watch list.
	// Because has the one or two liked anime that did most for the pick, and More counts the others.
	// Only personal main picks have them.
	Because []*catalogue.Anime
	More    int
	// Shared has up to two genres that liked anime have too. Only new picks have them, and
	// only when enough is liked for personal picks.
	Shared []int
}

// Recommender finds picks. Any number of requests can use it at once, after the first call of Use.
type Recommender struct {
	model   *scoring.Model
	current atomic.Pointer[prepared]
}

func New(model *scoring.Model) *Recommender {
	return &Recommender{model: model}
}

// Use makes later requests pick from snapshot. It takes a while, during which requests still get
// the previous one.
func (r *Recommender) Use(snapshot *catalogue.Snapshot) {
	r.current.Store(prepare(r.model, snapshot))
}

// Snapshot returns the catalogue that is picked from.
func (r *Recommender) Snapshot() *catalogue.Snapshot { return r.current.Load().snapshot }

// Genres returns the IDs of the genres that picks can have, in no particular order. The
// result must not be changed.
func (r *Recommender) Genres() []int { return r.current.Load().genres }

func (p *prepared) findGenres() []int {
	genres := map[int]bool{}
	for _, a := range slices.Concat(p.known.anime, p.new.anime) {
		if a.Recommendable {
			for _, id := range a.Genres {
				genres[id] = true
			}
		}
	}
	return slices.Collect(maps.Keys(genres))
}

// Recommend finds the picks for one visitor.
func (r *Recommender) Recommend(request Request) Result {
	p := r.current.Load()
	snapshot := p.snapshot
	scored := r.model.Score(request.Entries)
	list := readList(snapshot, request)
	result := Result{New: findNew(p, list, request, scored)}
	switch liked := len(scored.Liked); {
	case liked < enoughForPicks:
		result.Level = Popular
		result.Main = findPopular(p, list, request)
	case liked < enoughForGood:
		result.Level = Basic
		result.Main = findPersonal(r.model, snapshot, list, request, scored)
	default:
		result.Level = Personal
		result.Main = findPersonal(r.model, snapshot, list, request, scored)
	}
	return result
}

// findPersonal picks from the anime the models know. Every pick needs a reason.
func findPersonal(model *scoring.Model, snapshot *catalogue.Snapshot, list list, request Request, scored *scoring.Result) Section {
	adjusted := slices.Clone(scored.Scores)
	addScaled(adjusted, model.Similarity(request.NotInterested), -notInterestedCost)
	average := mean(scored.Scores)
	anime := make([]*catalogue.Anime, len(model.Candidates))
	for i, id := range model.Candidates {
		// The average is compared with the score before "Not interested", which also raises the
		// scores of very different anime. Otherwise hiding one anime could bring in others.
		if scored.Scores[i] > average {
			anime[i] = snapshot.ByID[id]
		}
	}
	candidates := list.best(anime, adjusted, request.Filters)
	if len(scored.Liked) < enoughLiked {
		candidates = scored.WithReason(candidates)
	}
	section := Section{Matching: len(candidates)}
	candidates = candidates[:min(maxPicks, len(candidates))]
	for i, reasons := range scored.Reasons(candidates) {
		because, more := explain(snapshot, reasons)
		if len(because) == 0 { // Very rare here.
			section.Matching--
			continue
		}
		a := anime[candidates[i]]
		section.Picks = append(section.Picks, Pick{Anime: a, Planned: list.planned[a.ID], Because: because, More: more})
	}
	return section
}

// findPopular picks popular, well-rated anime from those the models know.
func findPopular(p *prepared, list list, request Request) Section {
	scores := slices.Clone(p.known.base)
	p.lowerSimilar(scores, p.known, request.NotInterested)
	anime := slices.Clone(p.known.anime)
	for i, base := range p.known.base {
		if base <= 0 { // Below average, as in findPersonal.
			anime[i] = nil
		}
	}
	candidates := list.best(anime, scores, request.Filters)
	section := Section{Matching: len(candidates)}
	for _, i := range candidates[:min(maxPicks, len(candidates))] {
		section.Picks = append(section.Picks, Pick{Anime: anime[i], Planned: list.planned[anime[i].ID]})
	}
	return section
}

// findNew picks from recent anime that the models don't cover.
func findNew(p *prepared, list list, request Request, scored *scoring.Result) Section {
	scores := slices.Clone(p.new.base)
	var genres map[int]int // How many liked anime have each.
	if len(scored.Liked) >= enoughForPicks {
		addScaled(scores, standardise(p.taste(scored.Scores)), tasteWeight)
		genres = p.countGenres(scored.Liked)
	}
	p.lowerSimilar(scores, p.new, request.NotInterested)
	candidates := list.best(p.new.anime, scores, request.Filters)
	section := Section{Matching: len(candidates)}
	for _, i := range candidates[:min(maxNew, len(candidates))] {
		a := p.new.anime[i]
		section.Picks = append(section.Picks, Pick{Anime: a, Planned: list.planned[a.ID], Shared: p.sharedGenres(a, genres)})
	}
	return section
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

// best returns the best anime of each franchise that has one the rules and filters allow, the
// highest score first, as indexes. Some of the anime can be nil.
func (l list) best(anime []*catalogue.Anime, scores []float64, filters Filters) []int {
	best := map[int]int{} // Index by franchise.
	for i, a := range anime {
		// The rules are checked again because the catalogue can be newer than the models.
		if a == nil || !a.Recommendable ||
			l.hiddenFranchises[a.Franchise] ||
			filters.HidePlanned && l.plannedFranchises[a.Franchise] ||
			!filters.match(a) {
			continue
		}
		if other, ok := best[a.Franchise]; !ok || scores[i] > scores[other] {
			best[a.Franchise] = i
		}
	}
	return slices.SortedFunc(maps.Values(best), func(a, b int) int {
		return cmp.Or(cmp.Compare(scores[b], scores[a]), cmp.Compare(a, b))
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
