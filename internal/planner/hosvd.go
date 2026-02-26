package planner

import (
	"fmt"
	"math"
	"sort"
)

// modeNUnfold unfolds a 3D tensor (stored as flat []float64 with dims S×A×O)
// along mode n (0=services, 1=actions, 2=objects).
// Returns the unfolded matrix (flat row-major), rows, and cols.
//
// Index layout in Data: T[s,a,o] = Data[s*dimA*dimO + a*dimO + o]
//
// Mode-0 (services):   M[s, a*dimO+o]  — rows=dimS, cols=dimA*dimO
// Mode-1 (actions):    M[a, s*dimO+o]  — rows=dimA, cols=dimS*dimO
// Mode-2 (objects):    M[o, s*dimA+a]  — rows=dimO, cols=dimS*dimA
func modeNUnfold(data []float64, dimS, dimA, dimO, mode int) ([]float64, int, int) {
	var rows, cols int
	switch mode {
	case 0:
		rows, cols = dimS, dimA*dimO
	case 1:
		rows, cols = dimA, dimS*dimO
	case 2:
		rows, cols = dimO, dimS*dimA
	default:
		return nil, 0, 0
	}

	mat := make([]float64, rows*cols)

	for s := 0; s < dimS; s++ {
		for a := 0; a < dimA; a++ {
			for o := 0; o < dimO; o++ {
				val := data[s*dimA*dimO+a*dimO+o]
				if val == 0 {
					continue
				}
				var r, c int
				switch mode {
				case 0:
					r = s
					c = a*dimO + o
				case 1:
					r = a
					c = s*dimO + o
				case 2:
					r = o
					c = s*dimA + a
				}
				mat[r*cols+c] = val
			}
		}
	}

	return mat, rows, cols
}

// modeNRefold is the inverse of modeNUnfold — rebuilds the flat 3D tensor
// from a mode-n unfolded matrix.
func modeNRefold(mat []float64, dimS, dimA, dimO, mode int) []float64 {
	data := make([]float64, dimS*dimA*dimO)

	var rows, cols int
	switch mode {
	case 0:
		rows, cols = dimS, dimA*dimO
	case 1:
		rows, cols = dimA, dimS*dimO
	case 2:
		rows, cols = dimO, dimS*dimA
	}

	for r := 0; r < rows; r++ {
		for c := 0; c < cols; c++ {
			val := mat[r*cols+c]
			if val == 0 {
				continue
			}
			var s, a, o int
			switch mode {
			case 0:
				s = r
				a = c / dimO
				o = c % dimO
			case 1:
				a = r
				s = c / dimO
				o = c % dimO
			case 2:
				o = r
				s = c / dimA
				a = c % dimA
			}
			data[s*dimA*dimO+a*dimO+o] = val
		}
	}

	return data
}

// matMulTranspose computes A·A^T for an m×n matrix A (flat row-major).
// Returns an m×m symmetric matrix (flat row-major).
func matMulTranspose(A []float64, m, n int) []float64 {
	result := make([]float64, m*m)
	for i := 0; i < m; i++ {
		for j := i; j < m; j++ {
			dot := 0.0
			for k := 0; k < n; k++ {
				dot += A[i*n+k] * A[j*n+k]
			}
			result[i*m+j] = dot
			result[j*m+i] = dot
		}
	}
	return result
}

// nModeProduct computes the n-mode product of a tensor with a matrix U^T.
// T ×_n U^T where U is r×d (r rows, d=mode dimension).
// The tensor has dimensions dims[0]×dims[1]×dims[2] (S×A×O).
// Returns new data and new dimensions.
//
// The product replaces mode-n dimension d with r, producing a tensor of
// size dims with dims[mode] replaced by r.
func nModeProduct(data []float64, U []float64, uRows, uCols int, dims [3]int, mode int) ([]float64, [3]int) {
	_, dimA, dimO := dims[0], dims[1], dims[2]

	newDims := dims
	newDims[mode] = uRows
	newS, newA, newO := newDims[0], newDims[1], newDims[2]
	result := make([]float64, newS*newA*newO)

	// Direct element-wise computation: for each output cell (s',a',o'),
	// sum over the replaced mode index using U.
	for s := 0; s < newS; s++ {
		for a := 0; a < newA; a++ {
			for o := 0; o < newO; o++ {
				sum := 0.0
				switch mode {
				case 0: // replacing service dim: result[s',a,o] = sum_s U[s',s] * T[s,a,o]
					for k := 0; k < uCols; k++ {
						sum += U[s*uCols+k] * data[k*dimA*dimO+a*dimO+o]
					}
				case 1: // replacing action dim: result[s,a',o] = sum_a U[a',a] * T[s,a,o]
					for k := 0; k < uCols; k++ {
						sum += U[a*uCols+k] * data[s*dimA*dimO+k*dimO+o]
					}
				case 2: // replacing object dim: result[s,a,o'] = sum_o U[o',o] * T[s,a,o]
					for k := 0; k < uCols; k++ {
						sum += U[o*uCols+k] * data[s*dimA*dimO+a*dimO+k]
					}
				}
				result[s*newA*newO+a*newO+o] = sum
			}
		}
	}

	return result, newDims
}

