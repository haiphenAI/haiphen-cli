package planner

import (
	"fmt"
	"math"
	"testing"
)

func TestMode1EigenOrthogonality(t *testing.T) {
	data := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	dimS, dimA, dimO := 2, 3, 2
	
	// After mode-0 product, data changes. First let's check mode-1 on the original data.
	mat, rows, cols := modeNUnfold(data, dimS, dimA, dimO, 1)
	fmt.Printf("Mode-1 unfolding: %d×%d\n", rows, cols)
	fmt.Printf("Mode-1 matrix:\n")
	for i := 0; i < rows; i++ {
		for j := 0; j < cols; j++ {
			fmt.Printf("%.1f ", mat[i*cols+j])
		}
		fmt.Printf("\n")
	}
	
	cov := matMulTranspose(mat, rows, cols)
	fmt.Printf("Mode-1 cov: %v\n", cov)
	
	evals, evecs := symmetricEigen(cov, rows, rows)
	fmt.Printf("Mode-1 eigenvalues: %v\n", evals)

	// Re-orthogonalize (same as hosvd does) to fix near-zero eigenvectors
	gramSchmidt(evecs)

	// Check all pairwise orthogonality
	for i := 0; i < len(evecs); i++ {
		norm := 0.0
		for _, x := range evecs[i] {
			norm += x*x
		}
		fmt.Printf("  ||v%d||^2 = %.10f\n", i, norm)
	}
	for i := 0; i < len(evecs); i++ {
		for j := i+1; j < len(evecs); j++ {
			dot := 0.0
			for k := range evecs[i] {
				dot += evecs[i][k] * evecs[j][k]
			}
			fmt.Printf("  dot(v%d,v%d) = %.10f\n", i, j, dot)
		}
	}

	// Check if U*U^T = I
	U := make([]float64, rows*rows)
	for i := 0; i < rows; i++ {
		for j := 0; j < rows; j++ {
			U[i*rows+j] = evecs[i][j]
		}
	}
	UUT := make([]float64, rows*rows)
	for i := 0; i < rows; i++ {
		for j := 0; j < rows; j++ {
			sum := 0.0
			for k := 0; k < rows; k++ {
				sum += U[i*rows+k] * U[j*rows+k]
			}
			UUT[i*rows+j] = sum
		}
	}
	fmt.Printf("U*U^T:\n")
	for i := 0; i < rows; i++ {
		for j := 0; j < rows; j++ {
			fmt.Printf("%.6f ", UUT[i*rows+j])
		}
		fmt.Printf("\n")
	}
	
	// Manual mode-1 projection: G = U * M1 (should preserve norm if orthogonal)
	G := make([]float64, rows*cols)
	for i := 0; i < rows; i++ {
		for j := 0; j < cols; j++ {
			sum := 0.0
			for k := 0; k < rows; k++ {
				sum += U[i*rows+k] * mat[k*cols+j]
			}
			G[i*cols+j] = sum
		}
	}
	
	matNorm := 0.0
	for _, v := range mat {
		matNorm += v*v
	}
	gNorm := 0.0
	for _, v := range G {
		gNorm += v*v
	}
	fmt.Printf("||M1||^2 = %.4f, ||G||^2 = %.4f, ratio = %.6f\n", matNorm, gNorm, gNorm/matNorm)
	
	if math.Abs(gNorm/matNorm - 1.0) > 0.01 {
		t.Errorf("Mode-1 projection amplifies: ratio = %.6f", gNorm/matNorm)
	}
}
