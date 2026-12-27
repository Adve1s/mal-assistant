package catalogue

import (
	"testing"
	"time"
)

// aired returns an anime that may be recommended.
func aired(id int, startDate string, relations ...Relation) *Anime {
	return &Anime{ID: id, StartDate: startDate, Type: "tv", Status: "finished_airing", Rating: "r", RelationsKnown: true, Relations: relations}
}

func TestRecommendable(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(a *Anime)
		want   bool
	}{
		{"nothing special", func(a *Anime) {}, true},
		{"airing", func(a *Anime) { a.Status = "currently_airing" }, true},
		{"not aired", func(a *Anime) { a.Status = "not_yet_aired" }, false},
		{"TV special", func(a *Anime) { a.Type = "tv_special" }, true},
		{"music", func(a *Anime) { a.Type = "music" }, false},
		{"rx", func(a *Anime) { a.Rating = "rx" }, false},
		{"Ecchi", func(a *Anime) { a.Genres = []int{1, 9} }, true},
		{"Hentai", func(a *Anime) { a.Genres = []int{1, 12} }, false},
		{"Erotica", func(a *Anime) { a.Genres = []int{49} }, false},
		{"relations not fetched", func(a *Anime) { a.RelationsKnown = false }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := aired(1, "2013-04-07")
			test.change(a)
			NewSnapshot(time.Time{}, []*Anime{a}, nil)
			if a.Recommendable != test.want {
				t.Errorf("got %v, want %v", a.Recommendable, test.want)
			}
		})
	}
}

func TestEarlierInFranchise(t *testing.T) {
	const date = "2013-04-07" // Of the anime in question, which has ID 1.
	for _, test := range []struct {
		name      string
		relations []Relation // Of anime 1.
		others    []*Anime
		want      bool // Whether anime 1 is recommendable.
	}{
		{"earlier prequel", []Relation{{2, "prequel"}}, []*Anime{aired(2, "2012")}, false},
		{"earlier parent story", []Relation{{2, "parent_story"}}, []*Anime{aired(2, "2013-03")}, false},
		{"earlier full story", []Relation{{2, "full_story"}}, []*Anime{aired(2, "2013-04-06")}, false},
		{"prequel made later", []Relation{{2, "prequel"}}, []*Anime{aired(2, "2014-12-09")}, true},
		{"prequel on the same day", []Relation{{2, "prequel"}}, []*Anime{aired(2, date)}, true},
		{"prequel in an unknown month", []Relation{{2, "prequel"}}, []*Anime{aired(2, "2013")}, true},
		{"prequel without a date", []Relation{{2, "prequel"}}, []*Anime{aired(2, "")}, true},
		{"earlier behind one made later", []Relation{{2, "prequel"}}, []*Anime{aired(2, "2014", Relation{3, "parent_story"}), aired(3, "2010")}, false},
		{"circle", []Relation{{2, "prequel"}}, []*Anime{aired(2, "2014", Relation{1, "prequel"})}, true},
		{"sequel", []Relation{{2, "sequel"}}, []*Anime{aired(2, "2010")}, true},
		{"side story", []Relation{{2, "side_story"}}, []*Anime{aired(2, "2010")}, true},
		{"other version", []Relation{{2, "alternative_version"}}, []*Anime{aired(2, "2010")}, true},
		{"spin-off", []Relation{{2, "spin_off"}}, []*Anime{aired(2, "2010")}, true},
		{"prequel missing from the catalogue", []Relation{{2, "prequel"}}, nil, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := aired(1, date, test.relations...)
			NewSnapshot(time.Time{}, append(test.others, a), nil)
			if a.Recommendable != test.want {
				t.Errorf("got %v, want %v", a.Recommendable, test.want)
			}
		})
	}
}

