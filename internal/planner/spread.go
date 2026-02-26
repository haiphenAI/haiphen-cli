package planner

// SpreadConfig controls post-construction tensor spreading.
// One-hop kernel density spreading radiates confidence from observed cells
// to similar-action and similar-object neighbors within the same service slice.
type SpreadConfig struct {
	Enabled      bool    // master switch (default true)
	VerbMinSim   float64 // min verb similarity to spread (default 0.4)
	ObjMinSim    float64 // min object similarity to spread (default 0.3)
	SpreadDecay  float64 // confidence multiplier for spread cells (default 0.5)
	ClusterBoost float64 // bonus for same-cluster object pairs (default 0.35)
}

// DefaultSpreadConfig returns sensible defaults for tensor spreading.
func DefaultSpreadConfig() SpreadConfig {
	return SpreadConfig{
		Enabled:      true,
		VerbMinSim:   0.25,
		ObjMinSim:    0.20,
		SpreadDecay:  0.3,
		ClusterBoost: 0.35,
	}
}

// ClusterBoostedObjectSimilarity wraps an ObjectSimilarity and adds a bonus
// when both objects map to the same suffixCluster group.
type ClusterBoostedObjectSimilarity struct {
	base         ObjectSimilarity
	clusterBonus float64
}

// NewClusterBoostedObjectSimilarity wraps base with a cluster co-membership bonus.
func NewClusterBoostedObjectSimilarity(base ObjectSimilarity, bonus float64) *ClusterBoostedObjectSimilarity {
	return &ClusterBoostedObjectSimilarity{base: base, clusterBonus: bonus}
}

// Similarity returns base similarity boosted by clusterBonus when both objects
// resolve to the same non-empty suffixCluster group.
func (c *ClusterBoostedObjectSimilarity) Similarity(a, b string) float64 {
	baseSim := c.base.Similarity(a, b)
	if a == b {
		return baseSim
	}
	ca := clusterObject(a)
	cb := clusterObject(b)
	// Boost only when both resolve to a real cluster (not pass-through)
	if ca != "" && ca == cb && ca != a && ca != b {
		boosted := baseSim + c.clusterBonus
		if boosted > 1.0 {
			boosted = 1.0
		}
		return boosted
	}
	return baseSim
}

// BestCluster delegates to the wrapped ObjectSimilarity.
func (c *ClusterBoostedObjectSimilarity) BestCluster(obj string, minSim float64) (string, float64) {
	return c.base.BestCluster(obj, minSim)
}

// SpreadTensorConfidence applies one-hop kernel density spreading.
// Each observed (nonzero) cell T[s,a,o] radiates decayed confidence to
// similar-action and similar-object neighbors within the same service slice.
// Returns a NEW tensor; the original is not mutated.
func SpreadTensorConfidence(
	tensor *Tensor3,
	verbs VerbEmbedding,
	objects ObjectSimilarity,
	cfg SpreadConfig,
) *Tensor3 {
	if tensor == nil {
		return nil
	}
	if !cfg.Enabled || len(tensor.Data) == 0 {
		return tensor
	}

	dimS, dimA, dimO := tensor.DimS, tensor.DimA, tensor.DimO

	// Precompute action similarity matrix (only pairs above threshold).
	type simPair struct {
		idx int
		sim float64
	}
	actionNeighbors := make([][]simPair, dimA)
	for a := 0; a < dimA; a++ {
		for a2 := 0; a2 < dimA; a2++ {
			if a2 == a {
				continue
			}
			sim := verbs.Similarity(tensor.Actions[a], tensor.Actions[a2])
			if sim >= cfg.VerbMinSim {
				actionNeighbors[a] = append(actionNeighbors[a], simPair{a2, sim})
			}
		}
	}

	// Precompute object similarity matrix (only pairs above threshold).
	objectNeighbors := make([][]simPair, dimO)
	for o := 0; o < dimO; o++ {
		for o2 := 0; o2 < dimO; o2++ {
			if o2 == o {
				continue
			}
			sim := objects.Similarity(tensor.Objects[o], tensor.Objects[o2])
			if sim >= cfg.ObjMinSim {
				objectNeighbors[o] = append(objectNeighbors[o], simPair{o2, sim})
			}
		}
	}

	// Copy tensor data.
	result := make([]float64, len(tensor.Data))
	copy(result, tensor.Data)

	// Collect nonzero cells from ORIGINAL tensor.
	type cell struct {
		s, a, o int
		val     float64
	}
	var nonzero []cell
	for s := 0; s < dimS; s++ {
		for a := 0; a < dimA; a++ {
			for o := 0; o < dimO; o++ {
				idx := s*dimA*dimO + a*dimO + o
				if tensor.Data[idx] != 0 {
					nonzero = append(nonzero, cell{s, a, o, tensor.Data[idx]})
				}
			}
		}
	}

	// Spread each nonzero cell along action and object axes.
	for _, c := range nonzero {
		// Spread along action axis: T[s, a', o] += val * sim * decay
		for _, nb := range actionNeighbors[c.a] {
			idx := c.s*dimA*dimO + nb.idx*dimO + c.o
			result[idx] += c.val * nb.sim * cfg.SpreadDecay
		}

		// Spread along object axis: T[s, a, o'] += val * sim * decay
		for _, nb := range objectNeighbors[c.o] {
			idx := c.s*dimA*dimO + c.a*dimO + nb.idx
			result[idx] += c.val * nb.sim * cfg.SpreadDecay
		}
	}

	return &Tensor3{
		Data:     result,
		DimS:     dimS,
		DimA:     dimA,
		DimO:     dimO,
		Services: tensor.Services,
		Actions:  tensor.Actions,
		Objects:  tensor.Objects,
	}
}

// SpreadTriples applies spreading at the triple level: builds a temporary
// tensor from the input triples, spreads it, and converts nonzero cells
// back into triples. This allows spreading on pre-compression triples
// (with many raw actions that have high within-group similarity) before
// downstream compression collapses verb clusters.
func SpreadTriples(
	triples *TripleSet,
	verbs VerbEmbedding,
	objects ObjectSimilarity,
	cfg SpreadConfig,
) *TripleSet {
	if triples == nil || !cfg.Enabled || len(triples.Triples) == 0 {
		return triples
	}

	// Build a temporary enriched tensor from the raw triples.
	eCfg := EnrichmentConfig{
		Enabled:          true,
		AggregationDecay: 0.7,
	}
	tensor := BuildEnrichedTensor(triples, eCfg)
	if tensor == nil || len(tensor.Data) == 0 {
		return triples
	}

	// Spread
	spread := SpreadTensorConfidence(tensor, verbs, objects, cfg)
	if spread == nil {
		return triples
	}

	// Convert spread tensor back to triples — only NEW nonzero cells
	// that were zero in the original tensor.
	result := &TripleSet{
		Triples: make([]Triple, len(triples.Triples)),
	}
	copy(result.Triples, triples.Triples)

	dimA, dimO := spread.DimA, spread.DimO
	for s := 0; s < spread.DimS; s++ {
		for a := 0; a < dimA; a++ {
			for o := 0; o < dimO; o++ {
				idx := s*dimA*dimO + a*dimO + o
				origVal := tensor.Data[idx]
				newVal := spread.Data[idx]
				if origVal == 0 && newVal > 0 {
					result.Triples = append(result.Triples, Triple{
						Service:    spread.Services[s],
						Action:     spread.Actions[a],
						Input:      spread.Objects[o],
						Output:     spread.Objects[o],
						Confidence: newVal,
						Evidence:   "[spread]",
					})
				}
			}
		}
	}

	result.computeDimensions()
	return result
}
