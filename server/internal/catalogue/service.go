package catalogue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/Adve1s/mal-assistant/server/internal/mal"
)

const (
	refreshInterval = 24 * time.Hour
	idleDelay       = 10 * time.Minute // Longest time between checks for work when there is none.

	// After failures in a row, waits double from the first to the second value.
	firstRefreshRetry, maxRefreshRetry   = 1 * time.Minute, 1 * time.Hour
	firstRelationsWait, maxRelationsWait = 30 * time.Second, 10 * time.Minute

	maxDataAge = 3 * 24 * time.Hour // For Health.
	maxFailing = 6 * time.Hour      // For Health.
)

// MAL is the part of mal.Client that this package needs. It spaces out the requests.
type MAL interface {
	CataloguePage(ctx context.Context, offset int) (anime []mal.Anime, last bool, err error)
	Relations(ctx context.Context, animeID int) ([]mal.Relation, error)
	FailingFor() time.Duration
}

// Service holds the catalogue and runs the jobs that update it.
type Service struct {
	log     *slog.Logger
	mal     MAL
	store   *store
	current atomic.Pointer[Snapshot]
	use     func(*Snapshot)

	// Used only by Run, so they need no lock.
	nextRefresh      time.Time
	refreshFailures  int // Since the last finished refresh.
	relationFailures int // In a row.
}

// Open reads the catalogue from the database file, which it creates if needed. It calls use with
// the catalogue, which can still be empty, before it returns. Run calls it again after each refresh.
func Open(ctx context.Context, log *slog.Logger, client MAL, path string, use func(*Snapshot)) (*Service, error) {
	store, err := openStore(ctx, path)
	if err != nil {
		return nil, err
	}
	s := &Service{log: log, mal: client, store: store, use: use}
	if err := s.load(ctx); err != nil {
		store.db.Close()
		return nil, fmt.Errorf("load catalogue: %w", err)
	}
	if at := s.Current().RefreshedAt; !at.IsZero() {
		s.nextRefresh = at.Add(refreshInterval)
	}
	return s, nil
}

// Close closes the database. Call it after Run has returned.
func (s *Service) Close() error { return s.store.db.Close() }

// Current returns the latest catalogue.
func (s *Service) Current() *Snapshot { return s.current.Load() }

// Health returns why the data is or will soon be out of date, or nil.
func (s *Service) Health() error {
	refreshedAt := s.Current().RefreshedAt
	if refreshedAt.IsZero() {
		return errors.New("the catalogue has never been loaded")
	}
	if age := time.Since(refreshedAt); age > maxDataAge {
		return fmt.Errorf("the catalogue is %d hours old", int(age.Hours()))
	}
	if failing := s.mal.FailingFor(); failing >= maxFailing {
		return fmt.Errorf("calls to MAL failed for %d hours", int(failing.Hours()))
	}
	return nil
}

// Run keeps the catalogue up to date until ctx is cancelled. All progress is in the
// database, so it goes on where the last run stopped.
func (s *Service) Run(ctx context.Context) {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(s.step(ctx)):
		}
	}
}

// step makes at most one successful request to MAL and returns how long to wait before
// the next step. A failing refresh doesn't hold up the relations.
func (s *Service) step(ctx context.Context) time.Duration {
	if !time.Now().Before(s.nextRefresh) {
		err := s.refreshPage(ctx)
		if err == nil {
			return 0
		}
		if ctx.Err() != nil {
			return 0
		}
		wait := backoff(firstRefreshRetry, maxRefreshRetry, s.refreshFailures)
		if unavailable, ok := errors.AsType[*mal.UnavailableError](err); ok {
			wait = max(wait, unavailable.RetryAfter)
		}
		s.refreshFailures++
		s.nextRefresh = time.Now().Add(wait)
		s.log.Warn("catalogue refresh failed", "error", err, "next_try_seconds", wait.Seconds())
	}

	found, err := s.fetchRelations(ctx)
	switch {
	case ctx.Err() != nil:
		return 0
	case err != nil:
		wait := backoff(firstRelationsWait, maxRelationsWait, s.relationFailures)
		if unavailable, ok := errors.AsType[*mal.UnavailableError](err); ok {
			wait = max(wait, unavailable.RetryAfter)
		}
		s.relationFailures++
		s.log.Warn("fetching relations failed", "error", err, "next_try_seconds", wait.Seconds())
		return wait
	case !found:
		return min(idleDelay, max(time.Until(s.nextRefresh), 0))
	}
	s.relationFailures = 0
	return 0
}

// refreshPage fetches the next page of the catalogue. After the last one it puts the
// new catalogue into use.
func (s *Service) refreshPage(ctx context.Context) error {
	offset, err := s.store.nextOffset(ctx, time.Now())
	if err != nil {
		return err
	}
	anime, last, err := s.mal.CataloguePage(ctx, offset)
	if err != nil {
		return err
	}
	now := time.Now()
	if err := s.store.stagePage(ctx, now, offset, anime); err != nil {
		return err
	}
	if !last && len(anime) > 0 { // An empty page also ends it, in case MAL's paging breaks.
		return nil
	}
	if err := s.store.finishRefresh(ctx, now); err != nil {
		return err
	}
	if err := s.load(ctx); err != nil {
		return err
	}
	s.nextRefresh = now.Add(refreshInterval)
	s.refreshFailures = 0 // Not after each page, or a refresh rejected at the end would restart every minute.
	s.log.Info("catalogue refreshed", "anime", len(s.Current().Anime))
	return nil
}

// fetchRelations fetches the relations of one anime. It returns false when none are due.
func (s *Service) fetchRelations(ctx context.Context) (found bool, err error) {
	animeID, found, err := s.store.nextRelations(ctx, time.Now())
	if err != nil || !found {
		return false, err
	}
	relations, err := s.mal.Relations(ctx, animeID)
	if err == nil {
		return true, s.store.saveRelations(ctx, time.Now(), animeID, relations)
	}
	if ctx.Err() != nil {
		return true, err
	}
	if unavailable, ok := errors.AsType[*mal.UnavailableError](err); ok && unavailable.NotSent {
		return true, err // Says nothing about this anime.
	}
	// Go on with others, so that one odd anime can't hold up the rest.
	if err := s.store.relationsFailed(ctx, time.Now(), animeID); err != nil {
		return true, err
	}
	if errors.Is(err, mal.ErrAnimeNotFound) {
		return true, nil // MAL works. A later refresh removes the anime.
	}
	return true, err
}

func (s *Service) load(ctx context.Context) error {
	snapshot, err := s.store.load(ctx)
	if err != nil {
		return err
	}
	s.use(snapshot)
	s.current.Store(snapshot)
	return nil
}

// backoff doubles first once per earlier failure, up to longest.
func backoff(first, longest time.Duration, failures int) time.Duration {
	for range failures {
		if first >= longest {
			break
		}
		first *= 2
	}
	return min(first, longest)
}