func TestPreviews(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(series, preview *Anime)
		want   bool // Whether the series is recommendable.
	}{
		{"preview", func(series, preview *Anime) {}, true},
		{"90 days before", func(series, preview *Anime) { preview.StartDate = "2014-10-12" }, true},
		{"91 days before", func(series, preview *Anime) { preview.StartDate = "2014-10-11" }, false},
		{"unknown day", func(series, preview *Anime) { preview.StartDate = "2014-12" }, false},
		{"series on an unknown day", func(series, preview *Anime) { series.StartDate = "2015-01" }, false},
		{"two episodes", func(series, preview *Anime) { preview.Episodes = 2 }, false},
		{"unknown number of episodes", func(series, preview *Anime) { preview.Episodes = 0 }, false},
		{"movie", func(series, preview *Anime) { preview.Type = "movie" }, false},
		{"half as popular", func(series, preview *Anime) { preview.ListUsers = 500 }, false},
		{"before a single episode", func(series, preview *Anime) { series.Episodes = 1 }, false},
		{"old promo video", func(series, preview *Anime) { preview.Type, preview.StartDate = "pv", "2010" }, true},
		{"old music video", func(series, preview *Anime) { preview.Type, preview.StartDate = "music", "2010" }, true},
		{"old commercial", func(series, preview *Anime) { preview.Type, preview.StartDate = "cm", "2010" }, true},
		{"old one of unknown type", func(series, preview *Anime) { preview.Type, preview.StartDate = "unknown", "2010" }, false},
		{"series of unknown length", func(series, preview *Anime) { series.Episodes = 0 }, true},
		{"of a sequel", func(series, preview *Anime) { preview.Relations = []Relation{{3, "prequel"}} }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			series, preview := aired(1, "2015-01-10", Relation{2, "prequel"}), aired(2, "2014-11-09")
			series.Episodes, series.ListUsers = 22, 1000
			preview.Type, preview.Episodes, preview.ListUsers = "special", 1, 499
			test.change(series, preview)
			NewSnapshot(time.Time{}, []*Anime{series, preview, aired(3, "2012-01-01")}, nil)
			if series.Recommendable != test.want {
				t.Errorf("got %v, want %v", series.Recommendable, test.want)
			}
		})
	}
}

func TestFranchise(t *testing.T) {
	for relation, want := range map[string]bool{
		"sequel": true, "prequel": true, "side_story": true, "parent_story": true, "summary": true, "full_story": true, "alternative_version": true,
		"spin_off": false, "character": false, "alternative_setting": false, "other": false,
	} {
		t.Run(relation, func(t *testing.T) {
			// Only 2 has the links, and 4 is behind it.
			anime := []*Anime{aired(1, ""), aired(4, "", Relation{2, "sequel"}), aired(2, "", Relation{1, relation}, Relation{99, "sequel"}), aired(3, "")}
			NewSnapshot(time.Time{}, anime, nil)
			if got := anime[0].Franchise == anime[1].Franchise; got != want {
				t.Errorf("same franchise: got %v, want %v", got, want)
			}
			if anime[1].Franchise != 4 && !want || anime[2].Franchise != anime[1].Franchise || anime[3].Franchise != 3 {
				t.Errorf("got franchises %d, %d, %d and %d", anime[0].Franchise, anime[1].Franchise, anime[2].Franchise, anime[3].Franchise)
			}
		})
	}
}

