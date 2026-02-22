package planner

import (
	"sort"
	"strings"
	"time"
)

// FeedbackItem identifies one requirement needing enrichment.
type FeedbackItem struct {
	Title         string   `json:"title"`
	Coordinate    string   `json:"coordinate"`
	AssetType     string   `json:"asset_type"`
	MissingFields []string `json:"missing_fields"`
	Hints         []string `json:"hints"`
	Fidelity      float64  `json:"fidelity"`
	Priority      int      `json:"priority"` // 0=most urgent
}

// FeedbackReport is the _feedback.json sidecar.
type FeedbackReport struct {
	GeneratedAt     string         `json:"generated_at"`
	TotalItems      int            `json:"total_items"`
	CompleteItems   int            `json:"complete_items"`
	IncompleteItems int            `json:"incomplete_items"`
	OverallFidelity float64        `json:"overall_fidelity"`
	Items           []FeedbackItem `json:"items"`
}

// BuildFeedbackReport analyzes a RequirementsDoc for missing data:
// - API endpoints with hollow "request_body: object" → missing "api_body_schema"
// - Use cases without AcceptanceCriteria → missing "acceptance_criteria"
// - Webhooks without payload definition → missing "webhook_payload"
// - Items with no provenance TripleRef → missing "provenance"
func BuildFeedbackReport(doc *RequirementsDoc, metadata map[string]*UseCaseMeta) *FeedbackReport {
	if doc == nil {
		return &FeedbackReport{GeneratedAt: time.Now().UTC().Format(time.RFC3339)}
	}

	report := &FeedbackReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}

	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			report.TotalItems++

			fi := checkItem(item, cr.Name, metadata)
			if fi == nil {
				report.CompleteItems++
				continue
			}
			report.Items = append(report.Items, *fi)
		}
	}

	report.IncompleteItems = len(report.Items)

	// Compute overall fidelity as weighted average of item fidelities
	if report.TotalItems > 0 {
		totalFidelity := 0.0
		for _, item := range report.Items {
			totalFidelity += item.Fidelity
		}
		// Complete items have fidelity 1.0
		completeFidelity := float64(report.CompleteItems) * 1.0
		report.OverallFidelity = round4((completeFidelity + totalFidelity) / float64(report.TotalItems))
	}

	// Sort by priority
	sort.Slice(report.Items, func(i, j int) bool {
		return report.Items[i].Priority < report.Items[j].Priority
	})

	return report
}

// checkItem analyzes a single requirement item for missing data.
// Returns nil if the item is complete.
func checkItem(item RequirementItem, coordName string, metadata map[string]*UseCaseMeta) *FeedbackItem {
	var missing []string
	var hints []string

	assetType := item.AssetType

	// API endpoint checks
	if assetType == string(AssetAPIEndpoint) {
		// Check for hollow params
		desc := strings.ToLower(item.Description)
		hasTypedParams := false

		// If the description has a curl body that we can parse, it's typed
		if body := ParseCurlBody(item.Description); body != "" {
			if params := InferJSONFieldTypes(body); params != nil {
				hasTypedParams = true
			}
		}

		if !hasTypedParams && (strings.Contains(desc, "post") || strings.Contains(desc, "put")) {
			missing = append(missing, "api_body_schema")
			hints = append(hints, "Provide the JSON request body schema for "+item.Title)
		}
	}

	// Webhook checks
	if assetType == string(AssetWebhookEvent) {
		missing = append(missing, "webhook_payload")
		hints = append(hints, "Define the payload schema for webhook event "+item.Title)
	}

	// Use case acceptance criteria check
	if assetType == string(AssetUseCase) {
		if item.AcceptanceCriteria == "" {
			missing = append(missing, "acceptance_criteria")
			hints = append(hints, "Define acceptance criteria (Problem statement) for "+item.Title)
		}
	}

	// Provenance completeness
	if item.Provenance.TripleRef == nil {
		missing = append(missing, "provenance")
		hints = append(hints, "No source triple reference — item may be disconnected from pipeline")
	}

	if len(missing) == 0 {
		return nil
	}

	return &FeedbackItem{
		Title:         item.Title,
		Coordinate:    coordName,
		AssetType:     assetType,
		MissingFields: missing,
		Hints:         hints,
		Fidelity:      itemFidelity(item),
		Priority:      itemPriority(assetType, missing),
	}
}

// itemFidelity computes a 0-1 completeness score for a requirement item.
// 1.0 = has typed params, acceptance criteria, full provenance.
func itemFidelity(item RequirementItem) float64 {
	score := 0.0
	checks := 0.0

	// Has provenance
	checks++
	if item.Provenance.TripleRef != nil {
		score++
	}

	// Has description beyond title
	checks++
	if len(item.Description) > len(item.Title)+10 {
		score++
	}

	// Asset-specific checks
	switch item.AssetType {
	case string(AssetAPIEndpoint):
		checks++
		if body := ParseCurlBody(item.Description); body != "" {
			if params := InferJSONFieldTypes(body); params != nil {
				score++
			}
		}
	case string(AssetUseCase):
		checks++
		if item.AcceptanceCriteria != "" {
			score++
		}
	case string(AssetCLICommand):
		checks++
		if strings.Contains(item.Title, "--") {
			score++
		}
	}

	// Dependencies
	checks++
	if len(item.DependsOn) > 0 || len(item.MVPPath) > 0 {
		score++
	}

	if checks == 0 {
		return 0
	}
	return round4(score / checks)
}

// itemPriority returns priority based on asset type and missing fields.
// Lower = more urgent. API body gaps are most urgent.
func itemPriority(assetType string, missing []string) int {
	for _, m := range missing {
		if m == "api_body_schema" {
			return 0
		}
	}
	for _, m := range missing {
		if m == "acceptance_criteria" {
			return 1
		}
	}
	for _, m := range missing {
		if m == "webhook_payload" {
			return 2
		}
	}
	return 3
}
