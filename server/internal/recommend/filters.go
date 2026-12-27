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

// Length is a choice of the length filter. All but Movie count the episodes of an anime and its
// sequels together.
type Length string

const (
	AnyLength Length = ""
	Movie     Length = "movie"
	Short     Length = "short"     // Up to 14 episodes.
	Medium    Length = "medium"    // 15 to 30.
	Long      Length = "long"      // 31 to 60.
	VeryLong  Length = "very_long" // 61 or more.
)

// The most episodes for each length.
const (
	maxShort  = 14
	maxMedium = 30
	maxLong   = 60
)

// usualSeason is how many episodes a sequel counts as while nobody knows its number.
const usualSeason = 12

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
	return slices.Contains([]Length{AnyLength, Movie, Short, Medium, Long, VeryLong}, f.Length) &&
		slices.Contains([]Popularity{AnyPopularity, WellKnown, LesserKnown, HiddenGems}, f.Popularity)
}

func (f Filters) match(a *catalogue.Anime) bool {
	if len(f.Genres) > 0 && !slices.ContainsFunc(a.Genres, func(id int) bool { return slices.Contains(f.Genres, id) }) {
		return false
	}
	return f.Length.match(a) && f.Popularity.match(a)
}

func (l Length) match(a *catalogue.Anime) bool {
	if l == AnyLength {
		return true
	}
	if a.Type == "movie" {
		return l == Movie
	}
	if a.Episodes == 0 { // Unknown.
		return false
	}
	total := a.Episodes + a.Sequels.Episodes + usualSeason*a.Sequels.UnknownSeasons
	switch l {
	case Short:
		return total <= maxShort
	case Medium:
		return total > maxShort && total <= maxMedium
	case Long:
		return total > maxMedium && total <= maxLong
	case VeryLong:
		return total > maxLong
	}
	return false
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