// gramSchmidt orthogonalizes a set of vectors in-place.
// vectors[i] is the i-th vector of length n.
func gramSchmidt(vectors [][]float64) {
	for i := range vectors {
		// Subtract projections onto all previous vectors
		for j := 0; j < i; j++ {
			dot := 0.0
			for k := range vectors[i] {
				dot += vectors[i][k] * vectors[j][k]
			}
			for k := range vectors[i] {
				vectors[i][k] -= dot * vectors[j][k]
			}
		}
		// Normalize
		vecNormalize(vectors[i])
	}
}

// hosvd performs Higher-Order Singular Value Decomposition (Tucker HOSVD)
// on a 3-mode tensor with specified ranks.
//
// Algorithm:
//  1. For each mode n: unfold → M_n, compute M_n·M_n^T, eigendecompose → U_n (top ranks[n] vectors)
//  2. Re-orthogonalize via Gram-Schmidt (power iteration + deflation can lose orthogonality for near-zero eigenvalues)
//  3. Core tensor G = T ×_0 U_s^T ×_1 U_a^T ×_2 U_o^T
//  4. Explained variance = ‖G‖²_F / ‖T‖²_F
func hosvd(tensor *Tensor3, ranks [3]int) (*TuckerResult, error) {
	if tensor == nil || len(tensor.Data) == 0 {
		return nil, fmt.Errorf("empty tensor")
	}

	dimS, dimA, dimO := tensor.DimS, tensor.DimA, tensor.DimO

	// Clamp ranks to actual dimensions
	if ranks[0] > dimS {
		ranks[0] = dimS
	}
	if ranks[1] > dimA {
		ranks[1] = dimA
	}
	if ranks[2] > dimO {
		ranks[2] = dimO
	}
	if ranks[0] < 1 {
		ranks[0] = 1
	}
	if ranks[1] < 1 {
		ranks[1] = 1
	}
	if ranks[2] < 1 {
		ranks[2] = 1
	}

	// Compute total Frobenius norm squared
	totalNormSq := 0.0
	for _, v := range tensor.Data {
		totalNormSq += v * v
	}
	if totalNormSq == 0 {
		return nil, fmt.Errorf("zero tensor")
	}

	// Step 1: Eigendecompose each mode's covariance matrix
	factorMatrices := make([][]float64, 3)  // flat row-major: ranks[n] × dim[n]
	factorDims := [3]int{dimS, dimA, dimO}
	singularValues := make(map[string][]float64)
	modeNames := []string{"services", "actions", "objects"}

	for mode := 0; mode < 3; mode++ {
		mat, rows, cols := modeNUnfold(tensor.Data, dimS, dimA, dimO, mode)
		_ = cols

		// Compute M·M^T (rows × rows symmetric matrix)
		cov := matMulTranspose(mat, rows, cols)

		// Eigendecompose: top ranks[mode] eigenvalues/vectors
		k := ranks[mode]
		eigenvalues, eigenvectors := symmetricEigen(cov, rows, k)

		// Determine numerical rank: count eigenvalues above threshold.
		// Near-zero eigenvalues produce unreliable eigenvectors.
		const eigenThreshold = 1e-8
		numRank := 0
		for _, ev := range eigenvalues {
			if math.Abs(ev) > eigenThreshold {
				numRank++
			}
		}
		if numRank < k {
			k = numRank
			ranks[mode] = k
			if k < 1 {
				k = 1
				ranks[mode] = 1
			}
		}

		// Re-orthogonalize the retained eigenvectors
		retained := eigenvectors[:k]
		gramSchmidt(retained)

		// Store singular values (sqrt of eigenvalues of M·M^T = singular values of M)
		svs := make([]float64, k)
		for i := 0; i < k; i++ {
			if i < len(eigenvalues) && eigenvalues[i] > 0 {
				svs[i] = math.Sqrt(eigenvalues[i])
			}
		}
		singularValues[modeNames[mode]] = svs

		// Build factor matrix U: k × dim[mode] (each row is an eigenvector)
		U := make([]float64, k*rows)
		for i := 0; i < k; i++ {
			if i < len(retained) {
				for j := 0; j < rows; j++ {
					U[i*rows+j] = retained[i][j]
				}
			}
		}
		factorMatrices[mode] = U
	}

	// Step 2: Compute core tensor G = T ×_0 U_s^T ×_1 U_a^T ×_2 U_o^T
	coreData := make([]float64, len(tensor.Data))
	copy(coreData, tensor.Data)
	coreDims := [3]int{dimS, dimA, dimO}

	for mode := 0; mode < 3; mode++ {
		U := factorMatrices[mode]
		k := ranks[mode]
		d := factorDims[mode]
		coreData, coreDims = nModeProduct(coreData, U, k, d, coreDims, mode)
	}

	// Step 3: Compute explained variance
	coreNormSq := 0.0
	for _, v := range coreData {
		coreNormSq += v * v
	}
	explainedVar := coreNormSq / totalNormSq

	// Convert factor matrices to [][]float64 format expected by TuckerResult
	US := flatToNested(factorMatrices[0], ranks[0], dimS)
	UA := flatToNested(factorMatrices[1], ranks[1], dimA)
	UO := flatToNested(factorMatrices[2], ranks[2], dimO)

	// Convert core tensor to [][][]float64
	G := flatCoreTo3D(coreData, ranks[0], ranks[1], ranks[2])

	return &TuckerResult{
		RankS:             ranks[0],
		RankA:             ranks[1],
		RankO:             ranks[2],
		US:                US,
		UA:                UA,
		UO:                UO,
		G:                 G,
		ExplainedVariance: explainedVar,
		SingularValues:    singularValues,
	}, nil
}

