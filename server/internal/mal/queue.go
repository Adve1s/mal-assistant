package mal

import (
	"context"
	"net/url"
	"slices"
	"sync"
	"time"
)

type priority int

// Most urgent first. The rest of a list goes ahead of new visitors, so that a list
// already started finishes instead of waiting in line once per page.
const (
	nextPage priority = iota
	visitor
	latePage // Pages after the first few. A huge list mustn't keep other visitors out.
	background
	priorities // The number of priorities.
)

// job is one request to MAL.
type job struct {
	ctx      context.Context // The caller's. Cancelling it also stops a running request.
	priority priority
	path     string // Can contain a username: never log it.
	query    url.Values
	done     chan result // Has room for the result, so Run never waits for a caller that left.
}

type result struct {
	body []byte
	err  error
}

// queue holds the jobs that haven't started. While paused it accepts none.
type queue struct {
	mu       sync.Mutex
	waiting  [priorities][]*job
	paused   bool
	resumeAt time.Time     // Earliest end of the pause.
	added    chan struct{} // Wakes next. Has room for one signal, which is enough.
}

func newQueue() *queue {
	return &queue{added: make(chan struct{}, 1)}
}

func (q *queue) add(j *job) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	if q.paused {
		return q.pausedError()
	}
	ahead := len(q.waiting[nextPage]) + len(q.waiting[visitor])
	if j.priority == visitor && time.Duration(ahead)*visitorSpacing >= maxWait {
		return &BusyError{RetryAfter: maxWait}
	}
	q.waiting[j.priority] = append(q.waiting[j.priority], j)
	select {
	case q.added <- struct{}{}:
	default: // A signal is already waiting.
	}
	return nil
}

// remove takes j out of the queue. It returns false when j has already left it.
func (q *queue) remove(j *job) bool {
	q.mu.Lock()
	defer q.mu.Unlock()

	i := slices.Index(q.waiting[j.priority], j)
	if i < 0 {
		return false
	}
	q.waiting[j.priority] = slices.Delete(q.waiting[j.priority], i, i+1)
	return true
}

// next waits until a job may start and takes it out. The times are when the last
// request and the last background job started. It returns nil when ctx is cancelled.
func (q *queue) next(ctx context.Context, lastStart, lastBackground time.Time) *job {
	for {
		j, wait := q.take(lastStart, lastBackground)
		if j != nil {
			return j
		}
		var ready <-chan time.Time // While nil, its case below never happens.
		if wait > 0 {
			ready = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ready:
		case <-q.added: // Perhaps a visitor, who doesn't wait as long as a background job.
		}
	}
}

// take returns the most urgent job if it may start now, or else how long until it
// may. Both are zero when the queue is empty.
func (q *queue) take(lastStart, lastBackground time.Time) (*job, time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()

	for p, jobs := range q.waiting {
		if len(jobs) == 0 {
			continue
		}
		wait := time.Until(lastStart.Add(visitorSpacing))
		if priority(p) == background {
			// Not counted from the last visitor, or steady visitors would stop all jobs.
			wait = max(wait, time.Until(lastBackground.Add(backgroundSpacing)))
		}
		if wait > 0 {
			return nil, wait
		}
		j := jobs[0]
		jobs[0] = nil // The slice's memory lives on, and j contains a username.
		q.waiting[p] = jobs[1:]
		return j, 0
	}
	return nil, 0
}

// pause fails every waiting job and refuses new ones until resume is called.
func (q *queue) pause(resumeAt time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()

	q.paused, q.resumeAt = true, resumeAt
	err := q.pausedError()
	for p, jobs := range q.waiting {
		for _, j := range jobs {
			j.done <- result{err: err}
		}
		q.waiting[p] = nil
	}
	return err
}

func (q *queue) resume() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.paused = false
}

// pausedError needs q.mu to be held.
func (q *queue) pausedError() error {
	return &UnavailableError{RetryAfter: max(time.Until(q.resumeAt), 0) + resumeMargin}
}
