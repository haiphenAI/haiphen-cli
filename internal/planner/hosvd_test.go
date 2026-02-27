package planner

import (
	"math"
	"testing"
)

// ============================================================================
// Mode-n unfolding tests
// ============================================================================

func TestModeNUnfold_Mode0(t *testing.T) {
	// 2×2×2 tensor: T[s,a,o]
	// T[0,0,0]=1, T[0,0,1]=2, T[0,1,0]=3, T[0,1,1]=4
	// T[1,0,0]=5, T[1,0,1]=6, T[1,1,0]=7, T[1,1,1]=8
	data := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	mat, rows, cols := modeNUnfold(data, 2, 2, 2, 0)

	if rows != 2 || cols != 4 {
		t.Fatalf("Mode-0 unfolding: got %dx%d, want 2x4", rows, cols)
	}

	// Mode-0: M[s, a*dimO+o]
	// Row 0: [1, 2, 3, 4]  (s=0)
	// Row 1: [5, 6, 7, 8]  (s=1)
	expected := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	for i, v := range mat {
		if math.Abs(v-expected[i]) > 1e-10 {
			t.Errorf("Mode-0 mat[%d] = %v, want %v", i, v, expected[i])
		}
	}
}

func TestModeNUnfold_Mode1(t *testing.T) {
	data := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	mat, rows, cols := modeNUnfold(data, 2, 2, 2, 1)

	if rows != 2 || cols != 4 {
		t.Fatalf("Mode-1 unfolding: got %dx%d, want 2x4", rows, cols)
	}

	// Mode-1: M[a, s*dimO+o]
	// Row 0 (a=0): [T[0,0,0], T[0,0,1], T[1,0,0], T[1,0,1]] = [1, 2, 5, 6]
	// Row 1 (a=1): [T[0,1,0], T[0,1,1], T[1,1,0], T[1,1,1]] = [3, 4, 7, 8]
	expected := []float64{1, 2, 5, 6, 3, 4, 7, 8}
	for i, v := range mat {
		if math.Abs(v-expected[i]) > 1e-10 {
			t.Errorf("Mode-1 mat[%d] = %v, want %v", i, v, expected[i])
		}
	}
}

func TestModeNUnfold_Mode2(t *testing.T) {
	data := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	mat, rows, cols := modeNUnfold(data, 2, 2, 2, 2)

	if rows != 2 || cols != 4 {
		t.Fatalf("Mode-2 unfolding: got %dx%d, want 2x4", rows, cols)
	}

	// Mode-2: M[o, s*dimA+a]
	// Row 0 (o=0): [T[0,0,0], T[0,1,0], T[1,0,0], T[1,1,0]] = [1, 3, 5, 7]
	// Row 1 (o=1): [T[0,0,1], T[0,1,1], T[1,0,1], T[1,1,1]] = [2, 4, 6, 8]
	expected := []float64{1, 3, 5, 7, 2, 4, 6, 8}
	for i, v := range mat {
		if math.Abs(v-expected[i]) > 1e-10 {
			t.Errorf("Mode-2 mat[%d] = %v, want %v", i, v, expected[i])
		}
	}
}

func TestModeNUnfold_RoundTrip(t *testing.T) {
	// Verify: unfold → refold = original for all three modes
	data := []float64{1, 0, 3, 0, 0, 6, 7, 0, 9, 10, 0, 12}
	dimS, dimA, dimO := 2, 3, 2

	for mode := 0; mode < 3; mode++ {
		mat, _, _ := modeNUnfold(data, dimS, dimA, dimO, mode)
		refolded := modeNRefold(mat, dimS, dimA, dimO, mode)

		for i, v := range data {
			if math.Abs(v-refolded[i]) > 1e-10 {
				t.Errorf("Mode-%d round-trip: data[%d] = %v, refolded = %v", mode, i, v, refolded[i])
			}
		}
	}
}

// ============================================================================
// matMulTranspose tests
// ============================================================================

