package planner

import (
	"testing"
)

func TestCanonicalAction(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"extract", "acquire"},
		{"fetch", "acquire"},
		{"ingest", "acquire"},
		{"load", "acquire"},
		{"collect", "acquire"},
		{"detect", "acquire"},
		{"analyze", "transform"},
		{"compute", "transform"},
		{"score", "transform"},
		{"evaluate", "transform"},
		{"correlate", "transform"},
		{"enrich", "enrich"},
		{"map", "enrich"},
		{"aggregate", "aggregate"},
		{"store", "persist"},
		{"deliver", "deliver"},
		{"generate", "deliver"},
		// Unknown verbs pass through
		{"frobnicate", "frobnicate"},
		{"", ""},
	}
	for _, tc := range cases {
		got := canonicalAction(tc.in)
		if got != tc.want {
			t.Errorf("canonicalAction(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestClusterObject(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"security_report", "report"},
		{"causal_dag", "structure"},
		{"dependency_graph", "structure"},
		{"entity_profiles", "entity"},
		{"risk_scores", "measure"},
		{"sec_filings", "source"},
		{"data_feeds", "source"},
		{"credential_keyring", "store"},
		{"threat_anomalies", "finding"},
		{"root_causes", "finding"},
		{"network_vulnerabilities", "vulnerability"},
		{"event_sequences", "sequence"},
		{"api_interfaces", "interface"},
		// Unmapped suffix → pass through original
		{"raw_data", "raw_data"},
		{"something_unknown", "something_unknown"},
		// Empty string
		{"", ""},
		// Single token (no underscore), unmapped
		{"widgets", "widgets"},
	}
	for _, tc := range cases {
		got := clusterObject(tc.in)
		if got != tc.want {
			t.Errorf("clusterObject(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCompressTriples_ReducesDimensions(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Input: "sec_filings", Action: "extract", Output: "raw_entities", Service: "graph", Confidence: 0.9},
			{Input: "raw_entities", Action: "enrich", Output: "entity_profiles", Service: "graph", Confidence: 0.9},
			{Input: "entity_profiles", Action: "analyze", Output: "risk_scores", Service: "risk", Confidence: 0.9},
			{Input: "risk_scores", Action: "compute", Output: "risk_report", Service: "risk", Confidence: 0.85},
			{Input: "entity_profiles", Action: "correlate", Output: "causal_dag", Service: "causal", Confidence: 0.85},
			{Input: "causal_dag", Action: "evaluate", Output: "root_causes", Service: "causal", Confidence: 0.80},
			{Input: "data_feeds", Action: "ingest", Output: "threat_anomalies", Service: "threat", Confidence: 0.90},
			{Input: "threat_anomalies", Action: "score", Output: "risk_rankings", Service: "threat", Confidence: 0.85},
		},
	}
	ts.computeDimensions()

	compressed := CompressTriples(ts)

	if len(compressed.Actions) >= len(ts.Actions) {
		t.Errorf("compressed actions (%d) should be fewer than raw (%d): raw=%v, compressed=%v",
			len(compressed.Actions), len(ts.Actions), ts.Actions, compressed.Actions)
	}
	if len(compressed.Objects) >= len(ts.Objects) {
		t.Errorf("compressed objects (%d) should be fewer than raw (%d): raw=%v, compressed=%v",
			len(compressed.Objects), len(ts.Objects), ts.Objects, compressed.Objects)
	}
	t.Logf("Raw: %d actions, %d objects → Compressed: %d actions, %d objects",
		len(ts.Actions), len(ts.Objects), len(compressed.Actions), len(compressed.Objects))
}

func TestCompressTriples_MaxConfidence(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			// Both map to (graph, acquire, source, entity) after compression
			{Input: "sec_filings", Action: "extract", Output: "raw_entities", Service: "graph", Confidence: 0.70},
			{Input: "sec_filings", Action: "fetch", Output: "raw_entities", Service: "graph", Confidence: 0.95},
		},
	}
	ts.computeDimensions()

	compressed := CompressTriples(ts)

	if len(compressed.Triples) != 1 {
		t.Fatalf("expected 1 deduplicated triple, got %d", len(compressed.Triples))
	}
	if compressed.Triples[0].Confidence != 0.95 {
		t.Errorf("expected max confidence 0.95, got %f", compressed.Triples[0].Confidence)
	}
}

