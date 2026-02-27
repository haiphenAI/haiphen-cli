package planner

import (
	"strings"
	"testing"
)

// helper to build a minimal service for testing
func testService(key string) MissionService {
	return MissionService{
		Key: key,
		Installation: MissionInstallation{
			Tech: MissionInstallPersona{
				Local: MissionInstallTarget{
					Snippet:  "haiphen secure scan --target ./package.json\nhaiphen secure audit --depth 3",
					Features: []string{"Offline scanning", "Real-time monitoring"},
				},
				Cloud: MissionInstallTarget{
					Snippet: "npx wrangler deploy -c wrangler.toml",
				},
			},
		},
		Integration: MissionIntegrationSet{
			Tech: MissionIntegration{
				API:           `curl -X POST https://api.haiphen.io/v1/secure/scan -d '{"target":"./package.json","depth":3}'`,
				WebhookEvents: []string{"cve.critical", "scan.complete"},
			},
		},
		UseCases: MissionUseCases{
			Tech: []MissionUseCase{
				{
					Title:    "Pre-Deployment Security Gate",
					Problem:  "Fund managers run separate dashboards for risk analysis",
					Solution: "Scan, build, and deploy a security gate that validates all dependencies before deploy",
				},
				{
					Title:    "Continuous Monitoring",
					Problem:  "Teams lack visibility into runtime vulnerabilities",
					Solution: "Monitor and trace production dependencies for emerging CVEs",
				},
			},
		},
		Tech: MissionLens{
			Steps: []MissionStep{
				{Title: "Configure scanner", Desc: "Set up scanning rules"},
			},
		},
	}
}

func TestStructured_CLISnippets(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	ts, _ := ExtractStructuredTriples([]MissionService{testService("secure")}, "tech", cfg)
	if ts == nil {
		t.Fatal("expected triples, got nil")
	}

	// Should have CLI triples for "haiphen secure scan" and "haiphen secure audit"
	found := 0
	for _, tr := range ts.Triples {
		if strings.Contains(tr.Evidence, "[STRUCT:cli]") {
			found++
			if tr.Confidence != cfg.CLIConfidence {
				t.Errorf("CLI triple confidence: expected %.2f, got %.2f", cfg.CLIConfidence, tr.Confidence)
			}
		}
	}
	if found != 2 {
		t.Errorf("expected 2 CLI triples, got %d", found)
	}
}

func TestStructured_APIEndpoints(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	ts, _ := ExtractStructuredTriples([]MissionService{testService("secure")}, "tech", cfg)

	found := 0
	for _, tr := range ts.Triples {
		if strings.Contains(tr.Evidence, "[STRUCT:api]") {
			found++
			if tr.Action != "scan" {
				t.Errorf("API triple verb: expected scan, got %q", tr.Action)
			}
		}
	}
	if found != 1 {
		t.Errorf("expected 1 API triple, got %d", found)
	}
}

func TestStructured_Webhooks(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	ts, _ := ExtractStructuredTriples([]MissionService{testService("secure")}, "tech", cfg)

	found := 0
	for _, tr := range ts.Triples {
		if strings.Contains(tr.Evidence, "[STRUCT:webhook]") {
			found++
			if tr.Action != "emit" {
				t.Errorf("webhook triple verb: expected emit, got %q", tr.Action)
			}
		}
	}
	if found != 2 {
		t.Errorf("expected 2 webhook triples, got %d", found)
	}
}

func TestStructured_Features(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	ts, _ := ExtractStructuredTriples([]MissionService{testService("secure")}, "tech", cfg)

	found := 0
	for _, tr := range ts.Triples {
		if strings.Contains(tr.Evidence, "[STRUCT:feature]") {
			found++
			if tr.Confidence != cfg.FeatureConfidence {
				t.Errorf("feature triple confidence: expected %.2f, got %.2f", cfg.FeatureConfidence, tr.Confidence)
			}
		}
	}
	if found < 2 {
		t.Errorf("expected >=2 feature triples, got %d", found)
	}
}

func TestStructured_UseCases_AllVerbs(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true
	cfg.MaxVerbsPerUC = 10 // high cap to see all

	svc := MissionService{
		Key: "test",
		UseCases: MissionUseCases{
			Tech: []MissionUseCase{
				{
					Title:    "Multi-Verb Test",
					Problem:  "test",
					Solution: "Scan, build, and deploy the system then monitor it",
				},
			},
		},
	}

	ts, _ := ExtractStructuredTriples([]MissionService{svc}, "tech", cfg)

	count := 0
	for _, tr := range ts.Triples {
		if strings.Contains(tr.Evidence, "[UC:Multi-Verb Test]") {
			count++
		}
	}
	// Should have triples for: scan, build, deploy, monitor
	if count < 4 {
		t.Errorf("expected >=4 verb triples from multi-verb solution, got %d", count)
	}
}

