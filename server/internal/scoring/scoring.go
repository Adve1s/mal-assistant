package scoring

import (
	"cmp"
	"iter"
	"math"
	"slices"
	"sort"

	"github.com/Adve1s/mal-assistant/server/internal/mal"
)

// The product rules behind these are in docs/SPEC.md. The first four must be the same as in
// training/settings.py, and minAdded the same as in training/fixtures.py.
const (
	likedMargin  = 0.25 // Liked: score >= average - likedMargin.
	scoreWeight  = 0.25 // A liked entry counts for 1 + scoreWeight x (score - average) in the linear model.
	otherWeight  = 0.5  // What an entry that isn't liked counts for there.
	linearWeight = 6    // Score = net + linearWeight x linear model.

	minAdded = 0.01 // An anime that adds less than this is no reason.
)

// Result is what the models say about one list.
type Result struct {
	// Scores has a score for each of Model.Candidates, in the same order. No product rule
	// has been applied: anime that are on the list have one too.
	Scores []float64
	// Liked has the MAL IDs of the entries that are liked and known to the models.
	Liked []int

	model    *Model
	evidence []evidence
	total    total
}

// evidence is an entry that counts and that the models know.
type evidence struct {
	animeID int
	row     int
	liked   bool
	// What it counts for in the linear model, and how much it was liked for the net.
	value, preference float64
}

// Reason is a liked anime behind a pick.
type Reason struct {
	AnimeID int
	Adds    float64 // How much the pick's score falls without the anime.
}

// Score runs both models on a list, which must not have the same anime twice.
func (m *Model) Score(entries []mal.ListEntry) *Result {
	r := &Result{
		Scores:   make([]float64, len(m.Candidates)),
		model:    m,
		evidence: m.findEvidence(entries),
		total:    total{sum: make([]float64, len(m.net.gain))},
	}
	linearScores := make([]float64, len(m.linear.scales))
	for _, e := range r.evidence {
		if e.liked {
			r.Liked = append(r.Liked, e.animeID)
		}
		m.linear.add(linearScores, e)
		m.net.add(&r.total, e, 1)
	}

	hidden := make([]float64, len(m.net.gain))
	m.net.hidden(hidden, r.total)
	for c := range r.Scores {
		r.Scores[c] = m.net.output.dot(c, hidden) + m.net.bias[c] + linearWeight*linearScores[m.columnOf[c]]
	}
	return r
}

// Knows says whether the models learn anything from an anime on a list.
func (m *Model) Knows(animeID int) bool {
	_, known := m.rowOf[animeID]
	return known
}

// Reasons returns the liked anime that add at least 0.01 to each pick's score, the one that
// adds most first. Picks are indexes in Scores. Every call runs the net once for each liked
// anime, so ask for all picks at once.
func (r *Result) Reasons(picks []int) [][]Reason {
	if len(picks) == 0 {
		return nil // Filters can match nothing, and the loop below is slow.
	}
	reasons := make([][]Reason, len(picks))
	for e, change := range r.changes() {
		for i, c := range picks {
			if adds := r.model.adds(e, change, c); adds >= minAdded {
				reasons[i] = append(reasons[i], Reason{e.animeID, adds})
			}
		}
	}
	for _, of := range reasons {
		slices.SortStableFunc(of, func(a, b Reason) int { return cmp.Compare(b.Adds, a.Adds) })
	}
	return reasons
}

// WithReason returns those of picks for which Reasons finds any, in the same order. It is much
// faster than Reasons for many picks, because it stops looking at a pick after the first reason.
func (r *Result) WithReason(picks []int) []int {
	found := make([]bool, len(r.Scores))
	open := slices.Clone(picks)
	for e, change := range r.changes() {
		open = slices.DeleteFunc(open, func(c int) bool {
			found[c] = r.model.adds(e, change, c) >= minAdded
			return found[c]
		})
		if len(open) == 0 {
			break
		}
	}
	return slices.DeleteFunc(slices.Clone(picks), func(c int) bool { return !found[c] })
}

// changes goes over the liked entries, with how much each changes the net's hidden values. The
// slice is reused for the next entry.
func (r *Result) changes() iter.Seq2[evidence, []float64] {
	return func(yield func(evidence, []float64) bool) {
		n := &r.model.net
		hidden := make([]float64, len(n.gain))
		n.hidden(hidden, r.total)
		without := total{sum: make([]float64, len(n.gain))}
		change := make([]float64, len(n.gain))
		for _, e := range r.evidence {
			if !e.liked {
				continue
			}
			copy(without.sum, r.total.sum)
			without.entries, without.squares = r.total.entries, r.total.squares
			n.add(&without, e, -1)
			n.hidden(change, without)
			for i := range change {
				change[i] = hidden[i] - change[i]
			}
			if !yield(e, change) {
				return
			}
		}
	}
}

// adds returns how much e adds to the score of candidate c.
func (m *Model) adds(e evidence, change []float64, c int) float64 {
	return m.net.output.dot(c, change) + linearWeight*m.linear.weight(e, m.columnOf[c])
}

