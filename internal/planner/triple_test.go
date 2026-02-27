package planner

import (
	"strings"
	"testing"
)

func TestExtractTriples_VerbObjFrom(t *testing.T) {
	text := "Ingest market data from Yahoo Finance"
	ts := ExtractTriples(text, "data_service")

	if len(ts.Triples) == 0 {
		t.Fatal("expected at least 1 triple")
	}
	tr := ts.Triples[0]
	if tr.Action != "ingest" {
		t.Errorf("action = %q, want %q", tr.Action, "ingest")
	}
	if tr.Input != "yahoo_finance" {
		t.Errorf("input = %q, want %q", tr.Input, "yahoo_finance")
	}
	if tr.Output != "market_data" {
		t.Errorf("output = %q, want %q", tr.Output, "market_data")
	}
	if tr.Service != "data_service" {
		t.Errorf("service = %q, want %q", tr.Service, "data_service")
	}
}

func TestExtractTriples_ProcessInto(t *testing.T) {
	text := "transform raw filings into risk scores"
	ts := ExtractTriples(text, "risk")

	if len(ts.Triples) == 0 {
		t.Fatal("expected at least 1 triple")
	}
	tr := ts.Triples[0]
	if tr.Action != "transform" {
		t.Errorf("action = %q, want %q", tr.Action, "transform")
	}
	if tr.Input != "raw_filings" {
		t.Errorf("input = %q, want %q", tr.Input, "raw_filings")
	}
	if tr.Output != "risk_scores" {
		t.Errorf("output = %q, want %q", tr.Output, "risk_scores")
	}
}

func TestExtractTriples_StoreIn(t *testing.T) {
	text := "store enriched entities in knowledge graph"
	ts := ExtractTriples(text, "graph")

	if len(ts.Triples) == 0 {
		t.Fatal("expected at least 1 triple")
	}
	tr := ts.Triples[0]
	if tr.Action != "store" {
		t.Errorf("action = %q, want %q", tr.Action, "store")
	}
	if tr.Input != "enriched_entities" {
		t.Errorf("input = %q, want %q", tr.Input, "enriched_entities")
	}
	if tr.Output != "knowledge_graph" {
		t.Errorf("output = %q, want %q", tr.Output, "knowledge_graph")
	}
}

func TestExtractTriples_StepPattern(t *testing.T) {
	text := `1. fetch options chains
2. compute greeks
3. evaluate arbitrage signals`
	ts := ExtractTriples(text, "engine")

	if len(ts.Triples) < 3 {
		t.Fatalf("got %d triples, want >= 3", len(ts.Triples))
	}

	// Verify chaining: output of step 1 → input of step 2
	if ts.Triples[1].Input != ts.Triples[0].Output {
		t.Errorf("step 2 input = %q, want %q (chained from step 1 output)",
			ts.Triples[1].Input, ts.Triples[0].Output)
	}
	if ts.Triples[2].Input != ts.Triples[1].Output {
		t.Errorf("step 3 input = %q, want %q (chained from step 2 output)",
			ts.Triples[2].Input, ts.Triples[1].Output)
	}
}

func TestExtractTriplesMultiService(t *testing.T) {
	text := `graph:
extract entities from SEC filings
enrich entities into entity profiles

risk:
analyze entity profiles into risk scores
compute risk scores into risk report`

	ts := ExtractTriplesMultiService(text)

	if len(ts.Services) < 2 {
		t.Errorf("got %d services, want >= 2: %v", len(ts.Services), ts.Services)
	}

	hasGraph := false
	hasRisk := false
	for _, s := range ts.Services {
		if s == "graph" {
			hasGraph = true
		}
		if s == "risk" {
			hasRisk = true
		}
	}
	if !hasGraph {
		t.Error("missing service 'graph'")
	}
	if !hasRisk {
		t.Error("missing service 'risk'")
	}

	// Verify cross-service object linkage: graph produces "entity_profiles", risk consumes it
	graphOutputs := make(map[string]bool)
	riskInputs := make(map[string]bool)
	for _, tr := range ts.Triples {
		if tr.Service == "graph" && tr.Output != "" {
			graphOutputs[tr.Output] = true
		}
		if tr.Service == "risk" && tr.Input != "" {
			riskInputs[tr.Input] = true
		}
	}
	if !graphOutputs["entity_profiles"] {
		t.Error("graph should output entity_profiles")
	}
	if !riskInputs["entity_profiles"] {
		t.Error("risk should consume entity_profiles")
	}
}

