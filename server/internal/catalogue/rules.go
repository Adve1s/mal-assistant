package catalogue

import (
	"cmp"
	"slices"
	"time"
)

// The product rules behind these are in docs/SPEC.md. They must be the same as in
// training/catalogue.py, because the models only score what those allow.
var (
	franchiseRelations = []string{"sequel", "prequel", "side_story", "parent_story", "summary", "full_story", "alternative_version"}
	// earlierRelations lead to what should be watched first.
	earlierRelations   = []string{"prequel", "parent_story", "full_story"}
	recommendableTypes = []string{"tv", "ona", "ova", "movie", "special", "tv_special"}
	videoTypes         = []string{"pv", "cm", "music"}
	explicitGenres     = []int{12, 49} // Hentai, Erotica
)

// maxPreviewLead is how long before a series its preview can be.
const maxPreviewLead = 90 * 24 * time.Hour

// NewSnapshot makes a snapshot of anime, which must be sorted by popularity.
func NewSnapshot(refreshedAt time.Time, anime []*Anime, genres map[int]string) *Snapshot {
	s := &Snapshot{RefreshedAt: refreshedAt, Anime: anime, ByID: make(map[int]*Anime, len(anime)), Genres: genres}
	for _, a := range anime {
		s.ByID[a.ID] = a
	}
	s.setFranchises()
	for _, a := range anime {
		a.Recommendable = a.RelationsKnown && Allowed(a) && !s.hasEarlier(a)
	}
	s.setSequels()
	return s
}

// setSequels sums up the sequels of every recommendable anime.
func (s *Snapshot) setSequels() {
	// MAL has some links on one side only, and relations of anime without a score aren't fetched.
	next := map[int][]*Anime{}
	type pair struct{ a, b int }
	otherVersion := map[pair]bool{}
	summary := map[pair]bool{} // The first sums up the second.
	for _, a := range s.Anime {
		for _, r := range a.Relations {
			b := s.ByID[r.AnimeID]
			if b == nil {
				continue
			}
			switch r.Type {
			case "sequel":
				next[a.ID] = append(next[a.ID], b)
			case "prequel":
				next[b.ID] = append(next[b.ID], a)
			case "alternative_version":
				otherVersion[pair{a.ID, b.ID}] = true
				otherVersion[pair{b.ID, a.ID}] = true
			case "summary":
				summary[pair{b.ID, a.ID}] = true
			case "full_story":
				summary[pair{a.ID, b.ID}] = true
			}
		}
	}
	for _, a := range s.Anime {
		if !a.Recommendable {
			continue
		}
		story := []*Anime{a} // With all its sequels.
		reached := map[int]bool{a.ID: true}
		for i := 0; i < len(story); i++ {
			for _, b := range next[story[i].ID] {
				if !reached[b.ID] {
					reached[b.ID] = true
					story = append(story, b)
				}
			}
		}
		// Of several versions, the most popular one counts. A sequel that is also linked as another
		// version of a itself still continues it.
		slices.SortStableFunc(story[1:], func(a, b *Anime) int { return cmp.Compare(b.ListUsers, a.ListUsers) })
		a.Sequels = Sequels{}
		var counted []*Anime
		for _, b := range story[1:] {
			if slices.Contains(videoTypes, b.Type) || explicit(b) ||
				slices.ContainsFunc(story, func(c *Anime) bool { return summary[pair{b.ID, c.ID}] }) ||
				slices.ContainsFunc(counted, func(c *Anime) bool { return otherVersion[pair{b.ID, c.ID}] }) {
				continue
			}
			counted = append(counted, b)
			a.Sequels.add(b)
		}
	}
}

func (s *Sequels) add(a *Anime) {
	s.Count++
	if a.Type == "movie" {
		s.Movies++
	}
	switch {
	case a.Episodes > 0:
		s.Episodes += a.Episodes
	case a.Type == "movie":
		s.Episodes++
	case a.Type == "tv" || a.Type == "ona" || a.Type == "unknown": // Often just announced.
		s.UnknownSeasons++
		s.Minimum = true
	default:
		s.Episodes++
		s.Minimum = true
	}
}

// Allowed says whether a follows the product rules that need no relations.
func Allowed(a *Anime) bool {
	return slices.Contains(recommendableTypes, a.Type) &&
		a.Status != "not_yet_aired" &&
		!explicit(a)
}

func explicit(a *Anime) bool {
	return a.Rating == "rx" ||
		slices.ContainsFunc(a.Genres, func(id int) bool { return slices.Contains(explicitGenres, id) })
}

// setFranchises gives every group of connected anime the ID of its most popular one.
func (s *Snapshot) setFranchises() {
	// A link counts in both directions, even when MAL has it on one side only.
	linked := map[int][]*Anime{}
	for _, a := range s.Anime {
		for _, r := range a.Relations {
			if b := s.ByID[r.AnimeID]; b != nil && slices.Contains(franchiseRelations, r.Type) {
				linked[a.ID] = append(linked[a.ID], b)
				linked[b.ID] = append(linked[b.ID], a)
			}
		}
	}
	done := make(map[int]bool, len(s.Anime))
	for _, first := range s.Anime {
		if done[first.ID] {
			continue
		}
		done[first.ID] = true
		for todo := []*Anime{first}; len(todo) > 0; {
			a := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			a.Franchise = first.ID
			for _, b := range linked[a.ID] {
				if !done[b.ID] {
					done[b.ID] = true
					todo = append(todo, b)
				}
			}
		}
	}
}

// hasEarlier says whether anything that should be watched before a, directly or through
// others, started airing before it. A prequel made later doesn't count, and neither does a preview.
func (s *Snapshot) hasEarlier(a *Anime) bool {
	reached := map[int]bool{a.ID: true}
	for todo := []*Anime{a}; len(todo) > 0; {
		from := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, r := range from.Relations {
			b := s.ByID[r.AnimeID]
			if b == nil || reached[b.ID] || !slices.Contains(earlierRelations, r.Type) {
				continue
			}
			if before(b.StartDate, a.StartDate) && !isPreview(b, a) {
				return true
			}
			reached[b.ID] = true
			todo = append(todo, b)
		}
	}
	return false
}

// isPreview says whether nobody needs to see b, which started airing before a, to start with a:
// b is a promo, commercial or music video, or a single episode shown shortly before a series that is much
// more popular.
func isPreview(b, a *Anime) bool {
	if slices.Contains(videoTypes, b.Type) {
		return true
	}
	if b.Type == "movie" || b.Episodes != 1 || a.Episodes == 1 || 2*b.ListUsers >= a.ListUsers {
		return false
	}
	shown, errShown := time.Parse(time.DateOnly, b.StartDate)
	started, errStarted := time.Parse(time.DateOnly, a.StartDate)
	return errShown == nil && errStarted == nil && started.Sub(shown) <= maxPreviewLead
}

// before compares only what both dates have: 2023 isn't before 2023-04-01, and an unknown
// date isn't before or after anything.
func before(a, b string) bool {
	n := min(len(a), len(b))
	return a[:n] < b[:n]
}
