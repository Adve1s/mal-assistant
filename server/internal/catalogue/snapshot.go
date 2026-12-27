// Package catalogue keeps a copy of MAL's anime and their relations up to date.
package catalogue

import "time"

// Snapshot is the whole catalogue at one moment. Make one with NewSnapshot. Nothing in it
// may be changed, because all requests share it.
type Snapshot struct {
	RefreshedAt time.Time // Zero before the first refresh.
	Anime       []*Anime  // Most popular first.
	ByID        map[int]*Anime
	Genres      map[int]string // Names by ID.
}

// Anime has what recommendations need. Unknown texts are empty.
type Anime struct {
	ID           int
	Title        string
	EnglishTitle string
	Picture      string  // URL
	StartDate    string  // 2013-04-07, 2013-04 or 2013
	Score        float64 // MAL's mean score, 0 when there is none.
	Popularity   int     // 1 is the most popular.
	ListUsers    int
	Type         string // tv, ona, ova, movie, special, tv_special, music and so on
	Status       string // finished_airing, currently_airing or not_yet_aired
	Episodes     int    // 0 when unknown.
	Source       string
	Rating       string // Age rating, such as pg_13.
	Genres       []int
	Studios      []int

	// RelationsKnown is false until the relations have been fetched. Relations is then
	// empty, which must not be read as "has none".
	RelationsKnown bool
	Relations      []Relation

	// NewSnapshot sets these from all of the above.
	Franchise     int  // The same number for every anime of a franchise.
	Recommendable bool // By the product rules that are the same for every visitor.
	Sequels       Sequels
}

// Sequels sums up everything that continues an anime, also what hasn't aired yet.
type Sequels struct {
	Count    int
	Movies   int // How many of them are movies.
	Episodes int // Of all together, as far as known. A movie usually has one.
	// UnknownSeasons is how many series there are whose number of episodes is unknown. Episodes
	// doesn't count them.
	UnknownSeasons int
	// Minimum is true when there are more than Episodes, or can be.
	Minimum bool
}

// Relation is a link to another anime, which can be missing from the snapshot.
type Relation struct {
	AnimeID int
	Type    string // MAL's relation_type, such as sequel or parent_story
}
