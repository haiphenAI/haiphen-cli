package planner

import (
	"math"
	"testing"
)

func testCorpus() (*Corpus, []MissionService) {
	services := []MissionService{
		{
			Key: "risk",
			UseCases: MissionUseCases{
				Finance: []MissionUseCase{
					{Title: "Portfolio Risk Scoring", Problem: "Evaluate portfolio risk factors and exposure", Solution: "Compute risk scores using historical volatility and VaR metrics"},
					{Title: "Counterparty Risk", Problem: "Assess counterparty default probability", Solution: "Analyze credit risk indicators and exposure limits"},
				},
			},
		},
		{
			Key: "network",
			UseCases: MissionUseCases{
				Finance: []MissionUseCase{
					{Title: "FIX Protocol Monitoring", Problem: "Monitor FIX protocol order execution for anomalies", Solution: "Trace FIX message flow and detect order corruption or latency spikes"},
					{Title: "Network Topology Scan", Problem: "Map trading infrastructure topology", Solution: "Scan network paths between exchanges and identify single points of failure"},
				},
			},
		},
		{
			Key: "causal",
			UseCases: MissionUseCases{
				Finance: []MissionUseCase{
					{Title: "Root Cause Analysis", Problem: "Identify root causes of trading failures", Solution: "Build causal graphs from execution logs to trace failure propagation"},
					{Title: "Impact Propagation", Problem: "Model how infrastructure failures cascade", Solution: "Simulate failure scenarios and measure blast radius across systems"},
				},
			},
		},
		{
			Key: "secure",
			UseCases: MissionUseCases{
				Finance: []MissionUseCase{
					{Title: "Vulnerability Assessment", Problem: "Discover security vulnerabilities in trading systems", Solution: "Scan for CVE exposure, misconfigured firewalls, and unpatched dependencies"},
					{Title: "Compliance Audit", Problem: "Verify compliance with regulatory frameworks", Solution: "Map controls to SOX, PCI-DSS, and SEC requirements"},
				},
			},
		},
	}

	corpus := BuildCorpus(services, "finance")
	return corpus, services
}

func TestTFIDFVector_EmptyText(t *testing.T) {
	corpus, _ := testCorpus()
	vec := corpus.TFIDFVector("")
	if vec != nil {
		t.Error("expected nil vector for empty text")
	}
}

func TestTFIDFVector_StopWordsOnly(t *testing.T) {
	corpus, _ := testCorpus()
	vec := corpus.TFIDFVector("the is a an")
	if vec != nil {
		t.Error("expected nil vector for all stop words")
	}
}

func TestTFIDFVector_NonEmpty(t *testing.T) {
	corpus, _ := testCorpus()
	vec := corpus.TFIDFVector("FIX protocol order corruption vulnerability")
	if len(vec) == 0 {
		t.Fatal("expected non-empty vector")
	}
	// "protocol" should be in the vector
	if vec["protocol"] <= 0 {
		t.Error("expected positive weight for 'protocol'")
	}
}

func TestCosineSimilarity_Identical(t *testing.T) {
	a := map[string]float64{"risk": 1.0, "score": 0.5}
	sim := CosineSimilarity(a, a)
	if math.Abs(sim-1.0) > 1e-9 {
		t.Errorf("identical vectors should have similarity 1.0, got %f", sim)
	}
}

func TestCosineSimilarity_Orthogonal(t *testing.T) {
	a := map[string]float64{"risk": 1.0}
	b := map[string]float64{"network": 1.0}
	sim := CosineSimilarity(a, b)
	if sim != 0 {
		t.Errorf("orthogonal vectors should have similarity 0, got %f", sim)
	}
}

func TestCosineSimilarity_Nil(t *testing.T) {
	if CosineSimilarity(nil, map[string]float64{"a": 1}) != 0 {
		t.Error("nil first arg should return 0")
	}
	if CosineSimilarity(map[string]float64{"a": 1}, nil) != 0 {
		t.Error("nil second arg should return 0")
	}
}