func (m *Model) findEvidence(entries []mal.ListEntry) []evidence {
	// Entries that the models don't know count for the average too.
	sum, scored := 0, 0
	for _, e := range entries {
		if e.Score > 0 && e.Status != "plan_to_watch" {
			sum += e.Score
			scored++
		}
	}
	average := float64(sum) / float64(max(scored, 1))

	var found []evidence
	for _, entry := range entries {
		row, known := m.rowOf[entry.AnimeID]
		if !known || entry.Status == "plan_to_watch" {
			continue
		}
		e := evidence{animeID: entry.AnimeID, row: row}
		above := float64(entry.Score) - average
		switch {
		case entry.Score == 0:
			if entry.Status != "completed" && entry.Status != "watching" {
				continue
			}
			e.liked, e.value = true, 1
		case above >= -likedMargin:
			e.liked, e.value = true, 1+scoreWeight*above
		default:
			e.value = otherWeight
		}
		if entry.Score > 0 {
			e.preference = min(max(above, -3), 3) / 2
		}
		found = append(found, e)
	}
	return found
}

// add adds what e counts for to the score of each column.
func (l *linear) add(scores []float64, e evidence) {
	scale := e.value * l.scales[e.row]
	weights := l.weights[e.row*l.kept : (e.row+1)*l.kept]
	columns := l.columns[2*e.row*l.kept : 2*(e.row+1)*l.kept]
	for k := range len(weights) {
		scores[column(columns, k)] += scale * float64(int8(weights[k]))
	}
}

// weight returns what add adds to one column.
func (l *linear) weight(e evidence, wanted int) float64 {
	columns := l.columns[2*e.row*l.kept : 2*(e.row+1)*l.kept]
	k := sort.Search(l.kept, func(k int) bool { return column(columns, k) >= wanted })
	if k == l.kept || column(columns, k) != wanted {
		return 0
	}
	return e.value * l.scales[e.row] * float64(int8(l.weights[e.row*l.kept+k]))
}

func column(columns string, k int) int {
	return int(columns[2*k]) | int(columns[2*k+1])<<8
}

// total is what the net needs to know about a list.
type total struct {
	sum     []float64 // Not yet divided by the length of the list.
	entries int
	squares float64 // Sum of the squared preferences.
}

// add adds an entry to t, or takes it out again when sign is -1.
func (n *net) add(t *total, e evidence, sign int) {
	t.entries += sign
	t.squares += float64(sign) * e.preference * e.preference
	watchedScale := float64(sign) * n.watched.scales[e.row]
	likedScale := float64(sign) * e.preference * n.liked.scales[e.row]
	watched, liked := n.watched.row(e.row), n.liked.row(e.row)
	for i := range t.sum {
		t.sum[i] += watchedScale*float64(int8(watched[i])) + likedScale*float64(int8(liked[i]))
	}
}

// hidden writes the net's hidden values for t to result.
func (n *net) hidden(result []float64, t total) {
	size := float64(len(t.sum))
	var mean, variance float64
	for _, v := range t.sum {
		mean += v
	}
	mean /= size
	for _, v := range t.sum {
		variance += (v - mean) * (v - mean)
	}
	variance /= size

	// Dividing sum by a number divides its mean by it too, and its variance by the square.
	square := max(float64(t.entries)+t.squares, 1e-6)
	factor := 1 / math.Sqrt(square) / math.Sqrt(variance/square+1e-5)
	length := math.Log1p(2*float64(t.entries))/4 - 1
	for i, v := range t.sum {
		x := (v-mean)*factor*n.gain[i] + n.shift[i] + length*n.length[i]
		result[i] = silu(x)
	}
}

// siluTable has silu(-16), silu(-16 + 1/256) and so on up to silu(16).
var siluTable = func() (table [32*256 + 1]float64) {
	for i := range table {
		x := float64(i)/256 - 16
		table[i] = x / (1 + math.Exp(-x))
	}
	return table
}()

// silu returns x / (1 + e^-x), at most 0.000001 off. It draws a straight line between two values
// from the table, because math.Exp would make Reasons almost twice as slow.
func silu(x float64) float64 {
	at := (x + 16) * 256
	if !(at >= 0 && at < 32*256) {
		return x / (1 + math.Exp(-x))
	}
	i := int(at)
	return siluTable[i] + (at-float64(i))*(siluTable[i+1]-siluTable[i])
}

// dot returns the sum of the row's numbers x values.
func (m matrix) dot(row int, values []float64) float64 {
	// Four sums let the processor work on them in parallel, which makes Score about 20% faster.
	var a, b, c, d float64
	numbers := m.row(row)
	for len(numbers) >= 4 && len(values) >= 4 {
		a += float64(int8(numbers[0])) * values[0]
		b += float64(int8(numbers[1])) * values[1]
		c += float64(int8(numbers[2])) * values[2]
		d += float64(int8(numbers[3])) * values[3]
		numbers, values = numbers[4:], values[4:]
	}
	for i := range len(numbers) {
		a += float64(int8(numbers[i])) * values[i]
	}
	return (a + b + c + d) * m.scales[row]
}
