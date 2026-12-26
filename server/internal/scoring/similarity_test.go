package scoring

import (
	"math"
	"testing"
)

func TestSimilarity(t *testing.T) {
	// Rows (4, 0), (0, 4), (0, 0) and (0, 0). The first is stored as (2, 0) with a scale of 2.
	m := &Model{Candidates: []int{10, 20, 30, 40}}
	m.net.output = matrix{width: 2, scales: []float64{2, 1, 1, 1}, values: string([]byte{2, 0, 0, 4, 0, 0, 0, 0})}
	m.net.setCenter()

	// The center is (1, 1), so the rows are (3, -1), (-1, 3), (-1, -1) and (-1, -1).
	for _, test := range []struct {
		name string
		ids  []int
		want []float64
	}{
		{"one", []int{10}, []float64{1, -0.6, -2 / math.Sqrt(20), -2 / math.Sqrt(20)}},
		{"average of two", []int{10, 20}, []float64{0.2, 0.2, -2 / math.Sqrt(20), -2 / math.Sqrt(20)}},
		{"an unknown one doesn't count", []int{99, 10}, []float64{1, -0.6, -2 / math.Sqrt(20), -2 / math.Sqrt(20)}},
		{"only unknown", []int{99}, nil},
		{"none", nil, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := m.Similarity(test.ids)
			if len(got) != len(test.want) {
				t.Fatalf("got %v, want %v", got, test.want)
			}
			for i := range got {
				if math.Abs(got[i]-test.want[i]) > 1e-9 {
					t.Errorf("got %v, want %v", got, test.want)
					break
				}
			}
		})
	}
}