// svdSpectra computes singular value spectra per mode without full decomposition.
// For each mode: unfold → M_n, compute M_n·M_n^T, eigendecompose → singular values.
func svdSpectra(tensor *Tensor3) (*SpectrumResult, error) {
	if tensor == nil || len(tensor.Data) == 0 {
		return nil, fmt.Errorf("empty tensor")
	}

	dimS, dimA, dimO := tensor.DimS, tensor.DimA, tensor.DimO
	singularValues := make(map[string][]float64)
	modeNames := []string{"services", "actions", "objects"}

	for mode := 0; mode < 3; mode++ {
		mat, rows, cols := modeNUnfold(tensor.Data, dimS, dimA, dimO, mode)
		_ = cols

		cov := matMulTranspose(mat, rows, cols)
		eigenvalues, _ := symmetricEigen(cov, rows, rows)

		svs := make([]float64, len(eigenvalues))
		for i, ev := range eigenvalues {
			if ev > 0 {
				svs[i] = math.Sqrt(ev)
			}
		}
		singularValues[modeNames[mode]] = svs
	}

	return &SpectrumResult{SingularValues: singularValues}, nil
}

// autoSelectRanks determines ranks from singular value spectra using
// the same logic as selectRankForMode (elbow detection + variance floor).
func autoSelectRanks(tensor *Tensor3) [3]int {
	spectrum, err := svdSpectra(tensor)
	if err != nil {
		return [3]int{tensor.DimS, tensor.DimA, tensor.DimO}
	}

	modeNames := []string{"services", "actions", "objects"}
	dims := [3]int{tensor.DimS, tensor.DimA, tensor.DimO}
	ranks := [3]int{}

	for i, name := range modeNames {
		svs := spectrum.SingularValues[name]
		if len(svs) == 0 {
			ranks[i] = dims[i]
			continue
		}
		rank, _ := selectRankForMode(svs)
		if rank < 1 {
			rank = 1
		}
		if rank > dims[i] {
			rank = dims[i]
		}
		ranks[i] = rank
	}

	return ranks
}

// flatToNested converts a flat row-major factor matrix (rows × cols)
// to [][]float64 where outer index = dim (columns), inner = rank (rows).
// TuckerResult.US[service_idx] = loading vector of length rankS.
func flatToNested(flat []float64, rows, cols int) [][]float64 {
	// Factor matrix U is rows×cols where rows=rank, cols=dim
	// TuckerResult expects US[dim_idx] = []float64{rank values}
	// i.e. US[s][r] = U[r, s]
	result := make([][]float64, cols)
	for c := 0; c < cols; c++ {
		row := make([]float64, rows)
		for r := 0; r < rows; r++ {
			row[r] = flat[r*cols+c]
		}
		result[c] = row
	}
	return result
}

// flatCoreTo3D converts a flat core tensor to [rankS][rankA][rankO].
func flatCoreTo3D(data []float64, rS, rA, rO int) [][][]float64 {
	g := make([][][]float64, rS)
	for s := 0; s < rS; s++ {
		g[s] = make([][]float64, rA)
		for a := 0; a < rA; a++ {
			g[s][a] = make([]float64, rO)
			for o := 0; o < rO; o++ {
				idx := s*rA*rO + a*rO + o
				if idx < len(data) {
					g[s][a][o] = data[idx]
				}
			}
		}
	}
	return g
}

// frobeniusNormSq computes the squared Frobenius norm of a flat tensor.
func frobeniusNormSq(data []float64) float64 {
	sum := 0.0
	for _, v := range data {
		sum += v * v
	}
	return sum
}

// round4 rounds to 4 decimal places (already defined in spec_builder.go,
// but we declare it here to avoid circular dependency if used standalone).
// Note: we reuse the existing round4 from spec_builder.go at package level.

// sortedFloat64 returns a sorted copy (descending) of the input slice.
func sortedFloat64Desc(vals []float64) []float64 {
	sorted := make([]float64, len(vals))
	copy(sorted, vals)
	sort.Float64s(sorted)
	// Reverse to descending
	for i, j := 0, len(sorted)-1; i < j; i, j = i+1, j-1 {
		sorted[i], sorted[j] = sorted[j], sorted[i]
	}
	return sorted
}
