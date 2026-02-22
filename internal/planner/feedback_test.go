package planner

import (
	"testing"
)

func TestFeedback_HollowAPI(t *testing.T) {
	doc := &RequirementsDoc{
		Schema: DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{
			Name:          "test",
			GeneratedAt:   "2026-01-01T00:00:00Z",
			SchemaVersion: "1.0",
		},
		Coordinates: []CoordinateRequirement{
			{
				Name: "coord_0",
				Items: []RequirementItem{
					{
						ID:          "coord_0-0",
						Title:       "POST /v1/scan",
						Description: "curl -X POST https://api.example.com/v1/scan",
						AssetType:   string(AssetAPIEndpoint),
						Score:       1.0,
					},
				},
			},
		},
	}

	fb := BuildFeedbackReport(doc, nil)

	if fb.IncompleteItems != 1 {
		t.Errorf("expected 1 incomplete item, got %d", fb.IncompleteItems)
	}
	if len(fb.Items) == 0 {
		t.Fatal("expected feedback items")
	}

	foundAPI := false
	for _, m := range fb.Items[0].MissingFields {
		if m == "api_body_schema" {
			foundAPI = true
		}
	}
	if !foundAPI {
		t.Error("expected api_body_schema in missing fields")
	}
}

func TestFeedback_NoAcceptanceCriteria(t *testing.T) {
	doc := &RequirementsDoc{
		Schema:   DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{Name: "test", GeneratedAt: "2026-01-01T00:00:00Z", SchemaVersion: "1.0"},
		Coordinates: []CoordinateRequirement{
			{
				Name: "coord_0",
				Items: []RequirementItem{
					{
						ID:        "coord_0-0",
						Title:     "Security Gate",
						AssetType: string(AssetUseCase),
						Score:     1.0,
						// AcceptanceCriteria is empty
					},
				},
			},
		},
	}

	fb := BuildFeedbackReport(doc, nil)
	if fb.IncompleteItems == 0 {
		t.Error("expected incomplete items for use case without acceptance criteria")
	}

	foundAC := false
	for _, item := range fb.Items {
		for _, m := range item.MissingFields {
			if m == "acceptance_criteria" {
				foundAC = true
			}
		}
	}
	if !foundAC {
		t.Error("expected acceptance_criteria in missing fields")
	}
}

func TestFeedback_WebhookNoPayload(t *testing.T) {
	doc := &RequirementsDoc{
		Schema:   DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{Name: "test", GeneratedAt: "2026-01-01T00:00:00Z", SchemaVersion: "1.0"},
		Coordinates: []CoordinateRequirement{
			{
				Name: "coord_0",
				Items: []RequirementItem{
					{
						ID:        "coord_0-0",
						Title:     "cve.critical",
						AssetType: string(AssetWebhookEvent),
						Score:     1.0,
					},
				},
			},
		},
	}

	fb := BuildFeedbackReport(doc, nil)
	foundWH := false
	for _, item := range fb.Items {
		for _, m := range item.MissingFields {
			if m == "webhook_payload" {
				foundWH = true
			}
		}
	}
	if !foundWH {
		t.Error("expected webhook_payload in missing fields")
	}
}

func TestFeedback_CompleteItem(t *testing.T) {
	doc := &RequirementsDoc{
		Schema:   DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{Name: "test", GeneratedAt: "2026-01-01T00:00:00Z", SchemaVersion: "1.0"},
		Coordinates: []CoordinateRequirement{
			{
				Name: "coord_0",
				Items: []RequirementItem{
					{
						ID:          "coord_0-0",
						Title:       "haiphen secure scan --target ./file",
						Description: "A CLI command that scans package files for vulnerabilities in depth",
						AssetType:   string(AssetCLICommand),
						Score:       1.0,
						Provenance:  ProvenanceChain{TripleRef: &TripleRef{Service: "s", Action: "a", Object: "o", Weight: 1.0}},
						DependsOn:   []string{"dep1"},
					},
				},
			},
		},
	}

	fb := BuildFeedbackReport(doc, nil)
	if fb.CompleteItems != 1 {
		t.Errorf("expected 1 complete item, got %d", fb.CompleteItems)
	}
	if fb.IncompleteItems != 0 {
		t.Errorf("expected 0 incomplete items, got %d", fb.IncompleteItems)
	}
}

