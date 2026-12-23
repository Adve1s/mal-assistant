package mal

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
)

// CataloguePageSize is the most anime MAL returns per request.
const CataloguePageSize = 500

// Anime is one catalogue entry. The tags are MAL's own field names. MAL leaves out
// fields it has no value for, so any of them except ID and Title can be empty.
type Anime struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	MainPicture struct {
		Medium string `json:"medium"`
		Large  string `json:"large"`
	} `json:"main_picture"`
	AlternativeTitles struct {
		English  string   `json:"en"`
		Japanese string   `json:"ja"`
		Synonyms []string `json:"synonyms"`
	} `json:"alternative_titles"`
	StartDate  string  `json:"start_date"` // 2013-04-07, 2013-04 or 2013
	Mean       float64 `json:"mean"`       // 0 when MAL shows no score.
	Popularity int     `json:"popularity"` // 1 is the most popular.
	ListUsers  int     `json:"num_list_users"`
	Type       string  `json:"media_type"`
	Status     string  `json:"status"`
	Episodes   int     `json:"num_episodes"` // 0 when unknown.
	Source     string  `json:"source"`
	Rating     string  `json:"rating"`
	Genres     []Named `json:"genres"`
	Studios    []Named `json:"studios"`
}

// Named is a genre or a studio.
type Named struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Relation is a link from one anime to another.
type Relation struct {
	AnimeID int
	Type    string // sequel, prequel, side_story and so on
}

// CataloguePage returns up to CataloguePageSize anime, most popular first, as a
// background request. The next page starts CataloguePageSize later, even when this one
// is shorter.
func (c *Client) CataloguePage(ctx context.Context, offset int) (anime []Anime, last bool, err error) {
	body, err := c.get(ctx, background, "/anime/ranking", url.Values{
		"ranking_type": {"bypopularity"},
		"limit":        {strconv.Itoa(CataloguePageSize)},
		"offset":       {strconv.Itoa(offset)},
		"nsfw":         {"true"}, // Without it, entries marked gray may be missing.
		"fields": {"alternative_titles,start_date,mean,popularity,num_list_users,media_type," +
			"status,num_episodes,source,rating,genres,studios"},
	})
	if err != nil {
		return nil, false, err
	}
	var answer struct {
		Data   []struct{ Node Anime }
		Paging struct{ Next string }
	}
	if err := json.Unmarshal(body, &answer); err != nil || answer.Data == nil {
		return nil, false, c.unknownFormat("catalogue page")
	}
	for _, d := range answer.Data {
		if d.Node.ID == 0 {
			return nil, false, c.unknownFormat("catalogue page")
		}
		anime = append(anime, d.Node)
	}
	return anime, answer.Paging.Next == "", nil
}

// Relations returns everything linked from an anime, as a background request. The
// error is ErrAnimeNotFound when MAL has no such anime.
func (c *Client) Relations(ctx context.Context, animeID int) ([]Relation, error) {
	body, err := c.get(ctx, background, "/anime/"+strconv.Itoa(animeID), url.Values{
		"fields": {"related_anime"},
	})
	if errors.Is(err, errNotFound) {
		return nil, ErrAnimeNotFound
	}
	if err != nil {
		return nil, err
	}
	var answer struct {
		RelatedAnime []struct {
			Node         struct{ ID int }
			RelationType string `json:"relation_type"`
		} `json:"related_anime"`
	}
	// An anime without relations has an empty list, not a missing one.
	if err := json.Unmarshal(body, &answer); err != nil || answer.RelatedAnime == nil {
		return nil, c.unknownFormat("anime")
	}
	relations := []Relation{}
	for _, r := range answer.RelatedAnime {
		if r.Node.ID == 0 || r.RelationType == "" {
			return nil, c.unknownFormat("anime")
		}
		relations = append(relations, Relation{r.Node.ID, r.RelationType})
	}
	return relations, nil
}

func (c *Client) unknownFormat(what string) error {
	c.log.Warn("MAL sent an unknown format", "what", what)
	return &UnavailableError{RetryAfter: retryAfterFailure}
}
