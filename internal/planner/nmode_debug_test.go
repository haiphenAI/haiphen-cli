package planner

import (
	"fmt"
	"math"
	"testing"
)

func TestNModeProductFull(t *testing.T) {
	// 2×3×2 tensor
	data := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	dims := [3]int{2, 3, 2}
	
	totalNorm := 0.0
	for _, v := range data {
		totalNorm += v*v
	}
	
	// Get factor matrices for all 3 modes
	factors := make([][]float64, 3)
	ranks := [3]int{2, 3, 2}
	factorDims := [3]int{dims[0], dims[1], dims[2]}
	
	for mode := 0; mode < 3; mode++ {
		mat, rows, cols := modeNUnfold(data, dims[0], dims[1], dims[2], mode)
		cov := matMulTranspose(mat, rows, cols)
		_, evecs := symmetricEigen(cov, rows, rows)

		// Re-orthogonalize (same as hosvd does)
		gramSchmidt(evecs)

		U := make([]float64, ranks[mode]*factorDims[mode])
		for i := 0; i < ranks[mode]; i++ {
			for j := 0; j < factorDims[mode]; j++ {
				U[i*factorDims[mode]+j] = evecs[i][j]
			}
		}
		factors[mode] = U
	}
	
	// Apply sequentially
	coreData := make([]float64, len(data))
	copy(coreData, data)
	coreDims := dims
	
	for mode := 0; mode < 3; mode++ {
		U := factors[mode]
		k := ranks[mode]
		d := factorDims[mode]
		prevNorm := 0.0
		for _, v := range coreData {
			prevNorm += v*v
		}
		coreData, coreDims = nModeProduct(coreData, U, k, d, coreDims, mode)
		coreNorm := 0.0
		for _, v := range coreData {
			coreNorm += v*v
		}
		fmt.Printf("After mode-%d: dims=%v, ||prev||^2=%.4f, ||core||^2=%.4f, ratio=%.6f\n",
			mode, coreDims, prevNorm, coreNorm, coreNorm/prevNorm)
	}
	
	coreNormSq := 0.0
	for _, v := range coreData {
		coreNormSq += v*v
	}
	fmt.Printf("Explained variance: %.6f (want 1.0)\n", coreNormSq/totalNorm)
	
	if math.Abs(coreNormSq/totalNorm - 1.0) > 0.01 {
		t.Errorf("Full-rank explained variance = %.4f, want ~1.0", coreNormSq/totalNorm)
	}
}