func TestStructured_UseCases_VerbCap(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true
	cfg.MaxVerbsPerUC = 2

	svc := MissionService{
		Key: "test",
		UseCases: MissionUseCases{
			Tech: []MissionUseCase{
				{
					Title:    "Capped Verbs",
					Problem:  "test",
					Solution: "Scan, build, deploy, monitor, and trace everything",
				},
			},
		},
	}

	ts, _ := ExtractStructuredTriples([]MissionService{svc}, "tech", cfg)

	count := 0
	for _, tr := range ts.Triples {
		if strings.Contains(tr.Evidence, "[UC:Capped Verbs]") {
			count++
		}
	}
	if count != 2 {
		t.Errorf("expected 2 verb triples (capped), got %d", count)
	}
}

func TestStructured_UseCases_FallbackImplement(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	svc := MissionService{
		Key: "test",
		UseCases: MissionUseCases{
			Tech: []MissionUseCase{
				{
					Title:    "No Verbs Match",
					Problem:  "test",
					Solution: "Create a widget that does something unique",
				},
			},
		},
	}

	ts, _ := ExtractStructuredTriples([]MissionService{svc}, "tech", cfg)

	for _, tr := range ts.Triples {
		if strings.Contains(tr.Evidence, "[UC:No Verbs Match]") {
			if tr.Action != "implement" {
				t.Errorf("expected fallback verb 'implement', got %q", tr.Action)
			}
			return
		}
	}
	t.Error("expected a triple from 'No Verbs Match' use case")
}

func TestStructured_DisabledByDefault(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig() // Enabled=false
	ts, meta := ExtractStructuredTriples([]MissionService{testService("secure")}, "tech", cfg)
	if ts != nil {
		t.Error("expected nil when disabled")
	}
	if meta != nil {
		t.Error("expected nil metadata when disabled")
	}
}

func TestStructured_ConfidenceOrdering(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	ts, _ := ExtractStructuredTriples([]MissionService{testService("secure")}, "tech", cfg)

	// CLI (0.95) > UseCase (0.90) > Feature (0.85)
	cliConf := 0.0
	ucConf := 0.0
	featConf := 0.0
	for _, tr := range ts.Triples {
		switch {
		case strings.Contains(tr.Evidence, "[STRUCT:cli]"):
			cliConf = tr.Confidence
		case strings.Contains(tr.Evidence, "[UC:"):
			ucConf = tr.Confidence
		case strings.Contains(tr.Evidence, "[STRUCT:feature]"):
			featConf = tr.Confidence
		}
	}
	if cliConf <= ucConf || ucConf <= featConf {
		t.Errorf("confidence ordering wrong: cli=%.2f uc=%.2f feat=%.2f", cliConf, ucConf, featConf)
	}
}

func TestStructured_EvidenceTagging(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	ts, _ := ExtractStructuredTriples([]MissionService{testService("secure")}, "tech", cfg)

	for _, tr := range ts.Triples {
		if !strings.Contains(tr.Evidence, "[STRUCT:") && !strings.Contains(tr.Evidence, "[UC:") {
			t.Errorf("triple missing evidence tag: %q", tr.Evidence)
		}
	}
}

func TestStructured_DeployCommands(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	ts, _ := ExtractStructuredTriples([]MissionService{testService("secure")}, "tech", cfg)

	found := 0
	for _, tr := range ts.Triples {
		if strings.Contains(tr.Evidence, "[STRUCT:deploy]") {
			found++
			if tr.Action != "deploy" {
				t.Errorf("deploy triple verb: expected deploy, got %q", tr.Action)
			}
		}
	}
	if found != 1 {
		t.Errorf("expected 1 deploy triple, got %d", found)
	}
}

func TestStructured_MergeWithRegex(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	svc := testService("secure")

	// Run structured + regex merge
	merged, _ := MissionToTriplesStructured([]MissionService{svc}, "tech", cfg)

	// Also run regex only
	regexOnly, _ := MissionToTriples([]MissionService{svc}, "tech")

	// Merged should have at least as many triples as regex-only
	// (structured adds new ones, deduplication keeps highest confidence)
	if len(merged.Triples) < len(regexOnly.Triples) {
		t.Errorf("merged (%d) should have >= regex-only (%d) triples",
			len(merged.Triples), len(regexOnly.Triples))
	}
}

