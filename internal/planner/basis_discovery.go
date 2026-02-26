package planner

import (
	"math"
	"sort"
	"strings"
)

// BasisDiscoveryConfig controls data-driven verb/object basis discovery.
type BasisDiscoveryConfig struct {
	Enabled         bool    `json:"enabled"`           // master switch (default false)
	VarianceFloor   float64 `json:"variance_floor"`    // min explained variance for rank selection (default 0.85)
	MaxVerbClusters int     `json:"max_verb_clusters"` // hard cap (default 12)
	MaxObjClusters  int     `json:"max_obj_clusters"`  // hard cap (default 25)
	UseTFIDFObjects bool    `json:"use_tfidf_objects"` // use TF-IDF cosine instead of n-gram Jaccard for objects (default false)
}

// DefaultBasisDiscoveryConfig returns sensible defaults (enabled).
func DefaultBasisDiscoveryConfig() BasisDiscoveryConfig {
	return BasisDiscoveryConfig{
		Enabled:         true,
		VarianceFloor:   0.85,
		MaxVerbClusters: 12,
		MaxObjClusters:  25,
		UseTFIDFObjects: true,
	}
}

// VerbCluster groups verbs under a data-driven centroid.
type VerbCluster struct {
	Centroid   string   `json:"centroid"`   // representative verb (highest within-cluster connectivity)
	Members    []string `json:"members"`    // all verbs in this cluster
	Eigenvalue float64  `json:"eigenvalue"` // importance weight
}

// ObjectCluster groups objects under a data-driven centroid.
type ObjectCluster struct {
	Centroid   string   `json:"centroid"`
	Members    []string `json:"members"`
	Eigenvalue float64  `json:"eigenvalue"`
}

// DiscoveredBasis holds the spectral clustering results for verbs and objects.
type DiscoveredBasis struct {
	VerbClusters       []VerbCluster   `json:"verb_clusters"`
	ObjectClusters     []ObjectCluster `json:"object_clusters"`
	VerbRank           int             `json:"verb_rank"`
	ObjectRank         int             `json:"object_rank"`
	VerbMethod         string          `json:"verb_method"`
	ObjectMethod       string          `json:"object_method"`
	VerbSpectrum       []float64       `json:"verb_spectrum"`
	ObjectSpectrum     []float64       `json:"object_spectrum"`
	VerbExplainedVar   float64         `json:"verb_explained_var"`
	ObjectExplainedVar float64         `json:"object_explained_var"`
}

// symmetricEigen computes the top-k eigenvalues and eigenvectors of a symmetric
// n×n matrix using deflated power iteration. The matrix is stored as a flat
// row-major slice of length n*n. Returns eigenvalues (descending) and
// eigenvectors (each of length n). Deterministic — uses a fixed initial vector.
func symmetricEigen(mat []float64, n, k int) ([]float64, [][]float64) {
	if n == 0 || k == 0 {
		return nil, nil
	}
	if k > n {
		k = n
	}

	// Work on a copy to allow deflation
	work := make([]float64, len(mat))
	copy(work, mat)

	eigenvalues := make([]float64, k)
	eigenvectors := make([][]float64, k)

	for iter := 0; iter < k; iter++ {
		// Deterministic initial vector: rotate per iteration to avoid
		// starting in the subspace of already-deflated eigenvectors.
		// Uses a different basis direction for each iteration.
		v := make([]float64, n)
		for i := range v {
			// Shift the pattern by iter to get a different starting direction
			if (i+iter)%2 == 0 {
				v[i] = 1.0
			} else {
				v[i] = -1.0
			}
			// Add a small component along the iter-th canonical direction
			if i == iter%n {
				v[i] += 0.5
			}
		}
		vecNormalize(v)

		// Power iteration
		const maxIter = 200
		const tol = 1e-10
		for step := 0; step < maxIter; step++ {
			// w = A * v
			w := matVecMul(work, v, n)
			wNorm := vecNorm(w)
			if wNorm < 1e-15 {
				break
			}
			// Normalize
			for i := range w {
				w[i] /= wNorm
			}
			// Check convergence: |w - v| or |w + v| < tol
			delta := 0.0
			deltaFlip := 0.0
			for i := range w {
				d := w[i] - v[i]
				delta += d * d
				df := w[i] + v[i]
				deltaFlip += df * df
			}
			v = w
			if delta < tol || deltaFlip < tol {
				break
			}
		}

		// Eigenvalue: lambda = v^T * A * v
		Av := matVecMul(work, v, n)
		lambda := 0.0
		for i := range v {
			lambda += v[i] * Av[i]
		}

		// Sign normalization: largest-magnitude element is positive
		maxAbs := 0.0
		maxIdx := 0
		for i, x := range v {
			if math.Abs(x) > maxAbs {
				maxAbs = math.Abs(x)
				maxIdx = i
			}
		}
		if v[maxIdx] < 0 {
			for i := range v {
				v[i] = -v[i]
			}
		}

		eigenvalues[iter] = lambda
		eigenvectors[iter] = v

		// Deflate: A <- A - lambda * v * v^T
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				work[i*n+j] -= lambda * v[i] * v[j]
			}
		}
	}

	return eigenvalues, eigenvectors
}

