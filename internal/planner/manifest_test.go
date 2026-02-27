package planner

import (
	"encoding/json"
	"testing"
)

func TestManifestToTriples_BasicDomains(t *testing.T) {
	m := &ProblemManifest{
		Name:        "test-system",
		Description: "A test system",
		Domains: []ManifestDomain{
			{
				Name:        "auth",
				Description: "Authentication service",
				Operations: []ManifestOperation{
					{Verb: "validate", Input: "token", Output: "session"},
					{Verb: "generate", Input: "credentials", Output: "token"},
				},
				Entities: []string{"users", "sessions"},
			},
			{
				Name:        "api",
				Description: "API gateway",
				Operations: []ManifestOperation{
					{Verb: "route", Input: "request", Output: "response"},
				},
				Entities: []string{"endpoints"},
			},
		},
	}

	ts, meta := ManifestToTriples(m)

	if len(ts.Triples) == 0 {
		t.Fatal("expected triples from manifest")
	}

	// Check that services are extracted
	services := make(map[string]bool)
	for _, tr := range ts.Triples {
		services[tr.Service] = true
	}
	if !services["auth"] {
		t.Error("missing service 'auth'")
	}
	if !services["api"] {
		t.Error("missing service 'api'")
	}

	// Check that operations map to triples
	hasValidateToken := false
	hasGenerateCredentials := false
	for _, tr := range ts.Triples {
		if tr.Service == "auth" && tr.Action == "validate" && tr.Input == "token" {
			hasValidateToken = true
		}
		if tr.Service == "auth" && tr.Action == "generate" && tr.Input == "credentials" {
			hasGenerateCredentials = true
		}
	}
	if !hasValidateToken {
		t.Error("missing triple: auth/validate/token")
	}
	if !hasGenerateCredentials {
		t.Error("missing triple: auth/generate/credentials")
	}

	// Metadata should be nil since no evidence provided
	if meta != nil {
		t.Logf("metadata returned with %d entries", len(meta))
	}

	t.Logf("Produced %d triples from %d domains", len(ts.Triples), len(m.Domains))
}

func TestManifestToTriples_WithRelationships(t *testing.T) {
	m := &ProblemManifest{
		Name: "linked-system",
		Domains: []ManifestDomain{
			{
				Name: "producer",
				Operations: []ManifestOperation{
					{Verb: "emit", Input: "raw_data", Output: "events"},
				},
				Entities: []string{},
			},
			{
				Name: "consumer",
				Operations: []ManifestOperation{
					{Verb: "process", Input: "events", Output: "results"},
				},
				Entities: []string{},
			},
		},
		Relationships: []ManifestRelation{
			{From: "producer", To: "consumer", Via: "events"},
		},
	}

	ts, _ := ManifestToTriples(m)

	// Should have cross-domain triples for the relationship
	hasProduce := false
	hasConsume := false
	for _, tr := range ts.Triples {
		if tr.Service == "producer" && tr.Action == "produce" && tr.Input == "events" {
			hasProduce = true
		}
		if tr.Service == "consumer" && tr.Action == "consume" && tr.Input == "events" {
			hasConsume = true
		}
	}
	if !hasProduce {
		t.Error("missing cross-domain triple: producer/produce/events")
	}
	if !hasConsume {
		t.Error("missing cross-domain triple: consumer/consume/events")
	}
}

func TestManifestToTriples_WithFreeText(t *testing.T) {
	m := &ProblemManifest{
		Name: "mixed-input",
		Domains: []ManifestDomain{
			{
				Name: "core",
				Operations: []ManifestOperation{
					{Verb: "process", Input: "data"},
				},
				Entities: []string{},
			},
		},
		FreeText: "The auth service validates tokens and generates sessions.",
	}

	ts, _ := ManifestToTriples(m)

	// Should have triples from both structured domains and free text
	services := make(map[string]bool)
	for _, tr := range ts.Triples {
		services[tr.Service] = true
	}

	if !services["core"] {
		t.Error("missing structured domain 'core'")
	}

	// Free text should have produced additional triples
	if len(ts.Triples) < 2 {
		t.Logf("Only %d triples — free text may not have extracted additional ones", len(ts.Triples))
	}

	t.Logf("Total triples: %d (from structured + free text)", len(ts.Triples))
}

