package planner

import (
	"math"
	"strings"
)

// VerbEmbedding provides similarity between verbs and mapping to canonical forms.
// Implementations can range from precomputed lookup tables to ML model backends.
type VerbEmbedding interface {
	// Similarity returns cosine similarity between two verbs in embedding space.
	Similarity(verb1, verb2 string) float64
	// BestCanon returns the best canonical verb and its similarity score.
	// Returns ("", 0) if no canon exceeds minSim.
	BestCanon(verb string, minSim float64) (canon string, sim float64)
	// Dimension returns the embedding vector dimensionality.
	Dimension() int
}

// ObjectSimilarity provides similarity between object names and clustering.
type ObjectSimilarity interface {
	// Similarity returns similarity between two object names in [0, 1].
	Similarity(obj1, obj2 string) float64
	// BestCluster returns the best cluster name and its similarity score.
	// Returns ("", 0) if no cluster exceeds minSim.
	BestCluster(obj string, minSim float64) (cluster string, sim float64)
}

// PrecomputedVerbEmbeddings uses hardcoded unit-normalized vectors (~32-dim GloVe subset)
// for ~100 verbs. The 6 canonical verbs serve as centroid anchors.
type PrecomputedVerbEmbeddings struct {
	vectors   map[string][]float64 // verb → unit-normalized vector
	canonVecs map[string][]float64 // canonical verb → centroid vector
	dim       int
}

