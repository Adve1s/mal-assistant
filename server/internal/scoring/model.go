// Package scoring predicts how much a visitor would like each anime, and says which anime on
// their list are behind a prediction.
package scoring

import (
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

// The files stay strings because Go keeps those in the binary: the system loads the parts that
// are read and can drop them again when memory is short. As slices they would take 38 MB of heap.
//
// training/model.py and training/net.py write them and describe their formats.
var (
	//go:embed model.bin
	linearFile string
	//go:embed net.bin
	netFile string
)

// Model holds the linear model and the neural net. Any number of requests can use it at once.
type Model struct {
	// Candidates has the MAL IDs of the anime that get a score, ascending. Don't change it.
	Candidates []int

	rowOf    map[int]int // MAL ID of every anime the models know to its row in linear, watched and liked.
	columnOf []int       // Column in linear of each candidate.
	linear   linear
	net      net
}

// linear has a row for each anime on a list, with its largest weights only.
type linear struct {
	kept    int // Weights in each row.
	scales  []float64
	columns string // uint16, ascending in each row.
	weights string // int8, to be multiplied by the row's scale.
}

// net is described in the docstring of Net in training/net.py.
type net struct {
	gain, shift, length []float64 // One for each hidden value.
	bias                []float64 // One for each candidate.
	watched, liked      matrix    // A row for each anime on a list.
	output              matrix    // A row for each candidate.

	// For Similarity: the average row of output, and how far each row is from it.
	center, distance []float64
}

// matrix has rows of 8-bit numbers, to be multiplied by the row's scale.
type matrix struct {
	width  int
	scales []float64
	values string
}

func (m matrix) row(i int) string {
	return m.values[i*m.width : (i+1)*m.width]
}

// Load reads the models in the binary. Call it once and share the result.
func Load() (*Model, error) {
	return load(linearFile, netFile)
}

func load(linearFile, netFile string) (*Model, error) {
	f := file{rest: linearFile}
	f.magic("MODEL\x00\x00\x01")
	known, kept := f.uint32(), f.uint32()
	ids := f.int32s(known)
	m := &Model{linear: linear{
		kept:    kept,
		scales:  f.floats(known),
		columns: f.take(2 * known * kept),
		weights: f.take(known * kept),
	}}
	if err := f.end(); err != nil {
		return nil, fmt.Errorf("read model.bin: %w", err)
	}

	f = file{rest: netFile}
	f.magic("NEURAL\x00\x01")
	netKnown, candidates, hidden := f.uint32(), f.uint32(), f.uint32()
	netIDs := f.int32s(netKnown)
	m.Candidates = f.int32s(candidates)
	m.net = net{
		gain:    f.floats(hidden),
		shift:   f.floats(hidden),
		length:  f.floats(hidden),
		bias:    f.floats(candidates),
		watched: f.matrix(netKnown, hidden),
		liked:   f.matrix(netKnown, hidden),
		output:  f.matrix(candidates, hidden),
	}
	if err := f.end(); err != nil {
		return nil, fmt.Errorf("read net.bin: %w", err)
	}

	if !slices.Equal(ids, netIDs) {
		return nil, errors.New("model.bin and net.bin are for different anime: they must come from the same training")
	}
	m.rowOf = make(map[int]int, known)
	for row, id := range ids {
		m.rowOf[id] = row
	}
	for _, id := range m.Candidates {
		column, ok := m.rowOf[id]
		if !ok {
			return nil, fmt.Errorf("net.bin has candidate %d, which model.bin doesn't know", id)
		}
		m.columnOf = append(m.columnOf, column)
	}
	m.net.setCenter()
	return m, nil
}

// file reads a little-endian file from start to end. After a failure it only returns
// empty values, so checking end is enough.
type file struct {
	rest string
	err  error
}

func (f *file) take(size int) string {
	if f.err == nil && size > len(f.rest) {
		f.err = errors.New("the file is too short")
	}
	if f.err != nil {
		return ""
	}
	taken := f.rest[:size]
	f.rest = f.rest[size:]
	return taken
}

func (f *file) magic(want string) {
	if f.take(len(want)) != want && f.err == nil {
		f.err = errors.New("unknown file format")
	}
}

func (f *file) uint32() int {
	data := f.take(4)
	if f.err != nil {
		return 0
	}
	return int(binary.LittleEndian.Uint32([]byte(data)))
}

func (f *file) int32s(n int) []int {
	data := []byte(f.take(4 * n))
	values := make([]int, len(data)/4)
	for i := range values {
		values[i] = int(int32(binary.LittleEndian.Uint32(data[4*i:])))
	}
	return values
}

// floats reads 32-bit numbers. Go calculates with 64 bits as fast, and the results are more exact.
func (f *file) floats(n int) []float64 {
	data := []byte(f.take(4 * n))
	values := make([]float64, len(data)/4)
	for i := range values {
		values[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:])))
	}
	return values
}

func (f *file) matrix(rows, width int) matrix {
	return matrix{width: width, scales: f.floats(rows), values: f.take(rows * width)}
}

func (f *file) end() error {
	if f.err == nil && f.rest != "" {
		return errors.New("the file is too long")
	}
	return f.err
}
