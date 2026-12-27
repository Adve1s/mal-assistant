package recommend

import (
	"slices"

	"github.com/Adve1s/mal-assistant/server/internal/catalogue"
)

// Filters narrow the picks. The zero value lets everything through.
type Filters struct {
	Genres      []int // Any of these. Empty means all.
	Length      Length
	Popularity  Popularity
	HidePlanned bool // Hides the whole franchise of a planned anime.
}

// Length is a choice of the length filter.
type Length string

const (
	AnyLength Length = ""
	Movie     Length = "movie"
	Short     Length = "short" // Up to 14 episodes.
	Long      Length = "long"  // 15 or more.
)

const maxShort = 14

// Popularity is a choice of the popularity filter.
type Popularity string

const (
	AnyPopularity Popularity = ""
	WellKnown     Popularity = "well_known"
	LesserKnown   Popularity = "lesser_known"
	HiddenGems    Popularity = "hidden_gems"
)

// The last places in MAL's popularity ranking.
const (
	lastWellKnown   = 500
	lastLesserKnown = 2000
)

// Valid says whether f has only the choices above.
func (f Filters) Valid() bool {
	return slices.Contains([]Length{AnyLength, Movie, Short, Long}, f.Length) &&
		slices.Contains([]Popularity{AnyPopularity, WellKnown, LesserKnown, HiddenGems}, f.Popularity)
}

func (f Filters) match(a *catalogue.Anime) bool {
	if len(f.Genres) > 0 && !slices.ContainsFunc(a.Genres, func(id int) bool { return slices.Contains(f.Genres, id) }) {
		return false
	}
	return f.Length.match(a) && f.Popularity.match(a)
}

func (l Length) match(a *catalogue.Anime) bool {
	isMovie := a.Type == "movie"
	switch l {
	case Movie:
		return isMovie
	case Short:
		return !isMovie && a.Episodes > 0 && a.Episodes <= maxShort // 0 is unknown.
	case Long:
		return !isMovie && a.Episodes > maxShort
	}
	return true
}

func (p Popularity) match(a *catalogue.Anime) bool {
	switch p {
	case WellKnown:
		return a.Popularity <= lastWellKnown
	case LesserKnown:
		return a.Popularity > lastWellKnown && a.Popularity <= lastLesserKnown
	case HiddenGems:
		return a.Popularity > lastLesserKnown
	}
	return true
}