func TestComputeDimensions(t *testing.T) {
	text := `ingest data from source
transform data into results
store results in cache`
	ts := ExtractTriples(text, "svc")

	if len(ts.Objects) == 0 {
		t.Fatal("objects should not be empty")
	}
	if len(ts.Actions) == 0 {
		t.Fatal("actions should not be empty")
	}
	if len(ts.Services) != 1 || ts.Services[0] != "svc" {
		t.Errorf("services = %v, want [svc]", ts.Services)
	}
}

func TestNorm(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"  hello world  ", "hello_world"},
		{"data.", "data"},
		{"risk scores,", "risk_scores"},
		{"A  B   C", "a_b_c"},
	}
	for _, tt := range tests {
		got := norm(tt.in)
		if got != tt.want {
			t.Errorf("norm(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestFallbackExtraction(t *testing.T) {
	// Text with no high-confidence patterns should fall back to general action extraction
	text := "monitor network traffic and detect anomalies"
	ts := ExtractTriples(text, "network")

	if len(ts.Triples) == 0 {
		t.Fatal("fallback extraction should produce triples")
	}

	actions := make(map[string]bool)
	for _, tr := range ts.Triples {
		actions[strings.ToLower(tr.Action)] = true
	}
	if !actions["monitor"] && !actions["detect"] {
		t.Errorf("expected monitor or detect in actions, got %v", actions)
	}
}

func TestNormalizeObjects_StripArticles(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Input: "the_risk_model", Action: "evaluate", Output: "a_report"},
		},
	}
	normalizeObjects(ts)
	if ts.Triples[0].Input != "risk_model" {
		t.Errorf("Input = %q, want %q", ts.Triples[0].Input, "risk_model")
	}
	if ts.Triples[0].Output != "report" {
		t.Errorf("Output = %q, want %q", ts.Triples[0].Output, "report")
	}
}

func TestNormalizeObjects_TruncateLong(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Input: "pre_deployment_security_gate_validation_check", Action: "run"},
		},
	}
	normalizeObjects(ts)
	// 6 words → last 3 = "gate_validation_check"
	if ts.Triples[0].Input != "gate_validation_check" {
		t.Errorf("Input = %q, want %q", ts.Triples[0].Input, "gate_validation_check")
	}
}

func TestNormalizeObjects_PreservesShort(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Input: "api_key", Action: "fetch", Output: "token"},
		},
	}
	normalizeObjects(ts)
	if ts.Triples[0].Input != "api_key" {
		t.Errorf("Input = %q, want %q", ts.Triples[0].Input, "api_key")
	}
	if ts.Triples[0].Output != "token" {
		t.Errorf("Output = %q, want %q", ts.Triples[0].Output, "token")
	}
}

func TestNormalizeObjects_RecomputesDimensions(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Input: "the_old_name", Action: "process", Output: "the_old_name", Service: "svc"},
		},
	}
	ts.computeDimensions()
	oldObjs := len(ts.Objects)
	normalizeObjects(ts)

	// After normalization, "the_old_name" → "old_name" (both input and output)
	if ts.Triples[0].Input != "old_name" {
		t.Errorf("Input = %q, want %q", ts.Triples[0].Input, "old_name")
	}
	// Objects slice should be refreshed
	if len(ts.Objects) == 0 {
		t.Error("Objects should not be empty after normalization")
	}
	t.Logf("objects before=%d, after=%d: %v", oldObjs, len(ts.Objects), ts.Objects)
}
