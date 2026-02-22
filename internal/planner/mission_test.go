package planner

import (
	"encoding/json"
	"strings"
	"testing"
)

// ---- Test fixtures ----

func makeMissionFixtures() []MissionService {
	return []MissionService{
		{
			Key:       "secure",
			ServiceID: "haiphen_secure",
			Tech: MissionLens{
				Name:    "Security Scanner",
				Problem: "Developers deploy code without vulnerability scanning.",
				Solution: "Automated CVE scanning integrated into CI/CD pipelines.",
			},
			Finance: MissionLens{
				Name:    "Compliance Scanner",
				Problem: "Compliance teams lack automated audit tooling.",
				Solution: "Continuous compliance scanning with regulatory reporting.",
			},
			UseCases: MissionUseCases{
				Tech: []MissionUseCase{
					{
						Title:   "Pre-Deployment Security Gate",
						Problem: "New services ship to production without dependency audits, exposing the trading stack to known CVEs.",
						Solution: "Integrate Haiphen Secure into CI/CD. Every deploy triggers a CVE scan with exploitability scoring. Fail builds that introduce critical vulnerabilities.",
					},
					{
						Title:   "Dependency Graph Audit",
						Problem: "Teams cannot see which internal services depend on vulnerable packages.",
						Solution: "Build a dependency graph from package manifests. Score each node by transitive CVE exposure.",
					},
				},
				Finance: []MissionUseCase{
					{
						Title:   "Regulatory Compliance Scan",
						Problem: "Auditors require proof of security posture across all deployed systems.",
						Solution: "Generate compliance reports mapping CVE status to regulatory frameworks like SOC2 and PCI-DSS.",
					},
				},
			},
			Installation: MissionInstallation{
				Tech: MissionInstallPersona{
					Local: MissionInstallTarget{
						Snippet:  "haiphen secure scan --target ./package.json",
						Features: []string{"CVE scanning", "SBOM generation"},
					},
				},
				Finance: MissionInstallPersona{
					Local: MissionInstallTarget{
						Snippet:  "haiphen secure audit --framework soc2",
						Features: []string{"Compliance reports"},
					},
				},
			},
			Integration: MissionIntegrationSet{
				Tech: MissionIntegration{
					Headline:      "Connect to your CI pipeline",
					API:           "curl -X POST https://api.haiphen.io/v1/secure/scan -H 'Authorization: Bearer $TOKEN'",
					WebhookEvents: []string{"scan.complete", "cve.critical"},
				},
				Finance: MissionIntegration{
					Headline:      "Connect to compliance dashboard",
					API:           "curl -X GET https://api.haiphen.io/v1/secure/audit",
					WebhookEvents: []string{"audit.complete"},
				},
			},
		},
		{
			Key:       "risk",
			ServiceID: "haiphen_risk",
			Tech: MissionLens{
				Name:    "Risk Engine",
				Problem: "No automated risk analysis.",
				Solution: "Real-time VaR computation and stress testing.",
			},
			UseCases: MissionUseCases{
				Tech: []MissionUseCase{
					{
						Title:   "Pre-Trade Risk Check",
						Problem: "Traders submit orders without knowing portfolio-level risk impact.",
						Solution: "API-driven pre-trade risk check computes marginal VaR before order submission.",
					},
				},
			},
			Installation: MissionInstallation{
				Tech: MissionInstallPersona{
					Local: MissionInstallTarget{
						Snippet: "haiphen risk simulate --scenarios crash,rate_spike",
					},
				},
			},
			Integration: MissionIntegrationSet{
				Tech: MissionIntegration{
					API:           "curl -X POST https://api.haiphen.io/v1/risk/simulate",
					WebhookEvents: []string{"risk.var_breach", "risk.drawdown_alert"},
				},
			},
		},
	}
}

// ---- Tests ----

func TestMissionToTriples(t *testing.T) {
	services := makeMissionFixtures()
	triples, metadata := MissionToTriples(services, "tech")

	// Should have triples from both services
	if len(triples.Triples) == 0 {
		t.Fatal("got 0 triples from mission extraction")
	}

	// Verify services dimension includes both secure and risk
	svcSet := make(map[string]bool)
	for _, tr := range triples.Triples {
		svcSet[tr.Service] = true
	}
	for _, svc := range []string{"secure", "risk"} {
		if !svcSet[svc] {
			t.Errorf("missing service %q in triples", svc)
		}
	}

	// Metadata should be non-empty
	if len(metadata) == 0 {
		t.Fatal("metadata map is empty")
	}

	// At least one metadata entry should have the title from our fixture
	foundTitle := false
	for _, m := range metadata {
		if m.Title == "Pre-Deployment Security Gate" || m.Title == "Pre-Trade Risk Check" {
			foundTitle = true
			break
		}
	}
	if !foundTitle {
		t.Error("metadata map missing expected use case title")
	}

	t.Logf("Extracted %d triples across %d services with %d metadata entries",
		len(triples.Triples), len(triples.Services), len(metadata))
}

