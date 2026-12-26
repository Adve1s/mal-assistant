package catalogue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/mal"

	_ "modernc.org/sqlite" // Registers the "sqlite" driver.
)

// Everything here can be fetched again from MAL. Times are Unix seconds.
//
// staged_pages holds the pages of an unfinished refresh, so that it can go on after a
// restart without touching the previous catalogue.
//
// relation_fetches has a row for each anime whose relations were asked for. fetched_at
// is the last success. failed_at is set when the latest try failed.
const schema = `
CREATE TABLE IF NOT EXISTS anime (
	id             INTEGER PRIMARY KEY,
	title          TEXT NOT NULL,
	english_title  TEXT NOT NULL,
	japanese_title TEXT NOT NULL,
	synonyms       TEXT NOT NULL, -- JSON: ["name"]
	picture        TEXT NOT NULL,
	start_date     TEXT NOT NULL,
	score          REAL NOT NULL, -- 0 when there is none
	popularity     INTEGER NOT NULL,
	list_users     INTEGER NOT NULL,
	type           TEXT NOT NULL,
	status         TEXT NOT NULL,
	episodes       INTEGER NOT NULL,
	source         TEXT NOT NULL,
	rating         TEXT NOT NULL,
	genres         TEXT NOT NULL, -- JSON: [{"id":1,"name":"Action"}]
	studios        TEXT NOT NULL, -- JSON, like genres
	seen_at        INTEGER NOT NULL -- the last refresh that included it
);
CREATE TABLE IF NOT EXISTS staged_pages (
	page_offset INTEGER PRIMARY KEY,
	fetched_at  INTEGER NOT NULL,
	anime       TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS relations (
	anime_id   INTEGER NOT NULL,
	related_id INTEGER NOT NULL,
	type       TEXT NOT NULL,
	PRIMARY KEY (anime_id, related_id, type)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS relation_fetches (
	anime_id   INTEGER PRIMARY KEY,
	fetched_at INTEGER,
	failed_at  INTEGER
);`

const (
	// keepMissing is how long an anime stays after MAL stops listing it. One can be
	// missed by accident, when it changes places in the ranking between two pages.
	keepMissing = 7 * 24 * time.Hour

	// maxStagedAge is when an unfinished refresh starts over instead of going on.
	maxStagedAge = 24 * time.Hour

	unfinishedMaxAge = 7 * 24 * time.Hour // Relations of anime that are airing or upcoming.

	// Relations of all others. Each anime has its own fixed age in this range, chosen by
	// its ID. The first load fetches them all within 2 days, and with one age for all
	// they would come due together every time.
	finishedMinAge = 60 * 24 * time.Hour
	finishedMaxAge = 120 * 24 * time.Hour
	// retryRelations is the wait after a failure. It is at least the time between two
	// refreshes: retried more often, one anime that always fails could look like MAL
	// failing when nothing else is due.
	retryRelations = refreshInterval
)

// errShrunk protects the catalogue from a MAL answer that ends too early.
var errShrunk = errors.New("the refreshed catalogue is much smaller than the previous one")

type store struct {
	db *sql.DB
}

