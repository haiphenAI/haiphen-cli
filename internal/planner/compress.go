package planner

import (
	"sort"
	"strings"
)

// verbCanon maps extracted verbs to canonical action categories.
// Unknown verbs pass through unchanged.
var verbCanon = map[string]string{
	"extract":   "acquire",
	"fetch":     "acquire",
	"ingest":    "acquire",
	"load":      "acquire",
	"collect":   "acquire",
	"detect":    "acquire",

	"analyze":   "transform",
	"compute":   "transform",
	"score":     "transform",
	"evaluate":  "transform",
	"correlate": "transform",

	"enrich":    "enrich",
	"map":       "enrich",

	"aggregate": "aggregate",

	"store":     "persist",

	"deliver":   "deliver",
	"generate":  "deliver",
}

// suffixCluster maps the last underscore-delimited token of an object name
// to a morphological cluster. Unmapped suffixes pass through as-is.
var suffixCluster = map[string]string{
	// Structure types
	"graph": "structure", "dag": "structure", "map": "structure",
	// Report/analysis outputs
	"report": "report", "analysis": "report",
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