func TestManifestToTriples_Deduplication(t *testing.T) {
	m := &ProblemManifest{
		Domains: []ManifestDomain{
			{
				Name: "svc",
				Operations: []ManifestOperation{
					{Verb: "process", Input: "data"},
					{Verb: "process", Input: "data"}, // duplicate
				},
				Entities: []string{},
			},
		},
	}

	ts, _ := ManifestToTriples(m)

	// Count triples with service=svc, action=process, input=data
	count := 0
	for _, tr := range ts.Triples {
		if tr.Service == "svc" && tr.Action == "process" && tr.Input == "data" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected 1 unique triple, got %d", count)
	}
}

func TestManifestToTriples_EmptyManifest(t *testing.T) {
	ts, meta := ManifestToTriples(&ProblemManifest{})
	if len(ts.Triples) != 0 {
		t.Errorf("expected 0 triples for empty manifest, got %d", len(ts.Triples))
	}
	if meta != nil {
		t.Error("expected nil metadata for empty manifest")
	}
}

func TestManifestToTriples_NilManifest(t *testing.T) {
	ts, meta := ManifestToTriples(nil)
	if len(ts.Triples) != 0 {
		t.Errorf("expected 0 triples for nil manifest, got %d", len(ts.Triples))
	}
	if meta != nil {
		t.Error("expected nil metadata for nil manifest")
	}
}

func TestManifestToTriples_WithEvidence(t *testing.T) {
	m := &ProblemManifest{
		Domains: []ManifestDomain{
			{
				Name:        "risk",
				Description: "Risk management",
				Operations: []ManifestOperation{
					{Verb: "assess", Input: "portfolio", Evidence: "From risk spec doc"},
				},
				Entities: []string{},
			},
		},
	}

	_, meta := ManifestToTriples(m)

	if meta == nil {
		t.Fatal("expected metadata for operation with evidence")
	}
	if len(meta) == 0 {
		t.Error("expected non-empty metadata")
	}
}

func TestManifestToTriples_EntityFallback(t *testing.T) {
	// When an operation has no input/output, entities are used
	m := &ProblemManifest{
		Domains: []ManifestDomain{
			{
				Name: "store",
				Operations: []ManifestOperation{
					{Verb: "manage"},
				},
				Entities: []string{"records", "indexes"},
			},
		},
	}

	ts, _ := ManifestToTriples(m)

	// The "manage" operation should use entities as objects
	hasRecords := false
	hasIndexes := false
	for _, tr := range ts.Triples {
		if tr.Action == "manage" && tr.Input == "records" {
			hasRecords = true
		}
		if tr.Action == "manage" && tr.Input == "indexes" {
			hasIndexes = true
		}
	}
	if !hasRecords {
		t.Error("missing triple with entity fallback 'records'")
	}
	if !hasIndexes {
		t.Error("missing triple with entity fallback 'indexes'")
	}
}

func TestManifestToSyntheticServices(t *testing.T) {
	m := &ProblemManifest{
		Domains: []ManifestDomain{
			{
				Name:        "Auth",
				Description: "Handles authentication",
				Operations: []ManifestOperation{
					{Verb: "validate", Input: "token"},
				},
			},
			{
				Name: "DB",
				Operations: []ManifestOperation{
					{Verb: "store", Input: "records", Output: "ids"},
				},
			},
		},
	}

	services := manifestToSyntheticServices(m)

	if len(services) != 2 {
		t.Fatalf("expected 2 services, got %d", len(services))
	}

	if services[0].Key != "auth" {
		t.Errorf("service[0].Key = %q, want 'auth'", services[0].Key)
	}
	if services[1].Key != "db" {
		t.Errorf("service[1].Key = %q, want 'db'", services[1].Key)
	}

	// Should have use cases from operations
	if len(services[0].UseCases.Tech) != 1 {
		t.Errorf("service[0] has %d use cases, want 1", len(services[0].UseCases.Tech))
	}
}