func openStore(ctx context.Context, path string) (*store, error) {
	// As a URL, because the driver would read a "?" in a plain path as its options.
	dsn := url.URL{Scheme: "file", Opaque: (&url.URL{Path: path}).EscapedPath(),
		RawQuery: "_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000&_txlock=immediate"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // Only one job runs at a time, and SQLite has one writer anyway.
	if _, err := db.ExecContext(ctx, schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	return &store{db}, nil
}

// inTx runs change in a transaction and undoes all of it when it fails.
func (s *store) inTx(ctx context.Context, change func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // Does nothing after Commit.
	if err := change(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// refreshedAt returns when the last refresh finished, or the zero time.
func (s *store) refreshedAt(ctx context.Context) (time.Time, error) {
	return lastSeen(ctx, s.db)
}

// lastSeen is refreshedAt for either the database or a transaction.
func lastSeen(ctx context.Context, db interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) (time.Time, error) {
	var at sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT max(seen_at) FROM anime`).Scan(&at)
	if err != nil || !at.Valid {
		return time.Time{}, err
	}
	return time.Unix(at.Int64, 0), nil
}

// nextOffset returns where the refresh goes on. It drops staged pages that are too old.
func (s *store) nextOffset(ctx context.Context, now time.Time) (int, error) {
	var last, started sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT max(page_offset), min(fetched_at) FROM staged_pages`).Scan(&last, &started)
	if err != nil || !last.Valid {
		return 0, err
	}
	if now.Sub(time.Unix(started.Int64, 0)) > maxStagedAge {
		_, err := s.db.ExecContext(ctx, `DELETE FROM staged_pages`)
		return 0, err
	}
	return int(last.Int64) + mal.CataloguePageSize, nil
}

func (s *store) stagePage(ctx context.Context, now time.Time, offset int, anime []mal.Anime) error {
	page, err := json.Marshal(anime)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO staged_pages VALUES (?, ?, ?)`, offset, now.Unix(), string(page))
	return err
}

// finishRefresh replaces the catalogue with the staged pages. When the result can't be
// right, it returns errShrunk, keeps the catalogue and drops the pages.
func (s *store) finishRefresh(ctx context.Context, now time.Time) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		previous, err := lastSeen(ctx, tx)
		if err != nil {
			return err
		}
		var before int
		// Those kept by keepMissing would make every later refresh look smaller.
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM anime WHERE seen_at = ?`, previous.Unix()).Scan(&before)
		if err != nil {
			return err
		}
		if err := mergeStaged(ctx, tx, now); err != nil {
			return err
		}
		var after int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM anime WHERE seen_at = ?`, now.Unix()).Scan(&after); err != nil {
			return err
		}
		if after == 0 || after < before*9/10 {
			return errShrunk
		}
		// Never those missing for the first time, however long ago the previous refresh was.
		oldest := now.Add(-keepMissing)
		if previous.Before(oldest) {
			oldest = previous
		}
		_, err = tx.ExecContext(ctx, `
			DELETE FROM anime WHERE seen_at < ?;
			DELETE FROM relations WHERE anime_id NOT IN (SELECT id FROM anime);
			DELETE FROM relation_fetches WHERE anime_id NOT IN (SELECT id FROM anime);
			DELETE FROM staged_pages;`, oldest.Unix())
		return err
	})
	if errors.Is(err, errShrunk) {
		if _, dropErr := s.db.ExecContext(ctx, `DELETE FROM staged_pages`); dropErr != nil {
			return dropErr
		}
	}
	return err
}

// mergeStaged adds or updates every anime in the staged pages.
func mergeStaged(ctx context.Context, tx *sql.Tx, now time.Time) error {
	insert, err := tx.PrepareContext(ctx, `INSERT OR REPLACE INTO anime
		(id, title, english_title, japanese_title, synonyms, picture, start_date, score, popularity,
		 list_users, type, status, episodes, source, rating, genres, studios, seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer insert.Close()

	rows, err := tx.QueryContext(ctx, `SELECT anime FROM staged_pages ORDER BY page_offset`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var page []byte
		if err := rows.Scan(&page); err != nil {
			return err
		}
		var anime []mal.Anime
		if err := json.Unmarshal(page, &anime); err != nil {
			return err
		}
		for _, a := range anime {
			picture := a.MainPicture.Large
			if picture == "" {
				picture = a.MainPicture.Medium
			}
			_, err := insert.ExecContext(ctx, a.ID, a.Title, a.AlternativeTitles.English, a.AlternativeTitles.Japanese,
				toJSON(a.AlternativeTitles.Synonyms), picture, a.StartDate, a.Mean, a.Popularity,
				a.ListUsers, a.Type, a.Status, a.Episodes, a.Source, a.Rating, toJSON(a.Genres), toJSON(a.Studios), now.Unix())
			if err != nil {
				return err
			}
		}
	}
	return rows.Err()
}

// toJSON returns "[]" for an empty list.
func toJSON[T any](list []T) string {
	if len(list) == 0 {
		return "[]"
	}
	b, err := json.Marshal(list)
	if err != nil {
		panic(err) // Impossible for strings and mal.Named.
	}
	return string(b)
}

// nextRelations returns the anime whose relations should be fetched next. It returns
// false when none are due.
func (s *store) nextRelations(ctx context.Context, now time.Time) (animeID int, found bool, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT id FROM anime LEFT JOIN relation_fetches ON anime_id = id
		WHERE type IN ('tv', 'ona', 'ova', 'movie', 'special', 'tv_special') AND score > 0
			AND (failed_at IS NULL OR failed_at <= ?)
			AND (fetched_at IS NULL OR fetched_at <= iif(status = 'finished_airing', ? - id % ? * 86400, ?))
		ORDER BY fetched_at IS NOT NULL, status = 'finished_airing' AND fetched_at IS NOT NULL, popularity
		LIMIT 1`,
		now.Add(-retryRelations).Unix(), now.Add(-finishedMinAge).Unix(), int((finishedMaxAge-finishedMinAge)/(24*time.Hour))+1,
		now.Add(-unfinishedMaxAge).Unix(),
	).Scan(&animeID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return animeID, err == nil, err
}

func (s *store) saveRelations(ctx context.Context, now time.Time, animeID int, relations []mal.Relation) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM relations WHERE anime_id = ?`, animeID); err != nil {
			return err
		}
		for _, r := range relations {
			_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO relations VALUES (?, ?, ?)`, animeID, r.AnimeID, r.Type)
			if err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO relation_fetches VALUES (?, ?, NULL)`, animeID, now.Unix())
		return err
	})
}