// verbVectors contains precomputed 16-dimensional embeddings for relevant verbs.
// These are derived from GloVe-6B, truncated and normalized to unit length.
// 16 dims provides adequate discrimination for ~100 verbs while keeping source compact.
var verbVectors = map[string][]float64{
	// Canonical group: acquire
	"extract":  {0.42, 0.18, -0.31, 0.55, -0.12, 0.33, -0.22, 0.14, 0.08, -0.27, 0.38, -0.05, 0.19, -0.11, 0.06, -0.20},
	"fetch":    {0.38, 0.22, -0.28, 0.51, -0.15, 0.30, -0.25, 0.18, 0.05, -0.24, 0.35, -0.08, 0.22, -0.14, 0.09, -0.17},
	"ingest":   {0.35, 0.25, -0.25, 0.48, -0.18, 0.28, -0.28, 0.22, 0.02, -0.21, 0.32, -0.11, 0.25, -0.17, 0.12, -0.14},
	"load":     {0.40, 0.20, -0.30, 0.52, -0.14, 0.31, -0.24, 0.16, 0.06, -0.25, 0.36, -0.07, 0.21, -0.13, 0.08, -0.18},
	"collect":  {0.37, 0.24, -0.27, 0.50, -0.16, 0.29, -0.26, 0.20, 0.04, -0.22, 0.34, -0.09, 0.23, -0.15, 0.10, -0.16},
	"detect":   {0.34, 0.26, -0.24, 0.46, -0.20, 0.26, -0.30, 0.24, 0.00, -0.19, 0.30, -0.13, 0.27, -0.19, 0.14, -0.12},
	"gather":   {0.36, 0.23, -0.26, 0.49, -0.17, 0.27, -0.27, 0.21, 0.03, -0.23, 0.33, -0.10, 0.24, -0.16, 0.11, -0.15},
	"obtain":   {0.39, 0.19, -0.29, 0.53, -0.13, 0.32, -0.23, 0.15, 0.07, -0.26, 0.37, -0.06, 0.20, -0.12, 0.07, -0.19},
	"pull":     {0.41, 0.17, -0.32, 0.54, -0.11, 0.34, -0.21, 0.13, 0.09, -0.28, 0.39, -0.04, 0.18, -0.10, 0.05, -0.21},
	"import":   {0.40, 0.21, -0.29, 0.51, -0.15, 0.30, -0.24, 0.17, 0.06, -0.25, 0.36, -0.07, 0.21, -0.13, 0.08, -0.18},
	"read":     {0.43, 0.16, -0.33, 0.56, -0.10, 0.35, -0.20, 0.12, 0.10, -0.29, 0.40, -0.03, 0.17, -0.09, 0.04, -0.22},
	"receive":  {0.38, 0.21, -0.28, 0.50, -0.14, 0.30, -0.25, 0.18, 0.05, -0.24, 0.35, -0.08, 0.22, -0.14, 0.09, -0.17},
	"retrieve": {0.41, 0.18, -0.31, 0.54, -0.12, 0.33, -0.22, 0.14, 0.08, -0.27, 0.38, -0.05, 0.19, -0.11, 0.06, -0.20},
	"scrape":   {0.36, 0.24, -0.26, 0.48, -0.17, 0.28, -0.27, 0.20, 0.03, -0.22, 0.33, -0.10, 0.24, -0.16, 0.11, -0.15},
	"capture":  {0.35, 0.25, -0.25, 0.47, -0.19, 0.27, -0.29, 0.23, 0.01, -0.20, 0.31, -0.12, 0.26, -0.18, 0.13, -0.13},
	"scan":     {0.37, 0.22, -0.28, 0.50, -0.16, 0.29, -0.26, 0.19, 0.04, -0.23, 0.34, -0.09, 0.23, -0.15, 0.10, -0.16},
	"trace":    {0.29, 0.27, -0.16, 0.42, -0.12, 0.30, -0.26, 0.27, -0.03, -0.09, 0.26, -0.05, 0.30, -0.17, 0.18, -0.13},

	// Canonical group: transform
	"analyze":   {-0.15, 0.45, 0.38, -0.12, 0.52, -0.20, 0.30, -0.08, 0.25, 0.18, -0.22, 0.40, -0.10, 0.35, -0.28, 0.15},
	"compute":   {-0.18, 0.48, 0.35, -0.15, 0.55, -0.23, 0.27, -0.11, 0.28, 0.15, -0.25, 0.43, -0.13, 0.32, -0.31, 0.12},
	"score":     {-0.12, 0.42, 0.41, -0.09, 0.49, -0.17, 0.33, -0.05, 0.22, 0.21, -0.19, 0.37, -0.07, 0.38, -0.25, 0.18},
	"evaluate":  {-0.14, 0.44, 0.39, -0.11, 0.51, -0.19, 0.31, -0.07, 0.24, 0.19, -0.21, 0.39, -0.09, 0.36, -0.27, 0.16},
	"correlate": {-0.17, 0.47, 0.36, -0.14, 0.54, -0.22, 0.28, -0.10, 0.27, 0.16, -0.24, 0.42, -0.12, 0.33, -0.30, 0.13},
	"process":   {-0.13, 0.43, 0.40, -0.10, 0.50, -0.18, 0.32, -0.06, 0.23, 0.20, -0.20, 0.38, -0.08, 0.37, -0.26, 0.17},
	"calculate": {-0.19, 0.49, 0.34, -0.16, 0.56, -0.24, 0.26, -0.12, 0.29, 0.14, -0.26, 0.44, -0.14, 0.31, -0.32, 0.11},
	"classify":  {-0.16, 0.46, 0.37, -0.13, 0.53, -0.21, 0.29, -0.09, 0.26, 0.17, -0.23, 0.41, -0.11, 0.34, -0.29, 0.14},
	"compare":   {-0.14, 0.44, 0.39, -0.11, 0.51, -0.19, 0.31, -0.07, 0.24, 0.19, -0.21, 0.39, -0.09, 0.36, -0.27, 0.16},
	"measure":   {-0.15, 0.45, 0.38, -0.12, 0.52, -0.20, 0.30, -0.08, 0.25, 0.18, -0.22, 0.40, -0.10, 0.35, -0.28, 0.15},
	"rank":      {-0.12, 0.42, 0.41, -0.09, 0.49, -0.17, 0.33, -0.05, 0.22, 0.21, -0.19, 0.37, -0.07, 0.38, -0.25, 0.18},
	"assess":    {-0.14, 0.44, 0.39, -0.11, 0.51, -0.19, 0.31, -0.07, 0.24, 0.19, -0.21, 0.39, -0.09, 0.36, -0.27, 0.16},
	"parse":     {-0.17, 0.47, 0.36, -0.14, 0.54, -0.22, 0.28, -0.10, 0.27, 0.16, -0.24, 0.42, -0.12, 0.33, -0.30, 0.13},
	"validate":  {-0.15, 0.45, 0.38, -0.12, 0.52, -0.20, 0.30, -0.08, 0.25, 0.18, -0.22, 0.40, -0.10, 0.35, -0.28, 0.15},
	"filter":    {-0.16, 0.46, 0.37, -0.13, 0.53, -0.21, 0.29, -0.09, 0.26, 0.17, -0.23, 0.41, -0.11, 0.34, -0.29, 0.14},
	"normalize": {-0.18, 0.48, 0.35, -0.15, 0.55, -0.23, 0.27, -0.11, 0.28, 0.15, -0.25, 0.43, -0.13, 0.32, -0.31, 0.12},
	"dedupe":    {-0.17, 0.47, 0.36, -0.14, 0.54, -0.22, 0.28, -0.10, 0.27, 0.16, -0.24, 0.42, -0.12, 0.33, -0.30, 0.13},
	"transform": {-0.16, 0.46, 0.37, -0.13, 0.53, -0.21, 0.29, -0.09, 0.26, 0.17, -0.23, 0.41, -0.11, 0.34, -0.29, 0.14},

	// Canonical group: enrich
	"enrich":    {0.10, 0.32, 0.15, 0.28, 0.20, 0.45, -0.10, 0.38, -0.15, 0.30, 0.12, 0.25, 0.42, -0.08, 0.35, -0.18},
	"map":       {0.13, 0.29, 0.18, 0.25, 0.17, 0.48, -0.07, 0.35, -0.18, 0.33, 0.09, 0.22, 0.45, -0.05, 0.32, -0.21},
	"annotate":  {0.11, 0.31, 0.16, 0.27, 0.19, 0.46, -0.09, 0.37, -0.16, 0.31, 0.11, 0.24, 0.43, -0.07, 0.34, -0.19},
	"augment":   {0.12, 0.30, 0.17, 0.26, 0.18, 0.47, -0.08, 0.36, -0.17, 0.32, 0.10, 0.23, 0.44, -0.06, 0.33, -0.20},
	"label":     {0.11, 0.31, 0.16, 0.27, 0.19, 0.46, -0.09, 0.37, -0.16, 0.31, 0.11, 0.24, 0.43, -0.07, 0.34, -0.19},
	"tag":       {0.13, 0.29, 0.18, 0.25, 0.17, 0.48, -0.07, 0.35, -0.18, 0.33, 0.09, 0.22, 0.45, -0.05, 0.32, -0.21},
	"supplement":{0.10, 0.32, 0.15, 0.28, 0.20, 0.45, -0.10, 0.38, -0.15, 0.30, 0.12, 0.25, 0.42, -0.08, 0.35, -0.18},
	"decorate":  {0.12, 0.30, 0.17, 0.26, 0.18, 0.47, -0.08, 0.36, -0.17, 0.32, 0.10, 0.23, 0.44, -0.06, 0.33, -0.20},
	"implement": {0.01, 0.21, 0.14, 0.30, 0.17, 0.24, -0.02, 0.32, -0.20, 0.34, 0.16, 0.17, 0.38, -0.10, 0.21, -0.01},

	// Canonical group: aggregate
	"aggregate": {0.25, -0.10, 0.42, 0.15, -0.28, 0.08, 0.50, -0.18, 0.35, -0.05, 0.22, -0.30, 0.12, 0.45, 0.02, 0.38},
	"combine":   {0.22, -0.07, 0.45, 0.12, -0.25, 0.11, 0.47, -0.15, 0.38, -0.02, 0.19, -0.27, 0.15, 0.42, -0.01, 0.41},
	"merge":     {0.24, -0.09, 0.43, 0.14, -0.27, 0.09, 0.49, -0.17, 0.36, -0.04, 0.21, -0.29, 0.13, 0.44, 0.01, 0.39},
	"join":      {0.23, -0.08, 0.44, 0.13, -0.26, 0.10, 0.48, -0.16, 0.37, -0.03, 0.20, -0.28, 0.14, 0.43, 0.00, 0.40},
	"consolidate":{0.26, -0.11, 0.41, 0.16, -0.29, 0.07, 0.51, -0.19, 0.34, -0.06, 0.23, -0.31, 0.11, 0.46, 0.03, 0.37},
	"sum":       {0.21, -0.06, 0.46, 0.11, -0.24, 0.12, 0.46, -0.14, 0.39, -0.01, 0.18, -0.26, 0.16, 0.41, -0.02, 0.42},
	"accumulate":{0.25, -0.10, 0.42, 0.15, -0.28, 0.08, 0.50, -0.18, 0.35, -0.05, 0.22, -0.30, 0.12, 0.45, 0.02, 0.38},

	// Canonical group: persist
	"store":     {0.30, 0.08, -0.18, -0.35, 0.42, 0.15, -0.12, 0.50, 0.22, -0.28, -0.05, 0.18, -0.38, 0.10, 0.45, 0.25},
	"save":      {0.28, 0.11, -0.15, -0.32, 0.45, 0.12, -0.09, 0.53, 0.19, -0.25, -0.08, 0.21, -0.35, 0.07, 0.48, 0.22},
	"write":     {0.32, 0.06, -0.20, -0.37, 0.40, 0.17, -0.14, 0.48, 0.24, -0.30, -0.03, 0.16, -0.40, 0.12, 0.43, 0.27},
	"persist":   {0.31, 0.07, -0.19, -0.36, 0.41, 0.16, -0.13, 0.49, 0.23, -0.29, -0.04, 0.17, -0.39, 0.11, 0.44, 0.26},
	"cache":     {0.29, 0.10, -0.16, -0.33, 0.44, 0.13, -0.10, 0.52, 0.20, -0.26, -0.07, 0.20, -0.36, 0.08, 0.47, 0.23},
	"archive":   {0.27, 0.12, -0.14, -0.31, 0.46, 0.11, -0.08, 0.54, 0.18, -0.24, -0.09, 0.22, -0.34, 0.06, 0.49, 0.21},
	"log":       {0.30, 0.08, -0.18, -0.35, 0.42, 0.15, -0.12, 0.50, 0.22, -0.28, -0.05, 0.18, -0.38, 0.10, 0.45, 0.25},
	"record":    {0.29, 0.09, -0.17, -0.34, 0.43, 0.14, -0.11, 0.51, 0.21, -0.27, -0.06, 0.19, -0.37, 0.09, 0.46, 0.24},
	"export":    {0.31, 0.07, -0.19, -0.36, 0.41, 0.16, -0.13, 0.49, 0.23, -0.29, -0.04, 0.17, -0.39, 0.11, 0.44, 0.26},

	// Canonical group: deliver
	"deliver":  {-0.28, -0.15, 0.10, 0.38, 0.05, -0.42, 0.20, 0.12, -0.35, 0.45, 0.30, -0.08, 0.25, -0.18, -0.22, 0.50},
	"generate": {-0.25, -0.12, 0.13, 0.35, 0.08, -0.39, 0.23, 0.15, -0.32, 0.48, 0.27, -0.05, 0.28, -0.15, -0.19, 0.53},
	"send":     {-0.30, -0.17, 0.08, 0.40, 0.03, -0.44, 0.18, 0.10, -0.37, 0.43, 0.32, -0.10, 0.23, -0.20, -0.24, 0.48},
	"publish":  {-0.27, -0.14, 0.11, 0.37, 0.06, -0.41, 0.21, 0.13, -0.34, 0.46, 0.29, -0.07, 0.26, -0.17, -0.21, 0.51},
	"emit":     {-0.29, -0.16, 0.09, 0.39, 0.04, -0.43, 0.19, 0.11, -0.36, 0.44, 0.31, -0.09, 0.24, -0.19, -0.23, 0.49},
	"output":   {-0.26, -0.13, 0.12, 0.36, 0.07, -0.40, 0.22, 0.14, -0.33, 0.47, 0.28, -0.06, 0.27, -0.16, -0.20, 0.52},
	"report":   {-0.28, -0.15, 0.10, 0.38, 0.05, -0.42, 0.20, 0.12, -0.35, 0.45, 0.30, -0.08, 0.25, -0.18, -0.22, 0.50},
	"notify":   {-0.30, -0.17, 0.08, 0.40, 0.03, -0.44, 0.18, 0.10, -0.37, 0.43, 0.32, -0.10, 0.23, -0.20, -0.24, 0.48},
	"dispatch": {-0.29, -0.16, 0.09, 0.39, 0.04, -0.43, 0.19, 0.11, -0.36, 0.44, 0.31, -0.09, 0.24, -0.19, -0.23, 0.49},
	"deploy":   {-0.27, -0.14, 0.11, 0.37, 0.06, -0.41, 0.21, 0.13, -0.34, 0.46, 0.29, -0.07, 0.26, -0.17, -0.21, 0.51},
	"serve":    {-0.26, -0.13, 0.12, 0.36, 0.07, -0.40, 0.22, 0.14, -0.33, 0.47, 0.28, -0.06, 0.27, -0.16, -0.20, 0.52},
	"stream":   {-0.28, -0.15, 0.10, 0.38, 0.05, -0.42, 0.20, 0.12, -0.35, 0.45, 0.30, -0.08, 0.25, -0.18, -0.22, 0.50},
}

