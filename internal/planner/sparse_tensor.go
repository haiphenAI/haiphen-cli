package planner

// SparseEntry holds one non-zero entry in a sparse 3-mode tensor.
type SparseEntry struct {
	S     int     `json:"s"`     // service index
	A     int     `json:"a"`     // action index
	O     int     `json:"o"`     // object index
	Value float64 `json:"value"` // cell value
}

// SparseTensor3 is a COO-format sparse 3-mode tensor.
// At current pipeline scale (672 cells) this is prep work for future scaling.
// At 10K+ cells it saves memory and enables future GPU backends.
type SparseTensor3 struct {
	Entries  []SparseEntry `json:"entries"`
	DimS     int           `json:"dim_s"`
	DimA     int           `json:"dim_a"`
	DimO     int           `json:"dim_o"`
	Services []string      `json:"services"`
	Actions  []string      `json:"actions"`
	Objects  []string      `json:"objects"`
}

// NewSparseTensor3 converts a dense Tensor3 to COO-format sparse.
func NewSparseTensor3(dense *Tensor3) *SparseTensor3 {
	if dense == nil {
		return nil
	}

	var entries []SparseEntry
	for s := 0; s < dense.DimS; s++ {
		for a := 0; a < dense.DimA; a++ {
			for o := 0; o < dense.DimO; o++ {
				idx := s*dense.DimA*dense.DimO + a*dense.DimO + o
				if idx < len(dense.Data) && dense.Data[idx] != 0 {
					entries = append(entries, SparseEntry{
						S: s, A: a, O: o,
						Value: dense.Data[idx],
					})
				}
			}
		}
	}

	return &SparseTensor3{
		Entries:  entries,
		DimS:     dense.DimS,
		DimA:     dense.DimA,
		DimO:     dense.DimO,
		Services: dense.Services,
		Actions:  dense.Actions,
		Objects:  dense.Objects,
	}
}

// ToDense converts back to a dense Tensor3.
func (s *SparseTensor3) ToDense() *Tensor3 {
	if s == nil {
		return nil
	}

	data := make([]float64, s.DimS*s.DimA*s.DimO)
	for _, e := range s.Entries {
		idx := e.S*s.DimA*s.DimO + e.A*s.DimO + e.O
		if idx < len(data) {
			data[idx] = e.Value
		}
	}

	return &Tensor3{
		Data:     data,
		DimS:     s.DimS,
		DimA:     s.DimA,
		DimO:     s.DimO,
		Services: s.Services,
		Actions:  s.Actions,
		Objects:  s.Objects,
	}
}

// NonZeros returns the number of non-zero entries.
func (s *SparseTensor3) NonZeros() int {
	if s == nil {
		return 0
	}
	return len(s.Entries)
}

// Density returns the fraction of non-zero entries.
func (s *SparseTensor3) Density() float64 {
	if s == nil {
		return 0
	}
	total := s.DimS * s.DimA * s.DimO
	if total == 0 {
		return 0
	}
	return float64(len(s.Entries)) / float64(total)
}