// relationsFailed puts the anime off for a while and keeps its previous relations.
func (s *store) relationsFailed(ctx context.Context, now time.Time, animeID int) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO relation_fetches VALUES (?, NULL, ?)
		ON CONFLICT (anime_id) DO UPDATE SET failed_at = excluded.failed_at`, animeID, now.Unix())
	return err
}

// load reads the whole catalogue into memory.
func (s *store) load(ctx context.Context) (*Snapshot, error) {
	refreshedAt, err := s.refreshedAt(ctx)
	if err != nil {
		return nil, err
	}
	var anime []*Anime
	byID := map[int]*Anime{}
	genreNames := map[int]string{}

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, title, english_title, picture, start_date, score, popularity, list_users,
			type, status, episodes, source, rating, genres, studios, fetched_at IS NOT NULL
		FROM anime LEFT JOIN relation_fetches ON anime_id = id
		ORDER BY popularity, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		a := &Anime{}
		var genres, studios []byte
		err := rows.Scan(&a.ID, &a.Title, &a.EnglishTitle, &a.Picture, &a.StartDate, &a.Score, &a.Popularity, &a.ListUsers,
			&a.Type, &a.Status, &a.Episodes, &a.Source, &a.Rating, &genres, &studios, &a.RelationsKnown)
		if err != nil {
			return nil, err
		}
		var genreList, studioList []mal.Named
		if err := errors.Join(json.Unmarshal(genres, &genreList), json.Unmarshal(studios, &studioList)); err != nil {
			return nil, fmt.Errorf("anime %d: %w", a.ID, err)
		}
		for _, g := range genreList {
			a.Genres = append(a.Genres, g.ID)
			genreNames[g.ID] = g.Name
		}
		for _, studio := range studioList {
			a.Studios = append(a.Studios, studio.ID)
		}
		anime = append(anime, a)
		byID[a.ID] = a
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // Now, because the next query needs the only connection.

	related, err := s.db.QueryContext(ctx, `SELECT anime_id, related_id, type FROM relations`)
	if err != nil {
		return nil, err
	}
	defer related.Close()
	for related.Next() {
		var animeID int
		var r Relation
		if err := related.Scan(&animeID, &r.AnimeID, &r.Type); err != nil {
			return nil, err
		}
		if a := byID[animeID]; a != nil {
			a.Relations = append(a.Relations, r)
		}
	}
	if err := related.Err(); err != nil {
		return nil, err
	}
	return NewSnapshot(refreshedAt, anime, genreNames), nil
}