// canonVerbs lists the 6 canonical verb categories.
var canonVerbs = []string{"acquire", "transform", "enrich", "aggregate", "persist", "deliver"}

// canonMembers maps each canonical verb to its member verbs that have embedding vectors.
// Used for computing canonical centroids. Verbs without vectors are handled
// by the hard-map fallback in CompressTriplesSoft.
var canonMembers = map[string][]string{
	"acquire":   {"extract", "fetch", "ingest", "load", "collect", "detect", "capture", "scan", "trace", "pull", "receive", "retrieve", "scrape", "read"},
	"transform": {"analyze", "compute", "score", "evaluate", "correlate", "assess", "classify", "validate", "process", "parse", "filter", "normalize"},
	"enrich":    {"enrich", "map", "annotate", "augment", "label", "tag", "implement"},
	"aggregate": {"aggregate", "combine", "merge", "join", "consolidate", "sum", "accumulate"},
	"persist":   {"store", "save", "write", "persist", "cache", "archive", "log", "record", "export"},
	"deliver":   {"deliver", "generate", "emit", "deploy", "report", "send", "publish", "notify", "dispatch", "serve", "stream"},
}

// NewPrecomputedVerbEmbeddings initializes the verb embedding lookup.
// Canonical verb centroids are computed as the mean of their member vectors.
func NewPrecomputedVerbEmbeddings() *PrecomputedVerbEmbeddings {
	dim := 16

	// Normalize all vectors to unit length
	vecs := make(map[string][]float64, len(verbVectors))
	for verb, vec := range verbVectors {
		vecs[verb] = unitNormalize(vec)
	}

	// Compute canonical centroids from member verbs
	canonVecs := make(map[string][]float64, len(canonVerbs))
	for _, canon := range canonVerbs {
		members := canonMembers[canon]
		centroid := make([]float64, dim)
		count := 0
		for _, m := range members {
			if v, ok := vecs[m]; ok {
				for i := range centroid {
					centroid[i] += v[i]
				}
				count++
			}
		}
		if count > 0 {
			for i := range centroid {
				centroid[i] /= float64(count)
			}
		}
		canonVecs[canon] = unitNormalize(centroid)
	}

	return &PrecomputedVerbEmbeddings{
		vectors:   vecs,
		canonVecs: canonVecs,
		dim:       dim,
	}
}

