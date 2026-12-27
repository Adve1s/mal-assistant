package recommend

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
	"github.com/Adve1s/mal-assistant/server/internal/mal"
	"github.com/Adve1s/mal-assistant/server/internal/scoring"
)

// The product rules behind these are in docs/SPEC.md. They must be the same as in
// training/new_anime.py, which measures them. That has no "Not interested".
const (
	newSince     = "2025" // As text it comes before 2025-01 and 2025-01-01.
	minListUsers = 10_000

	ageWeight           = 0.75
	minAge              = 90 // Days. Younger anime count as this old.
	scoreWeight         = 0.5
	tasteWeight         = 0.5
	notInterestedWeight = 0.25
	nearestKnown        = 50 // Known anime that say how much a visitor would like a new one.
	typicalSeen         = 30 // A typical visitor has seen this many of the most popular anime.

	// What makes two anime similar.
	genresWeight  = 0.5
	studiosWeight = 0.2
	kindWeight    = 0.15 // Source, type and age rating.
	yearWeight    = 0.1
	yearsApart    = 10 // The similarity of the years falls to 1/e over this many.
)

// prepared is what the New section and the popular list need, which is the same for every
// visitor as long as the catalogue is.
type prepared struct {
	snapshot *catalogue.Snapshot
	rarity   rarity
	known    group // The candidates of the models.
	column   []int // The index in scoring.Model.Candidates of each known one.
	new      group
	nearest  [][]int   // For each new anime, the most similar known ones.
	genres   []int     // IDs of those that picks can have.
	typical  []float64 // The score of each known anime for a typical visitor, standardised.
}

// group is a set of anime that are ranked against each other.
type group struct {
	anime    []*catalogue.Anime
	profiles []profile
	base     []float64 // How popular and well-rated each is. The average is 0.
}

func prepare(model *scoring.Model, snapshot *catalogue.Snapshot) *prepared {
	p := &prepared{snapshot: snapshot, rarity: newRarity(snapshot.Anime)}
	var known, unknown []*catalogue.Anime
	for i, id := range model.Candidates {
		if a := snapshot.ByID[id]; a != nil && a.Score > 0 {
			known = append(known, a)
			p.column = append(p.column, i)
		}
	}
	var typical []mal.ListEntry
	for _, a := range snapshot.Anime {
		if len(typical) < typicalSeen && model.Knows(a.ID) {
			typical = append(typical, mal.ListEntry{AnimeID: a.ID, Status: "completed"})
		}
		if _, covered := slices.BinarySearch(model.Candidates, a.ID); !covered && isNew(a) {
			unknown = append(unknown, a)
		}
	}
	p.known, p.new = p.newGroup(known, listUsers(known)), p.newGroup(unknown, listUsersForAge(unknown, snapshot.RefreshedAt))
	p.genres = p.findGenres()
	p.typical = p.standardScores(model.Score(typical).Scores)

	for _, n := range p.new.profiles {
		p.nearest = append(p.nearest, highest(p.similarity(p.known, []profile{n}), nearestKnown))
	}
	return p
}

// isNew says whether the New section ranks a, if the models don't cover it. The rules on
// franchises and relations come later, because they shouldn't change what is average.
func isNew(a *catalogue.Anime) bool {
	return a.StartDate >= newSince && a.ListUsers >= minListUsers && a.Score > 0 && catalogue.Allowed(a)
}

// newGroup needs to know how popular each anime is, on any scale.
func (p *prepared) newGroup(anime []*catalogue.Anime, popularity []float64) group {
	g := group{anime: anime}
	var scores []float64
	for _, a := range anime {
		g.profiles = append(g.profiles, p.rarity.profile(a))
		scores = append(scores, a.Score)
	}
	g.base = standardise(popularity)
	addScaled(g.base, standardise(scores), scoreWeight)
	return g
}

// listUsers returns the logarithm of each anime's list users.
func listUsers(anime []*catalogue.Anime) []float64 {
	var users []float64
	for _, a := range anime {
		users = append(users, math.Log(float64(max(a.ListUsers, 1))))
	}
	return users
}

// listUsersForAge is listUsers, but lower for older anime, which had more time to gather them.
func listUsersForAge(anime []*catalogue.Anime, now time.Time) []float64 {
	users := listUsers(anime)
	for i, a := range anime {
		users[i] -= ageWeight * math.Log(max(daysSince(a.StartDate, now), minAge))
	}
	return users
}

// daysSince counts from the first day that date can mean, because MAL may know only the year or month.
func daysSince(date string, now time.Time) float64 {
	start, err := time.Parse(time.DateOnly, date+"2006-01-01"[min(len(date), len(time.DateOnly)):])
	if err != nil {
		return 0
	}
	return math.Floor(now.Sub(start).Hours() / 24)
}

// standardScores picks the known anime from scores for all of the models' candidates.
func (p *prepared) standardScores(scores []float64) []float64 {
	var of []float64
	for _, i := range p.column {
		of = append(of, scores[i])
	}
	return standardise(of)
}

// taste returns how much more a visitor would like each new anime than a typical visitor: the
// average over the known anime that are most similar to it. scores are the visitor's.
func (p *prepared) taste(scores []float64) []float64 {
	own := p.standardScores(scores)
	taste := make([]float64, len(p.nearest))
	for i, nearest := range p.nearest {
		for _, k := range nearest {
			taste[i] += (own[k] - p.typical[k]) / float64(len(nearest))
		}
	}
	return taste
}

// lowerSimilar lowers the scores of anime in g that are like those the visitor isn't interested in.
func (p *prepared) lowerSimilar(scores []float64, g group, notInterested []int) {
	var of []profile
	for _, id := range notInterested {
		if a := p.snapshot.ByID[id]; a != nil {
			of = append(of, p.rarity.profile(a))
		}
	}
	if len(of) > 0 {
		addScaled(scores, standardise(p.similarity(g, of)), -notInterestedWeight)
	}
}