func TestFeedback_EmptyDoc(t *testing.T) {
	fb := BuildFeedbackReport(nil, nil)
	if fb.TotalItems != 0 {
		t.Errorf("expected 0 total items, got %d", fb.TotalItems)
	}
	if fb.OverallFidelity != 0 {
		t.Errorf("expected 0 overall fidelity, got %v", fb.OverallFidelity)
	}
}

func TestFeedback_Priority(t *testing.T) {
	doc := &RequirementsDoc{
		Schema:   DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{Name: "test", GeneratedAt: "2026-01-01T00:00:00Z", SchemaVersion: "1.0"},
		Coordinates: []CoordinateRequirement{
			{
				Name: "coord_0",
				Items: []RequirementItem{
					{
						ID:          "coord_0-0",
						Title:       "cve.critical",
						AssetType:   string(AssetWebhookEvent),
						Score:       1.0,
					},
					{
						ID:          "coord_0-1",
						Title:       "POST /v1/scan",
						Description: "curl -X POST https://api.example.com/v1/scan",
						AssetType:   string(AssetAPIEndpoint),
						Score:       1.0,
					},
				},
			},
		},
	}

	fb := BuildFeedbackReport(doc, nil)
	if len(fb.Items) < 2 {
		t.Fatalf("expected >=2 feedback items, got %d", len(fb.Items))
	}

	// API gaps should rank before webhook gaps (priority 0 < 2)
	if fb.Items[0].Priority > fb.Items[1].Priority {
		t.Error("expected API items to have higher priority (lower number) than webhook items")
	}
}

func TestFeedback_OverallFidelity(t *testing.T) {
	doc := &RequirementsDoc{
		Schema:   DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{Name: "test", GeneratedAt: "2026-01-01T00:00:00Z", SchemaVersion: "1.0"},
		Coordinates: []CoordinateRequirement{
			{
				Name: "coord_0",
				Items: []RequirementItem{
					{
						ID:          "coord_0-0",
						Title:       "haiphen scan --target x",
						Description: "A CLI command with target flag for scanning files in detail",
						AssetType:   string(AssetCLICommand),
						Score:       1.0,
						Provenance:  ProvenanceChain{TripleRef: &TripleRef{Service: "s", Action: "a", Object: "o", Weight: 1.0}},
						DependsOn:   []string{"dep1"},
					},
					{
						ID:          "coord_0-1",
						Title:       "cve.critical",
						AssetType:   string(AssetWebhookEvent),
						Score:       1.0,
					},
				},
			},
		},
	}

	fb := BuildFeedbackReport(doc, nil)
	if fb.OverallFidelity <= 0 || fb.OverallFidelity > 1.0 {
		t.Errorf("overall fidelity out of range: %v", fb.OverallFidelity)
	}
	// One complete + one incomplete → fidelity should be between 0.5 and 1.0
	if fb.OverallFidelity < 0.3 {
		t.Errorf("overall fidelity too low: %v (expected ~0.5-0.8)", fb.OverallFidelity)
	}
}

func TestFeedback_HintGeneration(t *testing.T) {
	doc := &RequirementsDoc{
		Schema:   DefaultAggregationSchema(),
		Metadata: RequirementsMetadata{Name: "test", GeneratedAt: "2026-01-01T00:00:00Z", SchemaVersion: "1.0"},
		Coordinates: []CoordinateRequirement{
			{
				Name: "coord_0",
				Items: []RequirementItem{
					{
						ID:          "coord_0-0",
						Title:       "POST /v1/scan",
						Description: "curl -X POST https://api.example.com/v1/scan",
						AssetType:   string(AssetAPIEndpoint),
						Score:       1.0,
					},
				},
			},
		},
	}

	fb := BuildFeedbackReport(doc, nil)
	if len(fb.Items) == 0 {
		t.Fatal("expected feedback items")
	}

	if len(fb.Items[0].Hints) == 0 {
		t.Error("expected hints in feedback item")
	}

	// Hint should reference the specific item title
	foundRef := false
	for _, hint := range fb.Items[0].Hints {
		if len(hint) > 0 && containsSubstring(hint, "POST /v1/scan") {
			foundRef = true
		}
	}
	if !foundRef {
		t.Errorf("hints should reference item title: %v", fb.Items[0].Hints)
	}
}

func containsSubstring(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