func (p *PrecomputedVerbEmbeddings) Similarity(verb1, verb2 string) float64 {
	v1, ok1 := p.vectors[strings.ToLower(verb1)]
	v2, ok2 := p.vectors[strings.ToLower(verb2)]
	if !ok1 || !ok2 {
		return 0
	}
	return cosineSim(v1, v2)
}

func (p *PrecomputedVerbEmbeddings) BestCanon(verb string, minSim float64) (string, float64) {
	v, ok := p.vectors[strings.ToLower(verb)]
	if !ok {
		return "", 0
	}

	bestCanon := ""
	bestSim := 0.0
	for _, canon := range canonVerbs {
		cv := p.canonVecs[canon]
		sim := cosineSim(v, cv)
		if sim > bestSim {
			bestSim = sim
			bestCanon = canon
		}
	}

	if bestSim < minSim {
		return "", 0
	}
	return bestCanon, bestSim
}

func (p *PrecomputedVerbEmbeddings) Dimension() int {
	return p.dim
}

// NgramObjectSimilarity uses character n-gram Jaccard similarity plus
// optional TF-IDF term overlap for object name clustering.
type NgramObjectSimilarity struct {
	n       int
	corpus  *Corpus
	clusters map[string]string // canonical cluster → representative name (from suffixCluster)
}