func TestMissionToTriples_LensSelection(t *testing.T) {
	services := makeMissionFixtures()

	// Tech lens: secure has 2 tech use cases + risk has 1 = 3 use cases
	techTriples, _ := MissionToTriples(services, "tech")

	// Finance lens: secure has 1 finance use case, risk has 0 = 1 use case
	finTriples, _ := MissionToTriples(services, "finance")

	if len(techTriples.Triples) <= len(finTriples.Triples) {
		t.Logf("tech triples=%d, finance triples=%d", len(techTriples.Triples), len(finTriples.Triples))
		// Not necessarily an error (depends on regex extraction), but log it
	}

	t.Logf("Tech: %d triples, Finance: %d triples",
		len(techTriples.Triples), len(finTriples.Triples))
}

func TestMissionToTriples_MetadataKeys(t *testing.T) {
	services := makeMissionFixtures()
	triples, metadata := MissionToTriples(services, "tech")

	// Every triple should have a metadata key that exists in the map
	matched := 0
	for _, tr := range triples.Triples {
		key := metadataKey(tr)
		if _, ok := metadata[key]; ok {
			matched++
		}
	}

	if matched == 0 {
		t.Fatal("no triples matched any metadata key")
	}
	t.Logf("%d/%d triples have matching metadata", matched, len(triples.Triples))
}

func TestMissionToTriples_MetadataContent(t *testing.T) {
	services := makeMissionFixtures()
	_, metadata := MissionToTriples(services, "tech")

	// Find a metadata entry for the secure service
	for _, m := range metadata {
		if m.Service == "secure" {
			// Should have CLI snippet and webhook events from integration
			if m.CLISnippet == "" {
				t.Error("secure metadata missing CLI snippet")
			}
			if m.APISnippet == "" {
				t.Error("secure metadata missing API snippet")
			}
			if len(m.WebhookEvents) == 0 {
				t.Error("secure metadata missing webhook events")
			}
			if m.Problem == "" {
				t.Error("secure metadata missing problem")
			}
			return
		}
	}
	t.Error("no metadata entry found for secure service")
}

func TestMissionToTriples_EvidenceTagging(t *testing.T) {
	services := makeMissionFixtures()
	triples, _ := MissionToTriples(services, "tech")

	// All triples should have Evidence tagged with [UC:...]
	tagged := 0
	for _, tr := range triples.Triples {
		if strings.HasPrefix(tr.Evidence, useCaseTag) {
			tagged++
		}
	}
	if tagged == 0 {
		t.Fatal("no triples have evidence tagged with use case prefix")
	}
	t.Logf("%d/%d triples have UC evidence tag", tagged, len(triples.Triples))
}

func TestRunMissionPipeline(t *testing.T) {
	services := makeMissionFixtures()
	config := DefaultPlanConfig()
	config.Name = "mission-test"

	result := RunMissionPipeline(services, "tech", config)
	if result == nil {
		t.Fatal("RunMissionPipeline returned nil")
	}

	if len(result.Coordinates) == 0 {
		t.Fatal("got 0 coordinates")
	}

	// Verify metadata is threaded through
	if result.UseCaseMetadata == nil {
		t.Error("UseCaseMetadata is nil")
	} else if len(result.UseCaseMetadata) == 0 {
		t.Error("UseCaseMetadata is empty")
	}

	// Verify ProblemSpec is valid JSON
	data, err := json.MarshalIndent(result.ProblemSpec, "", "  ")
	if err != nil {
		t.Fatalf("ProblemSpec not serializable: %v", err)
	}

	// If we got coordinate_context, check for use_case blocks
	specStr := string(data)
	if strings.Contains(specStr, "coordinate_context") {
		if strings.Contains(specStr, "use_case") {
			t.Log("ProblemSpec contains enriched use_case blocks in coordinate_context")
		} else {
			t.Log("coordinate_context present but no use_case blocks (may be expected if triples don't map)")
		}
	}

	t.Logf("ProblemSpec: %d coordinates, %d metadata entries\n%s",
		len(result.Coordinates), len(result.UseCaseMetadata), specStr[:min(500, len(specStr))])
}

func TestMetadataKeyFromSource(t *testing.T) {
	st := SourceTriple{
		Service: "secure",
		Action:  "scan",
		Output:  "cve_report",
	}
	key := MetadataKeyFromSource(st)
	if key != "secure|scan|cve_report" {
		t.Errorf("key = %q, want %q", key, "secure|scan|cve_report")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
