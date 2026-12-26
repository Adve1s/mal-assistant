package catalogue

import (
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
	explicitGenres     = []int{12, 49} // Hentai, Erotica
)

// NewSnapshot makes a snapshot of anime, which must be sorted by popularity.
func NewSnapshot(refreshedAt time.Time, anime []*Anime, genres map[int]string) *Snapshot {
	s := &Snapshot{RefreshedAt: refreshedAt, Anime: anime, ByID: make(map[int]*Anime, len(anime)), Genres: genres}
	for _, a := range anime {
		s.ByID[a.ID] = a
	}
	s.setFranchises()
	for _, a := range anime {
		a.Recommendable = a.RelationsKnown &&
			slices.Contains(recommendableTypes, a.Type) &&
			a.Status != "not_yet_aired" &&
			a.Rating != "rx" &&
			!slices.ContainsFunc(a.Genres, func(id int) bool { return slices.Contains(explicitGenres, id) }) &&
			!s.hasEarlier(a)
	}
	return s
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
// others, started airing before it. A prequel made later doesn't count.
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
			if before(b.StartDate, a.StartDate) {
				return true
			}
			reached[b.ID] = true
			todo = append(todo, b)
		}
	}
	return false
}

// before compares only what both dates have: 2023 isn't before 2023-04-01, and an unknown
// date isn't before or after anything.
func before(a, b string) bool {
	n := min(len(a), len(b))
	return a[:n] < b[:n]
}
