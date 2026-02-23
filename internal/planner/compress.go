package planner

import (
	"math"
	"sort"
	"strings"
)

// verbCanon maps extracted verbs to canonical action categories.
// Unknown verbs pass through unchanged.
var verbCanon = map[string]string{
	// acquire — observation, retrieval, connection
	"extract":     "acquire",
	"fetch":       "acquire",
	"ingest":      "acquire",
	"load":        "acquire",
	"collect":     "acquire",
	"detect":      "acquire",
	"capture":     "acquire",
	"scan":        "acquire",
	"monitor":     "acquire",
	"trace":       "acquire",
	"query":       "acquire",
	"connect":     "acquire",
	"discover":    "acquire",
	"login":       "acquire",
	"init":        "acquire",
	"tap":         "acquire",
	"pull":        "acquire",
	"receive":     "acquire",

	// transform — analysis, computation, validation
	"analyze":     "transform",
	"compute":     "transform",
	"score":       "transform",
	"evaluate":    "transform",
	"correlate":   "transform",
	"assess":      "transform",
	"classify":    "transform",
	"investigate": "transform",
	"simulate":    "transform",
	"stress":      "transform",
	"decode":      "transform",
	"confirm":     "transform",
	"reconstruct": "transform",
	"validate":    "transform",

	// enrich — linking, building, augmentation
	"enrich":    "enrich",
	"map":       "enrich",
	"integrate": "enrich",
	"link":      "enrich",
	"implement": "enrich",

	// aggregate
	"aggregate": "aggregate",

	// persist — recording, registration
	"store":    "persist",
	"register": "persist",

	// deliver — output, execution, deployment
	"deliver":  "deliver",
	"generate": "deliver",
	"emit":     "deliver",
	"deploy":   "deliver",
	"report":   "deliver",
	"trade":    "deliver",
	"call":     "deliver",
	"build":    "deliver",
	"send":     "deliver",
}

// suffixCluster maps the last underscore-delimited token of an object name
// to a morphological cluster. Unmapped suffixes pass through as-is.
var suffixCluster = map[string]string{
	// Structure types
	"graph": "structure", "dag": "structure", "map": "structure",
	// Report/analysis outputs
	"report": "report", "analysis": "report", "reports": "report", "reporting": "report",
	// Persistent stores
	"base": "store", "database": "store", "registries": "store",
	"registry": "store", "keyring": "store",
	// Raw data sources
	"feeds": "source", "captures": "source", "manifests": "source", "filings": "source",
	// Quantitative measures
	"assessments": "measure", "estimates": "measure", "rankings": "measure",
	"metrics": "measure", "measurements": "measure", "scores": "measure",
	// Analytical findings
	"factors": "finding", "causes": "finding",
	"anomalies": "finding", "counterfactuals": "finding",
	// Entity-like objects
	"profiles": "entity", "entities": "entity", "tokens": "entity",
	// Pass-through categories (mapped for explicitness)
	"vulnerabilities": "vulnerability", "sequences": "sequence",
	"interfaces": "interface",
	// Operational categories (from structured extraction)
	"monitoring": "monitor", "scanning": "scan", "ingestion": "ingest",
	"compliance": "compliance", "optimization": "optimization",
	"validation": "validation", "modeling": "model",
	"investigation": "investigation", "reconstruction": "reconstruction",
	"protection": "protection", "intelligence": "intelligence",
	"recommendations": "recommendation", "tracking": "tracking",
	"deployment": "deployment", "deployments": "deployment",
	// Action-noun suffixes (single-word objects from features/steps)
	"deploy": "deployment", "import": "ingest", "export": "report",
	"research": "investigation", "scenarios": "model", "rules": "compliance",
	"network": "structure", "acceleration": "optimization",
	"scaling": "scaling", "auto-scaling": "scaling",
	"alerts": "alert", "alert": "alert",
	"gate": "validation", "checks": "validation",
}