// matVecMul multiplies a flat n×n matrix by a vector of length n.
func matVecMul(mat, v []float64, n int) []float64 {
	result := make([]float64, n)
	for i := 0; i < n; i++ {
		sum := 0.0
		for j := 0; j < n; j++ {
			sum += mat[i*n+j] * v[j]
		}
		result[i] = sum
	}
	return result
}

// vecNorm returns the L2 norm of a vector.
func vecNorm(v []float64) float64 {
	sum := 0.0
	for _, x := range v {
		sum += x * x
	}
	return math.Sqrt(sum)
}

// vecNormalize normalizes a vector to unit length in-place.
func vecNormalize(v []float64) {
	n := vecNorm(v)
	if n < 1e-15 {
		return
	}
	for i := range v {
		v[i] /= n
	}
}

// DiscoverVerbBasis finds natural verb clusters via spectral decomposition
// of the verb-verb cosine similarity matrix.
func DiscoverVerbBasis(verbs []string, emb VerbEmbedding, cfg BasisDiscoveryConfig) *DiscoveredBasis {
	n := len(verbs)
	if n == 0 {
		return &DiscoveredBasis{}
	}

	// Short-circuit: if very few unique verbs, one cluster per verb
	if n <= 6 {
		clusters := make([]VerbCluster, n)
		for i, v := range verbs {
			clusters[i] = VerbCluster{
				Centroid:   v,
				Members:    []string{v},
				Eigenvalue: 1.0,
			}
		}
		return &DiscoveredBasis{
			VerbClusters: clusters,
			VerbRank:     n,
			VerbMethod:   "short_circuit",
			VerbSpectrum: nil,
		}
	}

	// Build verb-verb similarity matrix
	simMat := buildSimilarityMatrix(verbs, func(a, b string) float64 {
		sim := emb.Similarity(a, b)
		if sim > 0 {
			return sim
		}
		// Fallback: character trigram Jaccard for verbs not in embedding table
		return ngramJaccard(strings.ToLower(a), strings.ToLower(b), 3)
	})

	// Full eigendecomposition
	eigenvalues, eigenvectors := symmetricEigen(simMat, n, n)

	// Select rank using the eigenvalue spectrum
	// Convert to positive singular-value-like array for reuse of rank selection
	posEVals := make([]float64, len(eigenvalues))
	for i, ev := range eigenvalues {
		posEVals[i] = math.Abs(ev)
	}
	rank, method := selectRankForMode(posEVals)

	// Apply variance floor from config
	if cfg.VarianceFloor > 0 {
		evRank := varianceFloorRank(posEVals, cfg.VarianceFloor)
		if evRank > rank {
			rank = evRank
			method = "variance_floor"
		}
	}

	// Apply hard cap
	if cfg.MaxVerbClusters > 0 && rank > cfg.MaxVerbClusters {
		rank = cfg.MaxVerbClusters
	}
	if rank < 1 {
		rank = 1
	}

	// Cluster assignment: each verb goes to the eigenvector where it has max absolute weight
	clusters := assignClusters(verbs, eigenvalues, eigenvectors, rank)

	// Merge clusters with degenerate eigenvalues (< 5% relative difference)
	clusters = mergeDegenerateClusters(clusters, 0.05)

	// Name centroids: verb with highest average similarity to other members
	for i := range clusters {
		clusters[i].Centroid = selectCentroid(clusters[i].Members, func(a, b string) float64 {
			sim := emb.Similarity(a, b)
			if sim > 0 {
				return sim
			}
			return ngramJaccard(strings.ToLower(a), strings.ToLower(b), 3)
		})
	}

	ev := explainedVarianceAtRank(posEVals, rank)

	return &DiscoveredBasis{
		VerbClusters:     clusters,
		VerbRank:         len(clusters),
		VerbMethod:       method,
		VerbSpectrum:     posEVals,
		VerbExplainedVar: ev,
	}
}

