package planner

import (
	"math"
	"testing"
)

func TestSparseTensor3_RoundTrip(t *testing.T) {
	dense := &Tensor3{
		Data:     []float64{1, 0, 0, 0.5, 0, 0, 0, 0.8},
		DimS:     2,
		DimA:     2,
		DimO:     2,
		Services: []string{"svc_a", "svc_b"},
		Actions:  []string{"fetch", "store"},
		Objects:  []string{"data", "report"},
	}

	sparse := NewSparseTensor3(dense)
	if sparse.NonZeros() != 3 {
		t.Errorf("expected 3 non-zeros, got %d", sparse.NonZeros())
	}

	roundTripped := sparse.ToDense()
	for i := range dense.Data {
		if math.Abs(roundTripped.Data[i]-dense.Data[i]) > 1e-10 {
			t.Errorf("data[%d]: got %.4f, want %.4f", i, roundTripped.Data[i], dense.Data[i])
		}
	}
}

func TestSparseTensor3_Density(t *testing.T) {
	dense := &Tensor3{
		Data: []float64{1, 0, 0, 1}, // 2 of 4 non-zero
		DimS: 2, DimA: 1, DimO: 2,
	}
	sparse := NewSparseTensor3(dense)
	d := sparse.Density()
	if math.Abs(d-0.5) > 1e-10 {
		t.Errorf("density = %.4f, want 0.5", d)
	}
}

func TestSparseTensor3_Nil(t *testing.T) {
	sparse := NewSparseTensor3(nil)
	if sparse != nil {
		t.Error("expected nil from nil input")
	}
}

func TestSparseTensor3_AllZeros(t *testing.T) {
	dense := &Tensor3{
		Data: []float64{0, 0, 0, 0},
		DimS: 2, DimA: 1, DimO: 2,
	}
	sparse := NewSparseTensor3(dense)
	if sparse.NonZeros() != 0 {
		t.Errorf("expected 0 non-zeros for all-zero tensor, got %d", sparse.NonZeros())
	}
	if sparse.Density() != 0 {
		t.Errorf("expected 0 density for all-zero tensor, got %.4f", sparse.Density())
	}
}

func TestSparseTensor3_NilToDense(t *testing.T) {
	var s *SparseTensor3
	if s.ToDense() != nil {
		t.Error("nil sparse should produce nil dense")
	}
}
