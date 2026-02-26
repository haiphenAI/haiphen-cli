package planner

import (
	"math"
)

// QualityReport captures 5 signal-quality metrics for the pipeline.
type QualityReport struct {
	ReconstructionError float64            `json:"reconstruction_error"`  // ||T - T̂||_F / ||T||_F
	VerbSilhouette      float64            `json:"verb_silhouette"`       // cluster quality [-1, 1]
	ObjectSilhouette    float64            `json:"object_silhouette"`     // cluster quality [-1, 1]
	EigenGapRatios      map[string]float64 `json:"eigen_gap_ratios"`      // per mode: λ_k / λ_{k+1}
	TripleDiversity     float64            `json:"triple_diversity"`      // Shannon entropy of actions, normalized
	EffectiveRank       float64            `json:"effective_rank"`        // (Σ σᵢ)² / Σ σᵢ²
	TensorDensity       float64            `json:"tensor_density"`        // fraction of nonzero cells
}

// ComputeQualityMetrics computes all 5 quality metrics for the pipeline.
// tucker may be nil (reconstruction error will be 0).
// basis may be nil (silhouette scores will be 0).
// spectra may be nil (eigen gap ratios will be empty).
func ComputeQualityMetrics(
	tensor *Tensor3,
	tucker *TuckerResult,
	triples *TripleSet,
	basis *DiscoveredBasis,
	verbEmb VerbEmbedding,
	objSim ObjectSimilarity,
	spectra *SpectrumResult,
) *QualityReport {
	report := &QualityReport{
		EigenGapRatios: make(map[string]float64),
	}

	if tensor == nil {
		return report
	}

	// 1. Reconstruction error
	if tucker != nil {
		reconstructed := ReconstructDense(tucker, tensor.DimS, tensor.DimA, tensor.DimO)
		if reconstructed != nil {
			report.ReconstructionError = frobeniusRelativeError(tensor.Data, reconstructed.Data)
		}
	}

	// 2. Verb silhouette score
	if basis != nil && len(basis.VerbClusters) > 1 && verbEmb != nil {
		report.VerbSilhouette = silhouetteScore(basis.VerbClusters, func(a, b string) float64 {
			sim := verbEmb.Similarity(a, b)
			if sim > 0 {
				return 1.0 - sim // distance = 1 - similarity
			}
			return 1.0
		})
	}

	// 3. Object silhouette score
	if basis != nil && len(basis.ObjectClusters) > 1 && objSim != nil {
		objClustersAsVerb := make([]VerbCluster, len(basis.ObjectClusters))
		for i, oc := range basis.ObjectClusters {
			objClustersAsVerb[i] = VerbCluster{
				Centroid:   oc.Centroid,
				Members:    oc.Members,
				Eigenvalue: oc.Eigenvalue,
			}
		}
		report.ObjectSilhouette = silhouetteScore(objClustersAsVerb, func(a, b string) float64 {
			sim := objSim.Similarity(a, b)
			if sim > 0 {
				return 1.0 - sim
			}
			return 1.0
		})
	}

	// 4. Eigenvalue gap ratios
	if spectra != nil {
		for mode, svs := range spectra.SingularValues {
			if len(svs) >= 2 {
				// Find the gap at the selected rank
				// Use the largest gap ratio across all positions
				maxRatio := 0.0
				for i := 0; i < len(svs)-1; i++ {
					if svs[i+1] > 1e-10 {
						ratio := svs[i] / svs[i+1]
						if ratio > maxRatio {
							maxRatio = ratio
						}
					}
				}
				report.EigenGapRatios[mode] = round4(maxRatio)
			}
		}
	} else if tucker != nil && tucker.SingularValues != nil {
		for mode, svs := range tucker.SingularValues {
			if len(svs) >= 2 {
				maxRatio := 0.0
				for i := 0; i < len(svs)-1; i++ {
					if svs[i+1] > 1e-10 {
						ratio := svs[i] / svs[i+1]
						if ratio > maxRatio {
							maxRatio = ratio
						}
					}
				}
				report.EigenGapRatios[mode] = round4(maxRatio)
			}
		}
	}

	// 5. Triple diversity (Shannon entropy of action distribution, normalized)
	if triples != nil && len(triples.Triples) > 0 {
		actionCounts := make(map[string]int)
		for _, t := range triples.Triples {
			if t.Action != "" {
				actionCounts[t.Action]++
			}
		}
		total := 0
		for _, c := range actionCounts {
			total += c
		}
		nActions := len(actionCounts)
		if total > 0 && nActions > 1 {
			entropy := 0.0
			for _, c := range actionCounts {
				p := float64(c) / float64(total)
				if p > 0 {
					entropy -= p * math.Log(p)
				}
			}
			maxEntropy := math.Log(float64(nActions))
			if maxEntropy > 0 {
				report.TripleDiversity = round4(entropy / maxEntropy)
			}
		} else if nActions == 1 {
			report.TripleDiversity = 0.0
		}
	}

	// 6. Effective rank: (Σ σᵢ)² / Σ σᵢ²
	if spectra != nil {
		// Use the service mode (S) spectrum as primary
		for _, mode := range []string{"s", "a", "o"} {
			if svs, ok := spectra.SingularValues[mode]; ok && len(svs) > 0 {
				sumSV := 0.0
				sumSV2 := 0.0
				for _, s := range svs {
					sumSV += s
					sumSV2 += s * s
				}
				if sumSV2 > 0 {
					er := (sumSV * sumSV) / sumSV2
					if er > report.EffectiveRank {
						report.EffectiveRank = round4(er)
					}
				}
			}
		}
	}

	// 7. Tensor density
	report.TensorDensity = round4(tensor.Density())

	return report
}