// DiscoverObjectBasis finds natural object clusters via spectral decomposition
// of the object-object similarity matrix.
func DiscoverObjectBasis(objects []string, objSim ObjectSimilarity, cfg BasisDiscoveryConfig) *DiscoveredBasis {
	n := len(objects)
	if n == 0 {
		return &DiscoveredBasis{}
	}

	// Short-circuit
	if n <= 6 {
		clusters := make([]ObjectCluster, n)
		for i, o := range objects {
			clusters[i] = ObjectCluster{
				Centroid:   o,
				Members:    []string{o},
				Eigenvalue: 1.0,
			}
		}
		return &DiscoveredBasis{
			ObjectClusters: clusters,
			ObjectRank:     n,
			ObjectMethod:   "short_circuit",
		}
	}

	// Build object-object similarity matrix
	simMat := buildSimilarityMatrix(objects, func(a, b string) float64 {
		return objSim.Similarity(a, b)
	})

	// Full eigendecomposition
	eigenvalues, eigenvectors := symmetricEigen(simMat, n, n)

	posEVals := make([]float64, len(eigenvalues))
	for i, ev := range eigenvalues {
		posEVals[i] = math.Abs(ev)
	}
	rank, method := selectRankForMode(posEVals)

	if cfg.VarianceFloor > 0 {
		evRank := varianceFloorRank(posEVals, cfg.VarianceFloor)
		if evRank > rank {
			rank = evRank
			method = "variance_floor"
		}
	}

	if cfg.MaxObjClusters > 0 && rank > cfg.MaxObjClusters {
		rank = cfg.MaxObjClusters
	}
	if rank < 1 {
		rank = 1
	}

	// Cluster assignment
	verbClusters := assignClusters(objects, eigenvalues, eigenvectors, rank)

	// Convert to ObjectCluster
	objClusters := make([]ObjectCluster, len(verbClusters))
	for i, vc := range verbClusters {
		objClusters[i] = ObjectCluster{
			Centroid:   vc.Centroid,
			Members:    vc.Members,
			Eigenvalue: vc.Eigenvalue,
		}
	}

	// Merge degenerate
	objClusters = mergeDegenerateObjectClusters(objClusters, 0.05)

	// Name centroids
	for i := range objClusters {
		objClusters[i].Centroid = selectCentroid(objClusters[i].Members, func(a, b string) float64 {
			return objSim.Similarity(a, b)
		})
	}

	ev := explainedVarianceAtRank(posEVals, rank)

	return &DiscoveredBasis{
		ObjectClusters:     objClusters,
		ObjectRank:         len(objClusters),
		ObjectMethod:       method,
		ObjectSpectrum:     posEVals,
		ObjectExplainedVar: ev,
	}
}

