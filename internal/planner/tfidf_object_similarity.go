package planner

import (
	"math"
	"strings"
)

// TFIDFObjectSimilarity uses TF-IDF cosine similarity for multi-word domain objects.
// It replaces character n-gram Jaccard for object clustering, producing natural
// eigenvalue gaps in the similarity matrix where n-gram gives flat ~1.0 everywhere.
//
// "risk_reporting" vs "risk_monitoring" share the high-IDF "risk" term → high cosine.
// "risk_reporting" vs "network_topology" share nothing → near zero.
type TFIDFObjectSimilarity struct {
	corpus        *Corpus                    // existing TF-IDF corpus (features.go)
	vectors       map[string][]float64       // object → TF-IDF sparse vector
	termIndex     map[string]int             // term → dimension index
	ngramFallback *NgramObjectSimilarity     // fallback for single-token objects
}

// NewTFIDFObjectSimilarity creates a TF-IDF based object similarity engine.
// Objects are tokenized (replacing underscores with spaces), and each term
// gets a TF-IDF weight from the corpus. Terms not in the corpus get high weight
// (rare = distinctive). Falls back to n-gram Jaccard for single-token objects.
func NewTFIDFObjectSimilarity(corpus *Corpus, objects []string) *TFIDFObjectSimilarity {
	if corpus == nil {
		corpus = &Corpus{NumDocs: 1, IDF: make(map[string]float64)}
	}

	// Build global term index from all unique terms across all objects
	termIndex := make(map[string]int)
	for _, obj := range objects {
		tokens := tokenize(strings.ReplaceAll(obj, "_", " "))
		for _, tok := range tokens {
			if _, exists := termIndex[tok]; !exists {
				termIndex[tok] = len(termIndex)
			}
		}
	}

	// Default IDF for unknown terms: log(numDocs) — rare = distinctive = high weight
	defaultIDF := math.Log(math.Max(float64(corpus.NumDocs), 2.0))

	// Build TF-IDF vector for each object
	vectors := make(map[string][]float64, len(objects))
	for _, obj := range objects {
		tokens := tokenize(strings.ReplaceAll(obj, "_", " "))
		if len(tokens) == 0 {
			continue
		}

		vec := make([]float64, len(termIndex))
		tf := 1.0 / float64(len(tokens)) // normalized term frequency

		for _, tok := range tokens {
			idx, ok := termIndex[tok]
			if !ok {
				continue
			}
			// Use IDF from corpus; unknown terms get high weight
			idf, hasIDF := corpus.IDF[tok]
			if !hasIDF {
				idf = defaultIDF
			}
			vec[idx] = tf * idf
		}

		// L2-normalize
		vec = unitNormalize(vec)
		vectors[obj] = vec
	}

	return &TFIDFObjectSimilarity{
		corpus:        corpus,
		vectors:       vectors,
		termIndex:     termIndex,
		ngramFallback: NewNgramObjectSimilarity(3, corpus),
	}
}

// Similarity returns cosine similarity between two object names.
// Both multi-word → TF-IDF cosine. One or both single-token → n-gram fallback.
func (t *TFIDFObjectSimilarity) Similarity(obj1, obj2 string) float64 {
	if obj1 == "" || obj2 == "" {
		return 0
	}
	if obj1 == obj2 {
		return 1.0
	}

	v1, ok1 := t.vectors[obj1]
	v2, ok2 := t.vectors[obj2]

	// Both have vectors: use cosine similarity
	if ok1 && ok2 {
		return cosineSim(v1, v2)
	}

	// Fallback to n-gram for objects not in the vector set
	return t.ngramFallback.Similarity(obj1, obj2)
}

// BestCluster returns the best cluster for an object name.
// First tries hard suffix match (backward compatible), then TF-IDF cosine
// against all cluster names, falling back to n-gram Jaccard.
func (t *TFIDFObjectSimilarity) BestCluster(obj string, minSim float64) (string, float64) {
	if obj == "" {
		return "", 0
	}

	// First try hard suffix match (backward compatible)
	parts := strings.Split(obj, "_")
	suffix := parts[len(parts)-1]
	if cluster, ok := suffixCluster[suffix]; ok {
		return cluster, 1.0
	}

	// Build vector for query object on-the-fly if not already present
	queryVec := t.vectors[obj]
	if queryVec == nil {
		tokens := tokenize(strings.ReplaceAll(obj, "_", " "))
		if len(tokens) > 0 {
			defaultIDF := math.Log(math.Max(float64(t.corpus.NumDocs), 2.0))
			vec := make([]float64, len(t.termIndex))
			tf := 1.0 / float64(len(tokens))
			for _, tok := range tokens {
				if idx, ok := t.termIndex[tok]; ok {
					idf, hasIDF := t.corpus.IDF[tok]
					if !hasIDF {
						idf = defaultIDF
					}
					vec[idx] = tf * idf
				}
			}
			queryVec = unitNormalize(vec)
		}
	}

	if queryVec == nil {
		// Fall back to n-gram
		return t.ngramFallback.BestCluster(obj, minSim)
	}

	// TF-IDF cosine against all known cluster names
	bestCluster := ""
	bestSim := 0.0

	// Deduplicate cluster values
	clusterSet := make(map[string]bool)
	for _, cluster := range suffixCluster {
		clusterSet[cluster] = true
	}

	for cluster := range clusterSet {
		clusterVec := t.vectors[cluster]
		if clusterVec == nil {
			// Build vector for cluster name
			tokens := tokenize(strings.ReplaceAll(cluster, "_", " "))
			if len(tokens) == 0 {
				continue
			}
			defaultIDF := math.Log(math.Max(float64(t.corpus.NumDocs), 2.0))
			vec := make([]float64, len(t.termIndex))
			tf := 1.0 / float64(len(tokens))
			for _, tok := range tokens {
				if idx, ok := t.termIndex[tok]; ok {
					idf, hasIDF := t.corpus.IDF[tok]
					if !hasIDF {
						idf = defaultIDF
					}
					vec[idx] = tf * idf
				}
			}
			clusterVec = unitNormalize(vec)
		}

		sim := cosineSim(queryVec, clusterVec)
		if sim > bestSim {
			bestSim = sim
			bestCluster = cluster
		}
	}

	if bestSim < minSim {
		return "", 0
	}
	return bestCluster, bestSim
}