func TestMatMulTranspose(t *testing.T) {
	// 2×3 matrix A = [[1,2,3],[4,5,6]]
	// A·A^T = [[14, 32], [32, 77]]
	A := []float64{1, 2, 3, 4, 5, 6}
	result := matMulTranspose(A, 2, 3)

	expected := []float64{14, 32, 32, 77}
	for i, v := range result {
		if math.Abs(v-expected[i]) > 1e-10 {
			t.Errorf("A·A^T[%d] = %v, want %v", i, v, expected[i])
		}
	}
}

func TestMatMulTranspose_Identity(t *testing.T) {
	// 2×2 identity → I·I^T = I
	A := []float64{1, 0, 0, 1}
	result := matMulTranspose(A, 2, 2)
	for i, v := range result {
		if math.Abs(v-A[i]) > 1e-10 {
			t.Errorf("I·I^T[%d] = %v, want %v", i, v, A[i])
		}
	}
}

// ============================================================================
// HOSVD tests
// ============================================================================

func TestHOSVD_DiagonalDominant(t *testing.T) {
	// 3×3×3 diagonal-dominant tensor: strong signal on diagonal
	dimS, dimA, dimO := 3, 3, 3
	data := make([]float64, dimS*dimA*dimO)
	for i := 0; i < 3; i++ {
		data[i*dimA*dimO+i*dimO+i] = 5.0
	}
	// Add some off-diagonal noise
	data[0*dimA*dimO+1*dimO+2] = 0.5
	data[1*dimA*dimO+2*dimO+0] = 0.3

	tensor := &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: []string{"s0", "s1", "s2"},
		Actions:  []string{"a0", "a1", "a2"},
		Objects:  []string{"o0", "o1", "o2"},
	}

	result, err := hosvd(tensor, [3]int{3, 3, 3})
	if err != nil {
		t.Fatalf("HOSVD failed: %v", err)
	}

	// Full-rank decomposition should explain nearly all variance
	if result.ExplainedVariance < 0.99 {
		t.Errorf("Full-rank explained variance = %.4f, want >= 0.99", result.ExplainedVariance)
	}

	// Check dimensions
	if result.RankS != 3 || result.RankA != 3 || result.RankO != 3 {
		t.Errorf("Ranks = [%d,%d,%d], want [3,3,3]", result.RankS, result.RankA, result.RankO)
	}

	if len(result.US) != 3 {
		t.Errorf("len(US) = %d, want 3", len(result.US))
	}
	if len(result.UA) != 3 {
		t.Errorf("len(UA) = %d, want 3", len(result.UA))
	}
	if len(result.UO) != 3 {
		t.Errorf("len(UO) = %d, want 3", len(result.UO))
	}

	// Check factor matrix shapes
	for i, row := range result.US {
		if len(row) != 3 {
			t.Errorf("US[%d] has %d elements, want 3", i, len(row))
		}
	}

	// Singular values should exist for all modes
	if _, ok := result.SingularValues["services"]; !ok {
		t.Error("Missing singular values for services mode")
	}
	if _, ok := result.SingularValues["actions"]; !ok {
		t.Error("Missing singular values for actions mode")
	}
	if _, ok := result.SingularValues["objects"]; !ok {
		t.Error("Missing singular values for objects mode")
	}
}

func TestHOSVD_Rank1(t *testing.T) {
	// Rank-1 tensor: T = u ⊗ v ⊗ w where u=[1,0], v=[1,0,0], w=[1,0]
	// Only T[0,0,0] = 1.0
	dimS, dimA, dimO := 2, 3, 2
	data := make([]float64, dimS*dimA*dimO)
	data[0] = 1.0

	tensor := &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: []string{"s0", "s1"},
		Actions:  []string{"a0", "a1", "a2"},
		Objects:  []string{"o0", "o1"},
	}

	result, err := hosvd(tensor, [3]int{1, 1, 1})
	if err != nil {
		t.Fatalf("HOSVD failed: %v", err)
	}

	// Rank-1 decomposition of a rank-1 tensor should capture 100%
	if result.ExplainedVariance < 0.99 {
		t.Errorf("Rank-1 explained variance = %.4f, want >= 0.99", result.ExplainedVariance)
	}

	if result.RankS != 1 || result.RankA != 1 || result.RankO != 1 {
		t.Errorf("Ranks = [%d,%d,%d], want [1,1,1]", result.RankS, result.RankA, result.RankO)
	}
}