// countGenres returns how many of the liked anime have each genre.
func (p *prepared) countGenres(liked []int) map[int]int {
	count := map[int]int{}
	for _, id := range liked {
		if b := p.snapshot.ByID[id]; b != nil {
			for _, g := range b.Genres {
				count[g]++
			}
		}
	}
	return count
}

// sharedGenres returns up to two genres of a that the liked anime have too: the ones that make
// them most similar.
func (p *prepared) sharedGenres(a *catalogue.Anime, count map[int]int) []int {
	shared := slices.DeleteFunc(slices.Clone(a.Genres), func(g int) bool { return count[g] == 0 })
	adds := func(g int) float64 {
		weight := p.rarity.weight(feature{kind: "genre", id: g})
		return weight * weight * float64(count[g])
	}
	slices.SortFunc(shared, func(a, b int) int { return cmp.Or(cmp.Compare(adds(b), adds(a)), cmp.Compare(a, b)) })
	return shared[:min(namedGenres, len(shared))]
}

// feature is something that several anime can have.
type feature struct {
	kind string
	id   int    // Of a genre or studio.
	name string // Of the others.
}

// rarity makes sharing a rare feature count for more than sharing a common one.
type rarity struct {
	number  map[feature]int
	weights []float64 // By number.
}

func newRarity(anime []*catalogue.Anime) rarity {
	r := rarity{number: map[feature]int{}}
	for _, a := range anime {
		for _, part := range parts(a) {
			for _, f := range part.features {
				n, ok := r.number[f]
				if !ok {
					n = len(r.weights)
					r.number[f] = n
					r.weights = append(r.weights, 0)
				}
				r.weights[n]++
			}
		}
	}
	for n, count := range r.weights {
		r.weights[n] = math.Log(float64(len(anime)) / count)
	}
	return r
}

func (r rarity) weight(f feature) float64 { return r.weights[r.number[f]] }

// part is a group of features, and how much of the similarity it decides.
type part struct {
	weight   float64
	features []feature
}

func parts(a *catalogue.Anime) []part {
	var genres, studios []feature
	for _, id := range a.Genres {
		genres = append(genres, feature{kind: "genre", id: id})
	}
	for _, id := range a.Studios {
		studios = append(studios, feature{kind: "studio", id: id})
	}
	kind := []feature{{kind: "source", name: a.Source}, {kind: "type", name: a.Type}, {kind: "rating", name: a.Rating}}
	// Two anime aren't similar because MAL has no details of either.
	kind = slices.DeleteFunc(kind, func(f feature) bool { return f.name == "" })
	return []part{{genresWeight, genres}, {studiosWeight, studios}, {kindWeight, kind}}
}

// profile describes an anime so that the similarity of two is the product of their values for
// the features they share, plus that of the years.
type profile struct {
	features []int // Numbers in rarity.
	values   []float64
	year     int // 0 when unknown.
}

func (r rarity) profile(a *catalogue.Anime) profile {
	var p profile
	for _, part := range parts(a) {
		var squares float64
		for _, f := range part.features {
			squares += r.weight(f) * r.weight(f)
		}
		if squares == 0 {
			continue
		}
		for _, f := range part.features {
			p.features = append(p.features, r.number[f])
			p.values = append(p.values, r.weight(f)*math.Sqrt(part.weight/squares))
		}
	}
	if len(a.StartDate) >= 4 {
		p.year, _ = strconv.Atoi(a.StartDate[:4])
	}
	return p
}

// similarity returns how similar each anime in g is to the given ones, on average.
func (p *prepared) similarity(g group, to []profile) []float64 {
	// The average product with several profiles is the product with their average.
	average := make([]float64, len(p.rarity.weights))
	years := map[int]float64{}
	for _, other := range to {
		for i, f := range other.features {
			average[f] += other.values[i] / float64(len(to))
		}
		if other.year > 0 {
			years[other.year] += 1 / float64(len(to))
		}
	}
	ofYear := map[int]float64{0: 0} // An unknown year is similar to nothing.
	similarity := make([]float64, len(g.profiles))
	for i, own := range g.profiles {
		for k, f := range own.features {
			similarity[i] += own.values[k] * average[f]
		}
		near, ok := ofYear[own.year]
		if !ok {
			for year, share := range years {
				apart := float64(own.year-year) / yearsApart
				near += yearWeight * share * math.Exp(-apart*apart)
			}
			ofYear[own.year] = near
		}
		similarity[i] += near
	}
	return similarity
}

// highest returns the indexes of the n highest values.
func highest(values []float64, n int) []int {
	var best []int // The highest first.
	for i, v := range values {
		if len(best) == n && v <= values[best[n-1]] {
			continue
		}
		at, _ := slices.BinarySearchFunc(best, v, func(b int, v float64) int {
			if values[b] >= v {
				return -1
			}
			return 1
		})
		best = slices.Insert(best, at, i)
		best = best[:min(n, len(best))]
	}
	return best
}

// standardise makes the average 0 and the standard deviation 1. When all values are the same
// they become 0.
func standardise(values []float64) []float64 {
	average := mean(values)
	var variance float64
	for _, v := range values {
		variance += (v - average) * (v - average) / float64(len(values))
	}
	result := make([]float64, len(values))
	for i, v := range values {
		result[i] = (v - average) / max(math.Sqrt(variance), 1e-9)
	}
	return result
}

func addScaled(to, values []float64, scale float64) {
	for i, v := range values {
		to[i] += scale * v
	}
}