// CompressTriplesByDiscovery remaps triples through discovered verb/object clusters.
// Unknown verbs/objects pass through unchanged. Confidence is modulated by
// eigenvector membership weight. Colliding cells use sum-with-decay aggregation.
func CompressTriplesByDiscovery(ts *TripleSet, basis *DiscoveredBasis) *TripleSet {
	if ts == nil || basis == nil {
		return ts
	}

	// Build reverse lookups: verb → cluster centroid + weight
	type clusterInfo struct {
		centroid string
		weight   float64
	}
	verbLookup := make(map[string]clusterInfo)
	for _, vc := range basis.VerbClusters {
		for _, m := range vc.Members {
			verbLookup[m] = clusterInfo{centroid: vc.Centroid, weight: vc.Eigenvalue}
		}
	}
	objLookup := make(map[string]clusterInfo)
	for _, oc := range basis.ObjectClusters {
		for _, m := range oc.Members {
			objLookup[m] = clusterInfo{centroid: oc.Centroid, weight: oc.Eigenvalue}
		}
	}

	type cellKey struct {
		Service string
		Action  string
		Input   string
		Output  string
	}

	cellTriples := make(map[cellKey][]Triple)

	for _, t := range ts.Triples {
		action := t.Action
		conf := t.Confidence
		if conf <= 0 {
			conf = 1.0
		}

		// Map verb through discovered clusters
		if info, ok := verbLookup[action]; ok {
			action = info.centroid
			// Modulate confidence by eigenvalue (importance weight)
			if info.weight > 0 {
				conf *= math.Min(info.weight, 1.0)
			}
		}

		// Map objects through discovered clusters
		inputObj := t.Input
		if info, ok := objLookup[t.Input]; ok {
			inputObj = info.centroid
			if info.weight > 0 {
				conf *= math.Min(info.weight, 1.0)
			}
		}
		outputObj := t.Output
		if info, ok := objLookup[t.Output]; ok {
			outputObj = info.centroid
			if info.weight > 0 {
				conf *= math.Min(info.weight, 1.0)
			}
		}

		compressed := Triple{
			Input:      inputObj,
			Action:     action,
			Output:     outputObj,
			Service:    t.Service,
			Evidence:   t.Evidence,
			Confidence: conf,
		}

		key := cellKey{
			Service: compressed.Service,
			Action:  compressed.Action,
			Input:   compressed.Input,
			Output:  compressed.Output,
		}
		cellTriples[key] = append(cellTriples[key], compressed)
	}

	// Aggregate: sum with decay factor (same as CompressTriplesSoft)
	const decay = 0.7

	var triples []Triple
	for _, group := range cellTriples {
		sort.Slice(group, func(i, j int) bool {
			return group[i].Confidence > group[j].Confidence
		})

		aggregated := group[0]
		sumConf := 0.0
		for i, t := range group {
			sumConf += t.Confidence * math.Pow(decay, float64(i))
		}
		aggregated.Confidence = sumConf
		triples = append(triples, aggregated)
	}

	// Sort for determinism
	sort.Slice(triples, func(i, j int) bool {
		a, b := triples[i], triples[j]
		if a.Service != b.Service {
			return a.Service < b.Service
		}
		if a.Action != b.Action {
			return a.Action < b.Action
		}
		if a.Input != b.Input {
			return a.Input < b.Input
		}
		return a.Output < b.Output
	})

	result := &TripleSet{Triples: triples}
	result.computeDimensions()
	return result
}

// ---- Internal helpers ----

// buildSimilarityMatrix creates a symmetric n×n similarity matrix (flat row-major).
func buildSimilarityMatrix(items []string, simFn func(a, b string) float64) []float64 {
	n := len(items)
	mat := make([]float64, n*n)
	for i := 0; i < n; i++ {
		mat[i*n+i] = 1.0 // self-similarity
		for j := i + 1; j < n; j++ {
			s := simFn(items[i], items[j])
			mat[i*n+j] = s
			mat[j*n+i] = s
		}
	}
	return mat
}