func TestHOSVD_SparseTensor(t *testing.T) {
	// Typical pipeline output: sparse binary-ish tensor (~5% density)
	dimS, dimA, dimO := 5, 10, 6
	data := make([]float64, dimS*dimA*dimO)

	// Set ~5% of cells
	entries := [][3]int{
		{0, 1, 2}, {0, 3, 4}, {0, 5, 0},
		{1, 0, 1}, {1, 2, 3}, {1, 7, 5},
		{2, 1, 0}, {2, 4, 2}, {2, 9, 4},
		{3, 0, 3}, {3, 6, 1}, {3, 8, 5},
		{4, 2, 0}, {4, 5, 3}, {4, 7, 1},
	}
	for _, e := range entries {
		data[e[0]*dimA*dimO+e[1]*dimO+e[2]] = 1.0
	}

	tensor := &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: []string{"s0", "s1", "s2", "s3", "s4"},
		Actions:  []string{"a0", "a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9"},
		Objects:  []string{"o0", "o1", "o2", "o3", "o4", "o5"},
	}

	// Reduced rank decomposition
	result, err := hosvd(tensor, [3]int{3, 5, 4})
	if err != nil {
		t.Fatalf("HOSVD failed: %v", err)
	}

	// Sparse binary tensors with heavy rank truncation capture less variance.
	// The key property: explained variance should be > 0 and <= 1.
	if result.ExplainedVariance <= 0 || result.ExplainedVariance > 1.01 {
		t.Errorf("Sparse tensor explained variance = %.4f, want 0 < ev <= 1", result.ExplainedVariance)
	}

	t.Logf("Sparse tensor: ranks=[%d,%d,%d], explained=%.4f",
		result.RankS, result.RankA, result.RankO, result.ExplainedVariance)
}

func TestHOSVD_FullRank(t *testing.T) {
	// Full-rank decomposition should explain 100% of variance
	dimS, dimA, dimO := 2, 3, 2
	data := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}

	tensor := &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: []string{"s0", "s1"},
		Actions:  []string{"a0", "a1", "a2"},
		Objects:  []string{"o0", "o1"},
	}

	result, err := hosvd(tensor, [3]int{2, 3, 2})
	if err != nil {
		t.Fatalf("HOSVD failed: %v", err)
	}

	// Full rank should capture 100%
	if math.Abs(result.ExplainedVariance-1.0) > 0.01 {
		t.Errorf("Full-rank explained variance = %.4f, want ~1.0", result.ExplainedVariance)
	}
}

func TestHOSVD_RankClamping(t *testing.T) {
	// Requesting ranks > dims should clamp
	tensor := &Tensor3{
		Data:     []float64{1, 0, 0, 1},
		DimS:     2,
		DimA:     1,
		DimO:     2,
		Services: []string{"s0", "s1"},
		Actions:  []string{"a0"},
		Objects:  []string{"o0", "o1"},
	}

	result, err := hosvd(tensor, [3]int{10, 10, 10})
	if err != nil {
		t.Fatalf("HOSVD failed: %v", err)
	}

	if result.RankS != 2 || result.RankA != 1 || result.RankO != 2 {
		t.Errorf("Clamped ranks = [%d,%d,%d], want [2,1,2]",
			result.RankS, result.RankA, result.RankO)
	}
}

func TestHOSVD_EmptyTensor(t *testing.T) {
	tensor := &Tensor3{}
	_, err := hosvd(tensor, [3]int{1, 1, 1})
	if err == nil {
		t.Error("Expected error for empty tensor")
	}
}