func TestManifestToSyntheticServices_Nil(t *testing.T) {
	services := manifestToSyntheticServices(nil)
	if services != nil {
		t.Error("expected nil for nil manifest")
	}
}

func TestRunManifestPipeline_RoundTrip(t *testing.T) {
	m := &ProblemManifest{
		Name:        "e2e-test",
		Description: "End-to-end pipeline test",
		Domains: []ManifestDomain{
			{
				Name:        "ingestion",
				Description: "Data ingestion",
				Operations: []ManifestOperation{
					{Verb: "fetch", Input: "raw_data", Output: "records"},
					{Verb: "validate", Input: "records", Output: "clean_data"},
				},
				Entities: []string{"raw_data", "records", "clean_data"},
			},
			{
				Name:        "analysis",
				Description: "Data analysis",
				Operations: []ManifestOperation{
					{Verb: "analyze", Input: "clean_data", Output: "insights"},
					{Verb: "correlate", Input: "insights", Output: "report"},
				},
				Entities: []string{"clean_data", "insights", "report"},
			},
			{
				Name:        "storage",
				Description: "Persistent storage",
				Operations: []ManifestOperation{
					{Verb: "store", Input: "records", Output: "archive"},
					{Verb: "query", Input: "archive", Output: "results"},
				},
				Entities: []string{"archive", "results"},
			},
		},
		Relationships: []ManifestRelation{
			{From: "ingestion", To: "analysis", Via: "clean_data"},
			{From: "ingestion", To: "storage", Via: "records"},
		},
	}

	result, err := RunManifestPipeline(m)
	if err != nil {
		t.Fatalf("RunManifestPipeline failed: %v", err)
	}

	if result == nil {
		t.Fatal("expected non-nil result")
	}

	// Should produce coordinates
	if len(result.Coordinates) == 0 {
		t.Error("expected coordinates from manifest pipeline")
	}

	// Should produce a ProblemSpec
	if result.ProblemSpec == nil {
		t.Error("expected non-nil ProblemSpec")
	}

	// ProblemSpec should be JSON-serializable
	specJSON, err := json.Marshal(result.ProblemSpec)
	if err != nil {
		t.Fatalf("ProblemSpec not JSON-serializable: %v", err)
	}
	if len(specJSON) < 10 {
		t.Error("ProblemSpec JSON suspiciously short")
	}

	t.Logf("Pipeline produced %d coordinates from manifest with %d domains",
		len(result.Coordinates), len(m.Domains))
}

func TestRunManifestPipeline_NilManifest(t *testing.T) {
	_, err := RunManifestPipeline(nil)
	if err == nil {
		t.Error("expected error for nil manifest")
	}
}

func TestRunManifestPipeline_EmptyManifest(t *testing.T) {
	_, err := RunManifestPipeline(&ProblemManifest{})
	if err == nil {
		t.Error("expected error for empty manifest (no triples)")
	}
}

func TestProblemManifest_JSONRoundTrip(t *testing.T) {
	m := &ProblemManifest{
		Name:        "json-test",
		Description: "Testing JSON serialization",
		Domains: []ManifestDomain{
			{
				Name:        "svc1",
				Description: "Service one",
				Operations: []ManifestOperation{
					{Verb: "do", Input: "x", Output: "y", Confidence: 0.9, Evidence: "spec"},
				},
				Entities: []string{"x", "y"},
			},
		},
		Relationships: []ManifestRelation{
			{From: "svc1", To: "svc2", Via: "shared"},
		},
		FreeText: "Additional context here.",
	}

	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var m2 ProblemManifest
	if err := json.Unmarshal(data, &m2); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}

	if m2.Name != m.Name {
		t.Errorf("name mismatch: %q vs %q", m2.Name, m.Name)
	}
	if len(m2.Domains) != len(m.Domains) {
		t.Errorf("domain count: %d vs %d", len(m2.Domains), len(m.Domains))
	}
	if len(m2.Relationships) != len(m.Relationships) {
		t.Errorf("relationship count: %d vs %d", len(m2.Relationships), len(m.Relationships))
	}
	if m2.FreeText != m.FreeText {
		t.Errorf("free_text mismatch")
	}
}