func TestStructured_MetadataNoCollision(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	svc := MissionService{
		Key: "test",
		UseCases: MissionUseCases{
			Tech: []MissionUseCase{
				{Title: "UC Alpha", Problem: "P1", Solution: "Scan and deploy"},
				{Title: "UC Beta", Problem: "P2", Solution: "Scan and monitor"},
			},
		},
	}

	_, meta := ExtractStructuredTriples([]MissionService{svc}, "tech", cfg)

	// Both use cases should have metadata entries (no collision)
	foundAlpha := false
	foundBeta := false
	for _, ucm := range meta {
		if ucm.Title == "UC Alpha" {
			foundAlpha = true
		}
		if ucm.Title == "UC Beta" {
			foundBeta = true
		}
	}
	if !foundAlpha || !foundBeta {
		t.Errorf("metadata collision: alpha=%v beta=%v (expected both true)", foundAlpha, foundBeta)
	}
}

func TestStructured_LensSelection(t *testing.T) {
	cfg := DefaultStructuredExtractionConfig()
	cfg.Enabled = true

	svc := MissionService{
		Key: "test",
		Installation: MissionInstallation{
			Tech:    MissionInstallPersona{Local: MissionInstallTarget{Snippet: "tech-cmd"}},
			Finance: MissionInstallPersona{Local: MissionInstallTarget{Snippet: "finance-cmd"}},
		},
	}

	techTS, _ := ExtractStructuredTriples([]MissionService{svc}, "tech", cfg)
	finTS, _ := ExtractStructuredTriples([]MissionService{svc}, "finance", cfg)

	techHas := false
	finHas := false
	for _, tr := range techTS.Triples {
		if strings.Contains(tr.Evidence, "tech-cmd") {
			techHas = true
		}
	}
	for _, tr := range finTS.Triples {
		if strings.Contains(tr.Evidence, "finance-cmd") {
			finHas = true
		}
	}
	if !techHas {
		t.Error("tech lens should produce tech-cmd triple")
	}
	if !finHas {
		t.Error("finance lens should produce finance-cmd triple")
	}
}

func TestFilterDifferentiatedStructured_BlocksGeneric(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Service: "svc", Action: "deploy", Output: "app", Confidence: 0.9},
			{Service: "svc", Action: "emit", Output: "event", Confidence: 0.9},
			{Service: "svc", Action: "run", Output: "cmd", Confidence: 0.9},
			{Service: "svc", Action: "call", Output: "api", Confidence: 0.9},
			{Service: "svc", Action: "implement", Output: "feat", Confidence: 0.9},
		},
	}
	ts.computeDimensions()

	result := FilterDifferentiatedStructured(ts)
	if result != nil {
		t.Errorf("expected nil (all generic verbs blocked), got %d triples", len(result.Triples))
	}
}

func TestFilterDifferentiatedStructured_PassesDifferentiated(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Service: "svc", Action: "scan", Output: "pkg", Confidence: 0.95},
			{Service: "svc", Action: "validate", Output: "input", Confidence: 0.90},
			{Service: "svc", Action: "deploy", Output: "app", Confidence: 0.95}, // blocked
		},
	}
	ts.computeDimensions()

	result := FilterDifferentiatedStructured(ts)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if len(result.Triples) != 2 {
		t.Errorf("expected 2 differentiated triples, got %d", len(result.Triples))
	}
	for _, tr := range result.Triples {
		if tr.Action == "deploy" {
			t.Error("deploy should have been filtered out")
		}
	}
}

func TestFilterDifferentiatedStructured_NilInput(t *testing.T) {
	result := FilterDifferentiatedStructured(nil)
	if result != nil {
		t.Error("expected nil for nil input")
	}
}

func TestFilterDifferentiatedStructured_AllGeneric(t *testing.T) {
	ts := &TripleSet{
		Triples: []Triple{
			{Service: "svc", Action: "deploy", Output: "x", Confidence: 0.9},
			{Service: "svc", Action: "emit", Output: "y", Confidence: 0.9},
		},
	}
	ts.computeDimensions()

	result := FilterDifferentiatedStructured(ts)
	if result != nil {
		t.Errorf("expected nil (all generic), got %d triples", len(result.Triples))
	}
}