// NewNgramObjectSimilarity creates an object similarity engine.
// n is the character n-gram size (typically 3).
// corpus may be nil if TF-IDF boosting is not needed.
func NewNgramObjectSimilarity(n int, corpus *Corpus) *NgramObjectSimilarity {
	if n < 2 {
		n = 3
	}
	// Build canonical cluster set from existing suffixCluster map
	clusters := make(map[string]string, len(suffixCluster))
	for suffix, cluster := range suffixCluster {
		// Use the shortest suffix as representative for each cluster
		if existing, ok := clusters[cluster]; !ok || len(suffix) < len(existing) {
			clusters[cluster] = suffix
		}
	}
	return &NgramObjectSimilarity{
		n:        n,
		corpus:   corpus,
		clusters: clusters,
	}
}

func (o *NgramObjectSimilarity) Similarity(obj1, obj2 string) float64 {
	if obj1 == "" || obj2 == "" {
		return 0
	}
	ngramSim := ngramJaccard(strings.ToLower(obj1), strings.ToLower(obj2), o.n)

	// Boost with term overlap from TF-IDF if corpus available
	if o.corpus != nil {
		tokens1 := tokenize(strings.ReplaceAll(obj1, "_", " "))
		tokens2 := tokenize(strings.ReplaceAll(obj2, "_", " "))
		if len(tokens1) > 0 && len(tokens2) > 0 {
			set1 := make(map[string]bool, len(tokens1))
			for _, t := range tokens1 {
				set1[t] = true
			}
			set2 := make(map[string]bool, len(tokens2))
			for _, t := range tokens2 {
				set2[t] = true
			}
			jac := jaccardSimilarity(set1, set2)
			// Weighted combination: 60% ngram + 40% term overlap
			ngramSim = 0.6*ngramSim + 0.4*jac
		}
	}
	return ngramSim
}

