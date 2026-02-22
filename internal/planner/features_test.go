package planner

import (
	"math"
	"testing"
)

func TestTokenize(t *testing.T) {
	cases := []struct {
		input string
		want  int // minimum expected tokens
	}{
		{"The quick brown fox", 2},          // "quick", "brown", "fox" (the is stop word)
		{"Extract CVE data from feeds", 3},  // "extract", "cve", "data", "feeds" minus stop words
		{"a the is", 0},                     // all stop words
		{"", 0},
		{"x", 0},                            // single char dropped
		{"hello-world foo_bar", 2},          // hyphen and underscore preserved
	}
	for _, tc := range cases {
		tokens := tokenize(tc.input)
		if len(tokens) < tc.want {
			t.Errorf("tokenize(%q) returned %d tokens (want >= %d): %v", tc.input, len(tokens), tc.want, tokens)
		}
	}
}

func TestTokenize_Lowercase(t *testing.T) {
	tokens := tokenize("CVE Exploitability SCORING")
	for _, tok := range tokens {
		for _, r := range tok {
			if r >= 'A' && r <= 'Z' {
				t.Errorf("token %q contains uppercase", tok)
				break
			}
		}
	}
}

func TestBuildCorpus(t *testing.T) {
	services := []MissionService{
		{
			Key: "risk",
			UseCases: MissionUseCases{
				Tech: []MissionUseCase{
					{Title: "Risk Analysis", Problem: "Evaluate portfolio risk factors", Solution: "Score risk metrics and generate reports"},
					{Title: "Anomaly Detection", Problem: "Detect unusual trading patterns", Solution: "Analyze market data for anomalies"},
				},
			},
		},
		{
			Key: "graph",
			UseCases: MissionUseCases{
				Tech: []MissionUseCase{
					{Title: "Entity Graph", Problem: "Map entity relationships", Solution: "Build knowledge graph from SEC filings"},
				},
			},
		},
	}

	corpus := BuildCorpus(services, "tech")

	if corpus.NumDocs != 3 {
		t.Errorf("expected 3 documents, got %d", corpus.NumDocs)
	}
	if len(corpus.TermDF) == 0 {
		t.Error("TermDF should not be empty")
	}
	if len(corpus.IDF) == 0 {
		t.Error("IDF should not be empty")
	}
}

func TestTFIDF(t *testing.T) {
	services := []MissionService{
		{
			Key: "svc1",
			UseCases: MissionUseCases{
				Tech: []MissionUseCase{
					{Title: "UC1", Problem: "Analyze risk data", Solution: "Score risk factors"},
				},
			},
		},
		{
			Key: "svc2",
			UseCases: MissionUseCases{
				Tech: []MissionUseCase{
					{Title: "UC2", Problem: "Process market feeds", Solution: "Build trading signals"},
				},
			},
		},
	}

	corpus := BuildCorpus(services, "tech")

	// TF-IDF should be non-negative for any valid term/doc
	for docIdx := range corpus.Documents {
		for term := range corpus.Documents[docIdx].TermFreq {
			score := corpus.TFIDF(term, docIdx)
			if score < 0 {
				t.Errorf("TFIDF(%q, %d) = %f, expected >= 0", term, docIdx, score)
			}
		}
	}

	// Out of range doc index returns 0
	if corpus.TFIDF("risk", -1) != 0 {
		t.Error("expected 0 for negative docIdx")
	}
	if corpus.TFIDF("risk", 999) != 0 {
		t.Error("expected 0 for out-of-range docIdx")
	}
}

func TestTermWeight_BoilerplateVsDistinctive(t *testing.T) {
	services := []MissionService{
		{Key: "a", UseCases: MissionUseCases{Tech: []MissionUseCase{
			{Title: "UC1", Problem: "The service processes data feeds", Solution: "Process and analyze the data"},
		}}},
		{Key: "b", UseCases: MissionUseCases{Tech: []MissionUseCase{
			{Title: "UC2", Problem: "The service processes data inputs", Solution: "Validate and process data"},
		}}},
		{Key: "c", UseCases: MissionUseCases{Tech: []MissionUseCase{
			{Title: "UC3", Problem: "CVE exploitability scoring engine", Solution: "Score CVE exploitability with CVSS metrics"},
		}}},
	}

	corpus := BuildCorpus(services, "tech")

	boilerplate := corpus.TermWeight("the service processes data")
	distinctive := corpus.TermWeight("CVE exploitability scoring")

	if distinctive <= boilerplate {
		t.Errorf("distinctive phrase weight (%f) should exceed boilerplate (%f)", distinctive, boilerplate)
	}
}