func TestHOSVD_ZeroTensor(t *testing.T) {
	tensor := &Tensor3{
		Data:     make([]float64, 8),
		DimS:     2,
		DimA:     2,
		DimO:     2,
		Services: []string{"s0", "s1"},
		Actions:  []string{"a0", "a1"},
		Objects:  []string{"o0", "o1"},
	}
	_, err := hosvd(tensor, [3]int{1, 1, 1})
	if err == nil {
		t.Error("Expected error for zero tensor")
	}
}

// ============================================================================
// SVD spectra tests
// ============================================================================

func TestSvdSpectra(t *testing.T) {
	dimS, dimA, dimO := 3, 3, 3
	data := make([]float64, dimS*dimA*dimO)
	for i := 0; i < 3; i++ {
		data[i*dimA*dimO+i*dimO+i] = float64(3 - i) // Decreasing diagonal
	}

	tensor := &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: []string{"s0", "s1", "s2"},
		Actions:  []string{"a0", "a1", "a2"},
		Objects:  []string{"o0", "o1", "o2"},
	}

	result, err := svdSpectra(tensor)
	if err != nil {
		t.Fatalf("svdSpectra failed: %v", err)
	}

	for _, mode := range []string{"services", "actions", "objects"} {
		svs, ok := result.SingularValues[mode]
		if !ok {
			t.Errorf("Missing singular values for %s", mode)
			continue
		}
		if len(svs) != 3 {
			t.Errorf("%s: got %d singular values, want 3", mode, len(svs))
			continue
		}
		// Should be in descending order
		for i := 1; i < len(svs); i++ {
			if svs[i] > svs[i-1]+1e-10 {
				t.Errorf("%s: singular values not descending: %v", mode, svs)
				break
			}
		}
		t.Logf("%s singular values: %v", mode, svs)
	}
}

// ============================================================================
// n-mode product tests
// ============================================================================

func TestNModeProduct_Identity(t *testing.T) {
	// Multiplying by identity should return the same tensor
	data := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	dims := [3]int{2, 2, 2}

	// 2×2 identity
	eye := []float64{1, 0, 0, 1}

	for mode := 0; mode < 3; mode++ {
		result, newDims := nModeProduct(data, eye, 2, 2, dims, mode)
		if newDims != dims {
			t.Errorf("Mode-%d identity product changed dims: %v → %v", mode, dims, newDims)
		}
		for i, v := range result {
			if math.Abs(v-data[i]) > 1e-10 {
				t.Errorf("Mode-%d identity product changed data[%d]: %v → %v", mode, i, data[i], v)
			}
		}
	}
}

// ============================================================================
// autoSelectRanks tests
// ============================================================================

func TestAutoSelectRanks(t *testing.T) {
	// Build a tensor with clear rank structure
	dimS, dimA, dimO := 4, 5, 3
	data := make([]float64, dimS*dimA*dimO)
	// Only populate first 2 services heavily
	data[0*dimA*dimO+0*dimO+0] = 5.0
	data[0*dimA*dimO+1*dimO+1] = 4.0
	data[1*dimA*dimO+2*dimO+0] = 3.0
	data[1*dimA*dimO+3*dimO+2] = 2.0
	// Light noise on other services
	data[2*dimA*dimO+0*dimO+0] = 0.1
	data[3*dimA*dimO+4*dimO+1] = 0.1

	tensor := &Tensor3{
		Data:     data,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: []string{"s0", "s1", "s2", "s3"},
		Actions:  []string{"a0", "a1", "a2", "a3", "a4"},
		Objects:  []string{"o0", "o1", "o2"},
	}

	ranks := autoSelectRanks(tensor)
	t.Logf("Auto-selected ranks: %v", ranks)

	// Ranks should be <= dimensions
	if ranks[0] > dimS || ranks[1] > dimA || ranks[2] > dimO {
		t.Errorf("Ranks %v exceed dims [%d,%d,%d]", ranks, dimS, dimA, dimO)
	}
	// Should be at least 1
	for i, r := range ranks {
		if r < 1 {
			t.Errorf("Rank[%d] = %d, want >= 1", i, r)
		}
	}
}