func TestMatchTextToUseCases_FIXProtocol(t *testing.T) {
	corpus, _ := testCorpus()
	matches := MatchTextToUseCases("FIX protocol order execution vulnerability", corpus, 5, 0.05)

	if len(matches) == 0 {
		t.Fatal("expected at least one match")
	}

	// Top match should include network or secure
	topService := matches[0].Service
	if topService != "network" && topService != "secure" {
		t.Errorf("expected top match to be network or secure, got %s", topService)
	}

	// All scores should be >= threshold
	for _, m := range matches {
		if m.Score < 0.05 {
			t.Errorf("match %s/%s has score %f below threshold", m.Service, m.UseCaseTitle, m.Score)
		}
	}

	// Scores should be descending
	for i := 1; i < len(matches); i++ {
		if matches[i].Score > matches[i-1].Score {
			t.Errorf("matches not sorted: [%d]=%f > [%d]=%f", i, matches[i].Score, i-1, matches[i-1].Score)
		}
	}
}

func TestMatchTextToUseCases_RiskTerms(t *testing.T) {
	corpus, _ := testCorpus()
	matches := MatchTextToUseCases("portfolio risk exposure volatility scoring", corpus, 3, 0.05)

	if len(matches) == 0 {
		t.Fatal("expected at least one match for risk terms")
	}

	// Risk service should be in top matches
	found := false
	for _, m := range matches {
		if m.Service == "risk" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected risk service in top matches")
	}
}

func TestMatchTextToUseCases_TopK(t *testing.T) {
	corpus, _ := testCorpus()
	matches := MatchTextToUseCases("security vulnerability risk network failure", corpus, 2, 0.01)
	if len(matches) > 2 {
		t.Errorf("expected at most 2 matches, got %d", len(matches))
	}
}

func TestMatchTextToUseCases_HighThreshold(t *testing.T) {
	corpus, _ := testCorpus()
	matches := MatchTextToUseCases("completely unrelated gardening topic", corpus, 5, 0.99)
	if len(matches) != 0 {
		t.Errorf("expected 0 matches with high threshold, got %d", len(matches))
	}
}

func TestMatchTextToUseCases_MatchedTerms(t *testing.T) {
	corpus, _ := testCorpus()
	matches := MatchTextToUseCases("risk factors scoring volatility", corpus, 1, 0.05)

	if len(matches) == 0 {
		t.Fatal("expected at least one match")
	}
	if len(matches[0].MatchedTerms) == 0 {
		t.Error("expected matched terms to be populated")
	}
}

func TestMatchLeadToServices(t *testing.T) {
	matches := []UseCaseMatch{
		{Service: "risk", Score: 0.8},
		{Service: "risk", Score: 0.6},
		{Service: "network", Score: 0.7},
		{Service: "causal", Score: 0.3},
	}

	services := MatchLeadToServices(matches)

	if services["risk"] != 0.8 {
		t.Errorf("expected risk max score 0.8, got %f", services["risk"])
	}
	if services["network"] != 0.7 {
		t.Errorf("expected network max score 0.7, got %f", services["network"])
	}
	if services["causal"] != 0.3 {
		t.Errorf("expected causal max score 0.3, got %f", services["causal"])
	}
	if _, exists := services["secure"]; exists {
		t.Error("secure should not be in results (no matches)")
	}
}

func TestMatchLeadToServices_Empty(t *testing.T) {
	services := MatchLeadToServices(nil)
	if len(services) != 0 {
		t.Error("expected empty map for nil matches")
	}
}

func TestDocumentTFIDFVector(t *testing.T) {
	corpus, _ := testCorpus()
	vec := corpus.DocumentTFIDFVector(0)
	if len(vec) == 0 {
		t.Error("expected non-empty document vector")
	}
	// All values should be non-negative
	for term, v := range vec {
		if v < 0 {
			t.Errorf("negative TF-IDF for term %q: %f", term, v)
		}
	}
}

func TestDocumentTFIDFVector_OutOfBounds(t *testing.T) {
	corpus, _ := testCorpus()
	if corpus.DocumentTFIDFVector(-1) != nil {
		t.Error("expected nil for negative index")
	}
	if corpus.DocumentTFIDFVector(999) != nil {
		t.Error("expected nil for out-of-bounds index")
	}
}

func BenchmarkMatchTextToUseCases(b *testing.B) {
	corpus, _ := testCorpus()
	text := "FIX protocol order execution vulnerability affecting trading infrastructure"

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		MatchTextToUseCases(text, corpus, 5, 0.1)
	}
}