func TestModulateConfidence_Range(t *testing.T) {
	services := []MissionService{
		{Key: "s", UseCases: MissionUseCases{Tech: []MissionUseCase{
			{Title: "T", Problem: "analyze data", Solution: "compute results"},
		}}},
	}
	corpus := BuildCorpus(services, "tech")

	cases := []struct {
		conf  float64
		alpha float64
	}{
		{0.0, 0.3},
		{0.5, 0.3},
		{0.9, 0.3},
		{1.0, 0.3},
		{0.5, 0.0},
		{0.5, 1.0},
	}

	for _, tc := range cases {
		triple := &Triple{
			Input: "data", Action: "analyze", Output: "results",
			Service: "s", Confidence: tc.conf, Evidence: "analyze data into results",
		}
		result := corpus.ModulateConfidence(triple, tc.alpha)
		if result < 0 || result > 1 {
			t.Errorf("ModulateConfidence(conf=%f, alpha=%f) = %f, out of [0,1]", tc.conf, tc.alpha, result)
		}
		// Should never decrease confidence
		if result < tc.conf-1e-10 {
			t.Errorf("ModulateConfidence decreased: %f → %f", tc.conf, result)
		}
	}
}

func TestModulateConfidence_HighDF(t *testing.T) {
	// Term appearing in ALL documents should produce minimal modulation
	services := []MissionService{
		{Key: "a", UseCases: MissionUseCases{Tech: []MissionUseCase{
			{Title: "T1", Problem: "process data records", Solution: "store data records"},
		}}},
		{Key: "b", UseCases: MissionUseCases{Tech: []MissionUseCase{
			{Title: "T2", Problem: "analyze data records", Solution: "filter data records"},
		}}},
	}
	corpus := BuildCorpus(services, "tech")

	triple := &Triple{
		Input: "data", Action: "process", Output: "records",
		Service: "a", Confidence: 0.9, Evidence: "process data records",
	}
	result := corpus.ModulateConfidence(triple, 0.3)
	// "data" and "records" appear in all docs → IDF ≈ 0 → minimal boost
	boost := result - 0.9
	if boost > 0.05 {
		t.Errorf("high-DF terms should produce small boost, got %f (result=%f)", boost, result)
	}
}

func TestCorpus_EmptyInput(t *testing.T) {
	corpus := BuildCorpus(nil, "tech")
	if corpus.NumDocs != 0 {
		t.Errorf("expected 0 docs, got %d", corpus.NumDocs)
	}
	if len(corpus.IDF) != 0 {
		t.Errorf("expected empty IDF, got %d entries", len(corpus.IDF))
	}

	// ModulateConfidence should return original confidence
	triple := &Triple{Confidence: 0.8}
	result := corpus.ModulateConfidence(triple, 0.3)
	if math.Abs(result-0.8) > 1e-10 {
		t.Errorf("empty corpus should return original confidence, got %f", result)
	}
}

func TestCorpus_SingleDocument(t *testing.T) {
	services := []MissionService{
		{Key: "only", UseCases: MissionUseCases{Tech: []MissionUseCase{
			{Title: "Only", Problem: "unique problem description", Solution: "unique solution approach"},
		}}},
	}
	corpus := BuildCorpus(services, "tech")

	if corpus.NumDocs != 1 {
		t.Errorf("expected 1 doc, got %d", corpus.NumDocs)
	}
	// With 1 doc, IDF = log(1/1) = 0 for all terms
	for term, idf := range corpus.IDF {
		if idf != 0 {
			t.Errorf("single-doc IDF(%q) = %f, want 0", term, idf)
		}
	}
}