// assignClusters assigns items to clusters based on eigenvector max-weight assignment.
func assignClusters(items []string, eigenvalues []float64, eigenvectors [][]float64, k int) []VerbCluster {
	n := len(items)
	if k > len(eigenvectors) {
		k = len(eigenvectors)
	}

	// Each item → eigenvector where it has max absolute weight
	assignment := make([]int, n)
	for i := 0; i < n; i++ {
		bestCluster := 0
		bestWeight := 0.0
		for j := 0; j < k; j++ {
			w := math.Abs(eigenvectors[j][i])
			if w > bestWeight {
				bestWeight = w
				bestCluster = j
			}
		}
		assignment[i] = bestCluster
	}

	// Collect members per cluster
	clusterMembers := make(map[int][]string)
	for i, c := range assignment {
		clusterMembers[c] = append(clusterMembers[c], items[i])
	}

	// Build VerbCluster list
	var clusters []VerbCluster
	for j := 0; j < k; j++ {
		members := clusterMembers[j]
		if len(members) == 0 {
			continue
		}
		sort.Strings(members)
		ev := 0.0
		if j < len(eigenvalues) {
			ev = math.Abs(eigenvalues[j])
		}
		clusters = append(clusters, VerbCluster{
			Centroid:   members[0], // placeholder — will be renamed
			Members:    members,
			Eigenvalue: ev,
		})
	}

	return clusters
}

// selectCentroid picks the member with highest average similarity to others.
func selectCentroid(members []string, simFn func(a, b string) float64) string {
	if len(members) == 0 {
		return ""
	}
	if len(members) == 1 {
		return members[0]
	}

	bestMember := members[0]
	bestAvgSim := -1.0

	for _, m := range members {
		sumSim := 0.0
		for _, o := range members {
			if m != o {
				sumSim += simFn(m, o)
			}
		}
		avg := sumSim / float64(len(members)-1)
		if avg > bestAvgSim {
			bestAvgSim = avg
			bestMember = m
		}
	}

	return bestMember
}

// mergeDegenerateClusters merges verb clusters whose eigenvalues differ by < threshold (relative).
func mergeDegenerateClusters(clusters []VerbCluster, threshold float64) []VerbCluster {
	if len(clusters) < 2 {
		return clusters
	}

	// Sort by eigenvalue descending
	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].Eigenvalue > clusters[j].Eigenvalue
	})

	var merged []VerbCluster
	merged = append(merged, clusters[0])

	for i := 1; i < len(clusters); i++ {
		prev := &merged[len(merged)-1]
		cur := clusters[i]

		// Check relative difference
		maxEV := math.Max(prev.Eigenvalue, cur.Eigenvalue)
		if maxEV > 0 && math.Abs(prev.Eigenvalue-cur.Eigenvalue)/maxEV < threshold {
			// Merge into previous
			prev.Members = append(prev.Members, cur.Members...)
			sort.Strings(prev.Members)
			prev.Eigenvalue = (prev.Eigenvalue + cur.Eigenvalue) / 2
		} else {
			merged = append(merged, cur)
		}
	}

	return merged
}

// mergeDegenerateObjectClusters is the ObjectCluster variant.
func mergeDegenerateObjectClusters(clusters []ObjectCluster, threshold float64) []ObjectCluster {
	if len(clusters) < 2 {
		return clusters
	}

	sort.Slice(clusters, func(i, j int) bool {
		return clusters[i].Eigenvalue > clusters[j].Eigenvalue
	})

	var merged []ObjectCluster
	merged = append(merged, clusters[0])

	for i := 1; i < len(clusters); i++ {
		prev := &merged[len(merged)-1]
		cur := clusters[i]

		maxEV := math.Max(prev.Eigenvalue, cur.Eigenvalue)
		if maxEV > 0 && math.Abs(prev.Eigenvalue-cur.Eigenvalue)/maxEV < threshold {
			prev.Members = append(prev.Members, cur.Members...)
			sort.Strings(prev.Members)
			prev.Eigenvalue = (prev.Eigenvalue + cur.Eigenvalue) / 2
		} else {
			merged = append(merged, cur)
		}
	}

	return merged
}

// varianceFloorRank returns the minimum rank needed to explain the given
// fraction of total variance. Works on absolute eigenvalue array.
func varianceFloorRank(ev []float64, floor float64) int {
	totalVar := 0.0
	for _, v := range ev {
		totalVar += v * v
	}
	if totalVar == 0 {
		return 1
	}

	cumVar := 0.0
	for i, v := range ev {
		cumVar += v * v
		if cumVar/totalVar >= floor {
			return i + 1
		}
	}
	return len(ev)
}