// ReconstructDense reconstructs a dense tensor from Tucker factor matrices + core tensor.
// T̂[s,a,o] = Σ_r Σ_p Σ_q G[r,p,q] * Us[s,r] * Ua[a,p] * Uo[o,q]
// Pure Go — no subprocess needed.
func ReconstructDense(tucker *TuckerResult, dimS, dimA, dimO int) *Tensor3 {
	if tucker == nil || len(tucker.US) == 0 || len(tucker.UA) == 0 || len(tucker.UO) == 0 || len(tucker.G) == 0 {
		return nil
	}

	rankS := tucker.RankS
	rankA := tucker.RankA
	rankO := tucker.RankO

	data := make([]float64, dimS*dimA*dimO)

	for s := 0; s < dimS && s < len(tucker.US); s++ {
		for a := 0; a < dimA && a < len(tucker.UA); a++ {
			for o := 0; o < dimO && o < len(tucker.UO); o++ {
				val := 0.0
				for r := 0; r < rankS && r < len(tucker.G); r++ {
					for p := 0; p < rankA; p++ {
						if p >= len(tucker.G[r]) {
							break
						}
						for q := 0; q < rankO; q++ {
							if q >= len(tucker.G[r][p]) {
								break
							}
							usVal := 0.0
							if r < len(tucker.US[s]) {
								usVal = tucker.US[s][r]
							}
							uaVal := 0.0
							if p < len(tucker.UA[a]) {
								uaVal = tucker.UA[a][p]
							}
							uoVal := 0.0
							if q < len(tucker.UO[o]) {
								uoVal = tucker.UO[o][q]
							}
							val += tucker.G[r][p][q] * usVal * uaVal * uoVal
						}
					}
				}
				idx := s*dimA*dimO + a*dimO + o
				data[idx] = val
			}
		}
	}

	return &Tensor3{
		Data: data,
		DimS: dimS,
		DimA: dimA,
		DimO: dimO,
	}
}

// frobeniusRelativeError computes ||A - B||_F / ||A||_F
func frobeniusRelativeError(original, reconstructed []float64) float64 {
	if len(original) != len(reconstructed) || len(original) == 0 {
		return 1.0
	}

	normOrig := 0.0
	normDiff := 0.0
	for i := range original {
		normOrig += original[i] * original[i]
		d := original[i] - reconstructed[i]
		normDiff += d * d
	}

	if normOrig == 0 {
		if normDiff == 0 {
			return 0
		}
		return 1.0
	}

	return math.Sqrt(normDiff) / math.Sqrt(normOrig)
}

// silhouetteScore computes the average silhouette score across all items in clusters.
// distFn(a, b) returns the distance (not similarity) between items a and b.
// Returns a value in [-1, 1] where 1 = perfect clustering, 0 = ambiguous, -1 = wrong.
func silhouetteScore(clusters []VerbCluster, distFn func(a, b string) float64) float64 {
	if len(clusters) < 2 {
		return 0
	}

	totalSilhouette := 0.0
	totalItems := 0

	for ci, cluster := range clusters {
		for _, item := range cluster.Members {
			// a = mean intra-cluster distance
			a := 0.0
			if len(cluster.Members) > 1 {
				for _, other := range cluster.Members {
					if other != item {
						a += distFn(item, other)
					}
				}
				a /= float64(len(cluster.Members) - 1)
			}

			// b = min mean distance to nearest cluster
			b := math.MaxFloat64
			for cj, otherCluster := range clusters {
				if ci == cj || len(otherCluster.Members) == 0 {
					continue
				}
				meanDist := 0.0
				for _, other := range otherCluster.Members {
					meanDist += distFn(item, other)
				}
				meanDist /= float64(len(otherCluster.Members))
				if meanDist < b {
					b = meanDist
				}
			}

			// Silhouette: (b - a) / max(a, b)
			maxAB := math.Max(a, b)
			if maxAB > 0 {
				totalSilhouette += (b - a) / maxAB
			}
			totalItems++
		}
	}

	if totalItems == 0 {
		return 0
	}
	return round4(totalSilhouette / float64(totalItems))
}