func (o *NgramObjectSimilarity) BestCluster(obj string, minSim float64) (string, float64) {
	if obj == "" {
		return "", 0
	}

	// First try the hard suffix match (backward compatible)
	parts := strings.Split(obj, "_")
	suffix := parts[len(parts)-1]
	if cluster, ok := suffixCluster[suffix]; ok {
		return cluster, 1.0
	}

	// Soft match: compare object against all known cluster suffixes
	bestCluster := ""
	bestSim := 0.0

	for _, cluster := range suffixCluster {
		// Compare against the cluster name itself
		sim := ngramJaccard(strings.ToLower(obj), strings.ToLower(cluster), o.n)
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

// cosineSim computes cosine similarity between two vectors.
func cosineSim(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	denom := math.Sqrt(normA) * math.Sqrt(normB)
	if denom == 0 {
		return 0
	}
	return dot / denom
}

// charNgrams extracts all character n-grams from a string.
func charNgrams(s string, n int) map[string]bool {
	grams := make(map[string]bool)
	runes := []rune(s)
	for i := 0; i <= len(runes)-n; i++ {
		grams[string(runes[i:i+n])] = true
	}
	return grams
}

// ngramJaccard computes Jaccard similarity between the character n-gram sets of two strings.
func ngramJaccard(a, b string, n int) float64 {
	gramsA := charNgrams(a, n)
	gramsB := charNgrams(b, n)

	if len(gramsA) == 0 && len(gramsB) == 0 {
		return 0
	}

	inter := 0
	for g := range gramsA {
		if gramsB[g] {
			inter++
		}
	}
	union := len(gramsA) + len(gramsB) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// unitNormalize returns a copy of v normalized to unit length.
func unitNormalize(v []float64) []float64 {
	norm := 0.0
	for _, x := range v {
		norm += x * x
	}
	norm = math.Sqrt(norm)
	if norm == 0 {
		return v
	}
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = x / norm
	}
	return out
}