// ============================================================================
// Integration: HOSVD with pipeline tensor
// ============================================================================

func TestHOSVD_PipelineTensor(t *testing.T) {
	// Build a tensor that looks like pipeline output
	triples := &TripleSet{
		Triples: []Triple{
			{Service: "auth", Action: "validate", Input: "token", Output: "session"},
			{Service: "auth", Action: "generate", Input: "credentials", Output: "token"},
			{Service: "api", Action: "process", Input: "request", Output: "response"},
			{Service: "api", Action: "validate", Input: "input", Output: "result"},
			{Service: "db", Action: "store", Input: "data", Output: "record"},
			{Service: "db", Action: "query", Input: "filter", Output: "data"},
		},
	}
	triples.computeDimensions()
	tensor := BuildTensor(triples)

	// Full rank decomposition
	result, err := hosvd(tensor, [3]int{tensor.DimS, tensor.DimA, tensor.DimO})
	if err != nil {
		t.Fatalf("Pipeline tensor HOSVD failed: %v", err)
	}

	if result.ExplainedVariance < 0.99 {
		t.Errorf("Full-rank pipeline explained variance = %.4f, want >= 0.99",
			result.ExplainedVariance)
	}

	// Reduced rank
	result2, err := hosvd(tensor, [3]int{2, 3, 3})
	if err != nil {
		t.Fatalf("Reduced rank HOSVD failed: %v", err)
	}

	t.Logf("Pipeline tensor: %dx%dx%d, full=%.4f, reduced=%.4f",
		tensor.DimS, tensor.DimA, tensor.DimO,
		result.ExplainedVariance, result2.ExplainedVariance)
}

// ============================================================================
// Helper: flatToNested and flatCoreTo3D
// ============================================================================

func TestFlatToNested(t *testing.T) {
	// 2×3 factor matrix: [[1,2,3],[4,5,6]]
	// rows=2 (rank), cols=3 (dim)
	// Expected: result[0]=[1,4], result[1]=[2,5], result[2]=[3,6]
	flat := []float64{1, 2, 3, 4, 5, 6}
	result := flatToNested(flat, 2, 3)

	if len(result) != 3 {
		t.Fatalf("len = %d, want 3", len(result))
	}
	if len(result[0]) != 2 {
		t.Fatalf("inner len = %d, want 2", len(result[0]))
	}

	expected := [][]float64{{1, 4}, {2, 5}, {3, 6}}
	for i := range result {
		for j := range result[i] {
			if math.Abs(result[i][j]-expected[i][j]) > 1e-10 {
				t.Errorf("result[%d][%d] = %v, want %v", i, j, result[i][j], expected[i][j])
			}
		}
	}
}

func TestFlatCoreTo3D(t *testing.T) {
	data := []float64{1, 2, 3, 4, 5, 6, 7, 8}
	result := flatCoreTo3D(data, 2, 2, 2)

	if len(result) != 2 {
		t.Fatalf("dim0 = %d, want 2", len(result))
	}
	if len(result[0]) != 2 {
		t.Fatalf("dim1 = %d, want 2", len(result[0]))
	}
	if len(result[0][0]) != 2 {
		t.Fatalf("dim2 = %d, want 2", len(result[0][0]))
	}

	// G[0][0][0]=1, G[0][0][1]=2, G[0][1][0]=3, G[0][1][1]=4
	// G[1][0][0]=5, G[1][0][1]=6, G[1][1][0]=7, G[1][1][1]=8
	idx := 0
	for s := 0; s < 2; s++ {
		for a := 0; a < 2; a++ {
			for o := 0; o < 2; o++ {
				if math.Abs(result[s][a][o]-data[idx]) > 1e-10 {
					t.Errorf("G[%d][%d][%d] = %v, want %v", s, a, o, result[s][a][o], data[idx])
				}
				idx++
			}
		}
	}
}
