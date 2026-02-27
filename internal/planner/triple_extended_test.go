package planner

import (
	"strings"
	"testing"
)

func TestStemGerund(t *testing.T) {
	tests := []struct{ input, want string }{
		{"monitoring", "monitor"},
		{"scanning", "scan"},
		{"analyzing", "analyze"},
		{"processing", "process"},
		{"tracking", "track"},
		{"detecting", "detect"},
		{"computing", "compute"},
		{"scoring", "score"},
		{"aggregating", "aggregate"},
		{"filtering", "filter"},
		{"building", "build"},
		{"creating", "create"},
		{"generating", "generate"},
		{"delivering", "deliver"},
	}
	for _, tt := range tests {
		got := stemGerund(tt.input)
		if got != tt.want {
			t.Errorf("stemGerund(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestStemThirdPerson(t *testing.T) {
	tests := []struct{ input, want string }{
		{"monitors", "monitor"},
		{"analyzes", "analyze"},
		{"detects", "detect"},
		{"processes", "process"},
		{"enriches", "enrich"},
		{"classifies", "classify"},
		{"generates", "generate"},
		{"scans", "scan"},
		{"tracks", "track"},
	}
	for _, tt := range tests {
		got := stemThirdPerson(tt.input)
		if got != tt.want {
			t.Errorf("stemThirdPerson(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestStemPastParticiple(t *testing.T) {
	tests := []struct{ input, want string }{
		{"enriched", "enrich"},
		{"analyzed", "analyze"},
		{"processed", "process"},
		{"detected", "detect"},
		{"tracked", "track"},
		{"monitored", "monitor"},
		{"computed", "compute"},
	}
	for _, tt := range tests {
		got := stemPastParticiple(tt.input)
		if got != tt.want {
			t.Errorf("stemPastParticiple(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestPassiveVoiceExtraction(t *testing.T) {
	text := "Market data is enriched by the analytics pipeline"
	triples := ExtractExtendedTriples(text, "test_svc")

	found := false
	for _, tr := range triples {
		if tr.Action == "enrich" {
			found = true
			if tr.Confidence != 0.85 {
				t.Errorf("passive voice confidence = %.2f, want 0.85", tr.Confidence)
			}
		}
	}
	if !found {
		t.Errorf("passive voice pattern did not extract 'enrich' from: %s\nGot: %+v", text, triples)
	}
}

func TestCompoundSentenceExtraction(t *testing.T) {
	text := "analyze risk and generate reports"
	triples := ExtractExtendedTriples(text, "test_svc")

	actions := map[string]bool{}
	for _, tr := range triples {
		actions[tr.Action] = true
	}
	if !actions["analyze"] || !actions["generate"] {
		t.Errorf("compound pattern should produce 'analyze' and 'generate', got actions: %v", actions)
	}
}

func TestGerundExtraction(t *testing.T) {
	text := "monitoring network traffic for anomalies"
	triples := ExtractExtendedTriples(text, "test_svc")

	found := false
	for _, tr := range triples {
		if tr.Action == "monitor" {
			found = true
			if tr.Confidence != 0.75 {
				t.Errorf("gerund confidence = %.2f, want 0.75", tr.Confidence)
			}
		}
	}
	if !found {
		t.Errorf("gerund pattern did not extract 'monitor' from: %s\nGot: %+v", text, triples)
	}
}

func TestRelativeClauseExtraction(t *testing.T) {
	text := "a system that monitors traffic patterns"
	triples := ExtractExtendedTriples(text, "test_svc")

	found := false
	for _, tr := range triples {
		if tr.Action == "monitor" {
			found = true
			if tr.Confidence != 0.80 {
				t.Errorf("relative clause confidence = %.2f, want 0.80", tr.Confidence)
			}
		}
	}
	if !found {
		t.Errorf("relative clause pattern did not extract 'monitor' from: %s\nGot: %+v", text, triples)
	}
}

func TestEnumerationExtraction(t *testing.T) {
	text := "supports scanning, monitoring, and alerting"
	triples := ExtractExtendedTriples(text, "test_svc")

	actions := map[string]bool{}
	for _, tr := range triples {
		actions[tr.Action] = true
	}
	if !actions["scan"] {
		t.Errorf("enumeration should produce 'scan', got actions: %v", actions)
	}
	if !actions["monitor"] {
		t.Errorf("enumeration should produce 'monitor', got actions: %v", actions)
	}
}

func TestSplitEnumeration(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"scanning, monitoring, and alerting", 3},
		{"scanning and monitoring", 2},
		{"scanning, monitoring", 2},
		{"just one item", 1},
	}
	for _, tt := range tests {
		got := splitEnumeration(tt.input)
		if len(got) != tt.want {
			t.Errorf("splitEnumeration(%q) = %d items, want %d: %v", tt.input, len(got), tt.want, got)
		}
	}
}

func TestExtendedTriplesDedup(t *testing.T) {
	// Same triple should not appear twice
	text := "monitoring traffic\nmonitoring traffic"
	triples := ExtractExtendedTriples(text, "test_svc")

	count := 0
	for _, tr := range triples {
		if tr.Action == "monitor" {
			count++
		}
	}
	if count > 1 {
		t.Errorf("expected dedup, got %d 'monitor' triples", count)
	}
}

func TestMergeSelectiveStructured(t *testing.T) {
	regex := &TripleSet{
		Triples: []Triple{
			{Service: "svc_a", Action: "fetch", Input: "data", Output: "result"},
			{Service: "svc_b", Action: "analyze", Input: "result", Output: "report"},
		},
	}
	regex.computeDimensions()

	structured := &TripleSet{
		Triples: []Triple{
			// This should be filtered: (fetch → acquire canon) already exists for svc_a
			{Service: "svc_a", Action: "extract", Input: "raw", Output: "data"},
			// This should be kept: svc_a has no "deliver" canon triple
			{Service: "svc_a", Action: "generate", Input: "data", Output: "output"},
			// This should be kept: svc_c is entirely new
			{Service: "svc_c", Action: "store", Input: "output", Output: "db"},
		},
	}
	structured.computeDimensions()

	merged := MergeSelectiveStructured(regex, structured)

	if len(merged.Triples) < 3 {
		t.Errorf("expected at least 3 triples (2 regex + novel structured), got %d", len(merged.Triples))
	}

	// Check that the duplicate (fetch/extract → acquire for svc_a) was filtered
	acquireCountSvcA := 0
	for _, tr := range merged.Triples {
		if tr.Service == "svc_a" && canonicalAction(tr.Action) == "acquire" {
			acquireCountSvcA++
		}
	}
	if acquireCountSvcA > 1 {
		t.Errorf("expected at most 1 'acquire' triple for svc_a, got %d", acquireCountSvcA)
	}
}

func TestMergeSelectiveStructured_NilInputs(t *testing.T) {
	regex := &TripleSet{Triples: []Triple{{Service: "a", Action: "fetch"}}}
	regex.computeDimensions()

	// nil structured → return regex unchanged
	result := MergeSelectiveStructured(regex, nil)
	if len(result.Triples) != 1 {
		t.Errorf("nil structured should return regex, got %d triples", len(result.Triples))
	}

	// nil regex → return structured
	structured := &TripleSet{Triples: []Triple{{Service: "b", Action: "store"}}}
	structured.computeDimensions()
	result = MergeSelectiveStructured(nil, structured)
	if len(result.Triples) != 1 {
		t.Errorf("nil regex should return structured, got %d triples", len(result.Triples))
	}
}

func TestExtendedPatternsMultiLine(t *testing.T) {
	text := strings.Join([]string{
		"Market data is analyzed by the risk engine",
		"Track positions and generate daily reports",
		"a module that detects anomalies in the feed",
		"provides monitoring, alerting, and reporting",
	}, "\n")

	triples := ExtractExtendedTriples(text, "multi_svc")
	if len(triples) < 4 {
		t.Errorf("expected at least 4 triples from multi-line text, got %d", len(triples))
		for _, tr := range triples {
			t.Logf("  %s: %s → %s (%.2f)", tr.Action, tr.Input, tr.Output, tr.Confidence)
		}
	}
}

func TestExtendedPatternsNoFalsePositives(t *testing.T) {
	// Plain text with no action verbs should produce no triples
	text := "The quick brown fox jumps over the lazy dog"
	triples := ExtractExtendedTriples(text, "test_svc")
	if len(triples) != 0 {
		t.Errorf("expected 0 triples from non-action text, got %d", len(triples))
		for _, tr := range triples {
			t.Logf("  %s: %s → %s", tr.Action, tr.Input, tr.Output)
		}
	}
}