func TestSequels(t *testing.T) {
	// with returns another anime with these properties.
	with := func(id int, kind string, episodes int, relations ...Relation) *Anime {
		a := aired(id, "2015", relations...)
		a.Type, a.Episodes = kind, episodes
		return a
	}
	popular := func(a *Anime) *Anime { a.ListUsers = 1000; return a }
	explicit := with(2, "ova", 2)
	explicit.Rating = "rx"
	announced := with(2, "tv", 0)
	announced.Status, announced.RelationsKnown = "not_yet_aired", false
	toTwo := []Relation{{2, "sequel"}}

	for _, test := range []struct {
		name      string
		relations []Relation // Of anime 1.
		others    []*Anime
		want      Sequels
	}{
		{"none", nil, nil, Sequels{}},
		{"season", toTwo, []*Anime{with(2, "tv", 13)}, Sequels{Count: 1, Episodes: 13}},
		{"movie", toTwo, []*Anime{with(2, "movie", 0)}, Sequels{Count: 1, Movies: 1, Episodes: 1}},
		{"movie in episodes", toTwo, []*Anime{with(2, "movie", 4)}, Sequels{Count: 1, Movies: 1, Episodes: 4}},
		{"announced season", toTwo, []*Anime{announced}, Sequels{Count: 1, UnknownSeasons: 1, Minimum: true}},
		{"announced without a type", toTwo, []*Anime{with(2, "unknown", 0)}, Sequels{Count: 1, UnknownSeasons: 1, Minimum: true}},
		{"music video", toTwo, []*Anime{with(2, "music", 1)}, Sequels{}},
		{"unknown OVA", toTwo, []*Anime{with(2, "ova", 0)}, Sequels{Count: 1, Episodes: 1, Minimum: true}},
		{"sequel of the sequel", toTwo, []*Anime{with(2, "tv", 13, Relation{3, "sequel"}), with(3, "movie", 1)}, Sequels{Count: 2, Movies: 1, Episodes: 14}},
		{"reached twice", []Relation{{2, "sequel"}, {3, "sequel"}}, []*Anime{with(2, "tv", 12, Relation{4, "sequel"}), with(3, "tv", 12, Relation{4, "sequel"}), with(4, "tv", 12)},
			Sequels{Count: 3, Episodes: 36}},
		{"less popular version of a sequel", []Relation{{2, "sequel"}, {3, "sequel"}}, []*Anime{with(2, "tv", 7), popular(with(3, "movie", 1, Relation{2, "alternative_version"}))},
			Sequels{Count: 1, Movies: 1, Episodes: 1}},
		{"sequel of a version that doesn't count", []Relation{{2, "sequel"}, {3, "sequel"}},
			[]*Anime{with(2, "tv", 7, Relation{4, "sequel"}), popular(with(3, "movie", 1, Relation{2, "alternative_version"})), with(4, "tv", 11)},
			Sequels{Count: 2, Movies: 1, Episodes: 12}},
		{"also another version of the pick", []Relation{{2, "sequel"}, {2, "alternative_version"}}, []*Anime{with(2, "tv", 26)}, Sequels{Count: 1, Episodes: 26}},
		{"popular recap of a sequel", []Relation{{2, "sequel"}, {3, "sequel"}}, []*Anime{with(2, "tv", 12, Relation{3, "summary"}), popular(with(3, "movie", 1))},
			Sequels{Count: 1, Episodes: 12}},
		{"recap linked from its side", []Relation{{2, "sequel"}, {3, "sequel"}}, []*Anime{with(2, "tv", 12), with(3, "movie", 1, Relation{2, "full_story"})},
			Sequels{Count: 1, Episodes: 12}},
		{"behind a music video", toTwo, []*Anime{with(2, "music", 1, Relation{3, "sequel"}), with(3, "tv", 12)}, Sequels{Count: 1, Episodes: 12}},
		{"only linked from the other side", nil, []*Anime{with(2, "tv", 13, Relation{1, "prequel"})}, Sequels{Count: 1, Episodes: 13}},
		{"linked from both sides", toTwo, []*Anime{with(2, "tv", 13, Relation{1, "prequel"})}, Sequels{Count: 1, Episodes: 13}},
		{"circle", toTwo, []*Anime{with(2, "tv", 13, Relation{1, "sequel"})}, Sequels{Count: 1, Episodes: 13}},
		{"explicit", toTwo, []*Anime{explicit}, Sequels{}},
		{"side story", []Relation{{2, "side_story"}}, []*Anime{with(2, "ova", 2)}, Sequels{}},
		{"missing from the catalogue", toTwo, nil, Sequels{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := aired(1, "2013-04-07", test.relations...)
			NewSnapshot(time.Time{}, append(test.others, a), nil)
			if a.Sequels != test.want {
				t.Errorf("got %+v, want %+v", a.Sequels, test.want)
			}
		})
	}
}