// canonicalAction returns the canonical verb for a given action.
// Unknown actions pass through unchanged.
func canonicalAction(action string) string {
	if c, ok := verbCanon[action]; ok {
		return c
	}
	return action
}

// clusterObject returns the morphological cluster for an object name.
// It extracts the last underscore-delimited token and looks it up in suffixCluster.
// Unmapped suffixes return the original object name unchanged.
func clusterObject(obj string) string {
	if obj == "" {
		return ""
	}
	parts := strings.Split(obj, "_")
	suffix := parts[len(parts)-1]
	if cluster, ok := suffixCluster[suffix]; ok {
		return cluster
	}
	return obj
}

// CompressTriples canonicalizes actions and clusters objects, then deduplicates.
// If multiple raw triples map to the same (Service, Action, Input, Output) cell,
// the highest confidence is kept. The input TripleSet is not mutated.
func CompressTriples(ts *TripleSet) *TripleSet {
	type cellKey struct {
		Service string
		Action  string
		Input   string
		Output  string
	}

	best := make(map[cellKey]Triple)

	for _, t := range ts.Triples {
		compressed := Triple{
			Input:      clusterObject(t.Input),
			Action:     canonicalAction(t.Action),
			Output:     clusterObject(t.Output),
			Service:    t.Service,
			Evidence:   t.Evidence,
			Confidence: t.Confidence,
		}

		key := cellKey{
			Service: compressed.Service,
			Action:  compressed.Action,
			Input:   compressed.Input,
			Output:  compressed.Output,
		}

		if existing, ok := best[key]; !ok || compressed.Confidence > existing.Confidence {
			best[key] = compressed
		}
	}

	// Collect and sort for determinism
	triples := make([]Triple, 0, len(best))
	for _, t := range best {
		triples = append(triples, t)
	}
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

// CompressTriplesSoft uses embedding-based similarity for soft verb/object canonicalization.
// Unlike CompressTriples which uses hard lookup maps, this version:
//   - Maps verbs via VerbEmbedding.BestCanon() — similarity modulates confidence
//   - Maps objects via ObjectSimilarity.BestCluster() — similarity modulates confidence
//   - Deduplicates via sum-with-decay instead of max (captures multiplicity)
//
// The input TripleSet is not mutated.
func CompressTriplesSoft(ts *TripleSet, verbs VerbEmbedding, objects ObjectSimilarity) *TripleSet {
	type cellKey struct {
		Service string
		Action  string
		Input   string
		Output  string
	}

	// Collect all triples per cell (no dedup yet — need ordering for decay)
	cellTriples := make(map[cellKey][]Triple)

	for _, t := range ts.Triples {
		action := t.Action
		conf := t.Confidence
		if conf <= 0 {
			conf = 1.0
		}

		// Soft verb canonicalization: try embedding first, fall back to hard map
		if canon, sim := verbs.BestCanon(action, 0.4); canon != "" {
			action = canon
			conf *= sim // Similarity modulates confidence
		} else if canon := canonicalAction(action); canon != action {
			action = canon // Hard map fallback — full confidence
		}

		// Soft object clustering
		inputObj := t.Input
		if cluster, sim := objects.BestCluster(t.Input, 0.4); cluster != "" {
			inputObj = cluster
			conf *= sim
		}
		outputObj := t.Output
		if cluster, sim := objects.BestCluster(t.Output, 0.4); cluster != "" {
			outputObj = cluster
			conf *= sim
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

	// Aggregate: sum with decay factor (captures multiplicity with diminishing returns)
	// T[cell] = sum_i(conf_i * decay^i) where triples are sorted by descending confidence
	const decay = 0.7

	var triples []Triple
	for _, group := range cellTriples {
		// Sort by descending confidence so highest-confidence triple is first
		sort.Slice(group, func(i, j int) bool {
			return group[i].Confidence > group[j].Confidence
		})

		aggregated := group[0] // Take the best triple's metadata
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