func TestCompressTriples_PreservesServices(t *testing.T) {
	ts := makeTestTriples() // has graph, risk, causal
	compressed := CompressTriples(ts)

	if len(compressed.Services) != len(ts.Services) {
		t.Errorf("service count changed: raw=%d, compressed=%d (raw=%v, compressed=%v)",
			len(ts.Services), len(compressed.Services), ts.Services, compressed.Services)
	}

	svcSet := make(map[string]bool)
	for _, s := range compressed.Services {
		svcSet[s] = true
	}
	for _, s := range ts.Services {
		if !svcSet[s] {
			t.Errorf("service %q lost during compression", s)
		}
	}
}

func TestCompressTriples_Deterministic(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Input: "sec_filings", Action: "extract", Output: "raw_entities", Service: "graph", Confidence: 0.9},
			{Input: "raw_entities", Action: "enrich", Output: "entity_profiles", Service: "graph", Confidence: 0.9},
			{Input: "entity_profiles", Action: "analyze", Output: "risk_scores", Service: "risk", Confidence: 0.9},
			{Input: "entity_profiles", Action: "correlate", Output: "causal_dag", Service: "causal", Confidence: 0.85},
		},
	}
	ts.computeDimensions()

	run1 := CompressTriples(ts)
	run2 := CompressTriples(ts)

	if len(run1.Triples) != len(run2.Triples) {
		t.Fatalf("different triple counts: %d vs %d", len(run1.Triples), len(run2.Triples))
	}

	for i := range run1.Triples {
		a, b := run1.Triples[i], run2.Triples[i]
		if a.Service != b.Service || a.Action != b.Action || a.Input != b.Input || a.Output != b.Output {
			t.Errorf("triple %d differs: %+v vs %+v", i, a, b)
		}
	}
}

func TestCompressedTensorDensityHigher(t *testing.T) {
	// Full multi-service text approximating the haiphen use case
	text := `graph:
extract entities from SEC filings
enrich entities into entity profiles
load data feeds into dependency graph
detect anomalies from event captures

risk:
analyze entity profiles into risk scores
compute risk scores into risk report
evaluate risk rankings into risk analysis
score vulnerability assessments into threat metrics

causal:
correlate entity profiles into causal dag
evaluate causal dag into root causes
aggregate root causes into causal report
map causal factors into dependency graph

secure:
fetch credential keyring from security registries
detect threat anomalies from network captures
score vulnerability assessments into risk estimates
deliver security report to compliance interfaces

intel:
collect threat manifests from data feeds
ingest market filings into entity tokens
generate intelligence report from risk measurements
aggregate risk rankings into composite scores

quant:
compute risk measurements into portfolio metrics
analyze market sequences into risk estimates
evaluate entity profiles into quant rankings
store risk scores into quant database

orchestrator:
load service manifests from config registries
aggregate risk report from risk
aggregate causal report from causal
deliver composite report to compliance interfaces`

	rawTriples := ExtractTriplesMultiService(text)
	compressed := CompressTriples(rawTriples)

	rawTensor := BuildTensor(rawTriples)
	compTensor := BuildWeightedTensor(compressed)

	rawDensity := rawTensor.Density()
	compDensity := compTensor.Density()

	t.Logf("Raw:        %d services × %d actions × %d objects = %d cells, density=%.1f%%",
		rawTensor.DimS, rawTensor.DimA, rawTensor.DimO, len(rawTensor.Data), rawDensity*100)
	t.Logf("Compressed: %d services × %d actions × %d objects = %d cells, density=%.1f%%",
		compTensor.DimS, compTensor.DimA, compTensor.DimO, len(compTensor.Data), compDensity*100)

	if compDensity <= rawDensity {
		t.Errorf("compressed density (%.4f) should be higher than raw density (%.4f)", compDensity, rawDensity)
	}

	// Compressed dimensions should be smaller
	if compTensor.DimA >= rawTensor.DimA {
		t.Errorf("compressed actions (%d) should be fewer than raw (%d)", compTensor.DimA, rawTensor.DimA)
	}
	if compTensor.DimO >= rawTensor.DimO {
		t.Errorf("compressed objects (%d) should be fewer than raw (%d)", compTensor.DimO, rawTensor.DimO)
	}
}
