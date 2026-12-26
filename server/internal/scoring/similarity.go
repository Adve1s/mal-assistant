package scoring

import (
	"math"
	"slices"
)

// Similarity returns how similar each of Candidates is to the given anime, on average, from
// -1 to 1: the cosine between their rows of the net's output, after subtracting the average
// row. The same anime twice counts twice. Anime that aren't candidates don't count. Without any that are, it returns nil.
func (m *Model) Similarity(animeIDs []int) []float64 {
	n := &m.net
	// The average cosine to several rows is the product with the average of those rows, each
	// scaled to length 1 first.
	direction := make([]float64, len(n.center))
	count := 0
	for _, id := range animeIDs {
		c, ok := slices.BinarySearch(m.Candidates, id)
		if !ok || n.distance[c] == 0 {
			continue
		}
		count++
		scale := n.output.scales[c]
		for i, v := range []byte(n.output.row(c)) {
			direction[i] += (float64(int8(v))*scale - n.center[i]) / n.distance[c]
		}
	}
	if count == 0 {
		return nil
	}

	var atCenter float64
	for i := range direction {
		direction[i] /= float64(count)
		atCenter += direction[i] * n.center[i]
	}
	similarity := make([]float64, len(m.Candidates))
	for c := range similarity {
		if n.distance[c] > 0 {
			similarity[c] = (n.output.dot(c, direction) - atCenter) / n.distance[c]
		}
	}
	return similarity
}

func (n *net) setCenter() {
	rows := len(n.output.scales)
	n.center = make([]float64, n.output.width)
	n.distance = make([]float64, rows)
	for c, scale := range n.output.scales {
		row := n.output.row(c)
		for i := range n.center {
			n.center[i] += scale * float64(int8(row[i])) / float64(rows)
		}
	}
	for c, scale := range n.output.scales {
		row := n.output.row(c)
		var squares float64
		for i, center := range n.center {
			d := scale*float64(int8(row[i])) - center
			squares += d * d
		}
		n.distance[c] = math.Sqrt(squares)
	}
}
