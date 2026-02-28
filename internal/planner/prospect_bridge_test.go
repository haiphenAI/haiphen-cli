package planner

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProspectContextFromText_Basic(t *testing.T) {
	_, services := testCorpus()
	ctx := ProspectContextFromText(
		"Acme Corp",
		"Our trading infrastructure has unpatched CVE vulnerabilities in production",
		"Automated vulnerability scanning with remediation tracking and compliance reporting",
		services,
		"finance",
	)

	if ctx == nil {
		t.Fatal("expected non-nil context")
	}
	if ctx.EntityName != "Acme Corp" {
		t.Errorf("entity = %q, want %q", ctx.EntityName, "Acme Corp")
	}
	if len(ctx.ServiceScores) == 0 {
		t.Error("expected non-empty service scores from TF-IDF matching")
	}
	// "secure" service should score highest given vulnerability/CVE/compliance terms
	secureScore := ctx.ServiceScores["secure"]
	if secureScore <= 0 {
		t.Error("expected positive score for 'secure' service")
	}
	for svc, score := range ctx.ServiceScores {
		if svc != "secure" && score > secureScore {
			t.Errorf("service %q (%.3f) scored higher than 'secure' (%.3f)", svc, score, secureScore)
		}
	}
	if len(ctx.Requirements) != 2 {
		t.Errorf("expected 2 requirements, got %d", len(ctx.Requirements))
	}
	if len(ctx.Findings) == 0 {
		t.Error("expected non-empty findings from matched use cases")
	}
}

func TestProspectContextFromText_EmptyProblem(t *testing.T) {
	_, services := testCorpus()
	ctx := ProspectContextFromText("Test", "", "solution only", services, "finance")

	if ctx == nil {
		t.Fatal("expected non-nil context")
	}
	// Should still produce a context, though with potentially fewer matches
	if ctx.EntityName != "Test" {
		t.Errorf("entity = %q, want %q", ctx.EntityName, "Test")
	}
	if len(ctx.Requirements) != 2 {
		t.Errorf("expected 2 requirements (even with empty problem), got %d", len(ctx.Requirements))
	}
}

func TestProspectContextFromText_NoServices(t *testing.T) {
	ctx := ProspectContextFromText("Test", "problem", "solution", nil, "finance")
	if ctx == nil {
		t.Fatal("expected non-nil context")
	}
	if len(ctx.ServiceScores) != 0 {
		t.Errorf("expected empty service scores with nil services, got %d", len(ctx.ServiceScores))
	}
}

// ---- Stage 4: Interview Mode Tests ----

func TestProspectToMissionText_WithConstraints(t *testing.T) {
	ctx := &ProspectContext{
		EntityName:    "TestCo",
		Summary:       "Test summary",
		ServiceScores: map[string]float64{"secure": 80},
		Findings:      map[string]string{"secure": "found vulns"},
		Requirements:  []string{"fix vulns"},
		Constraints:   []string{"[Regulatory] SOC2 compliance required", "[Timeline] Q1 deadline"},
	}

	text := ProspectToMissionText(ctx)

	if !strings.Contains(text, "Constraints and sub-problems:") {
		t.Error("missing constraints section header")
	}
	if !strings.Contains(text, "SOC2 compliance required") {
		t.Error("missing constraint content")
	}
	if !strings.Contains(text, "Q1 deadline") {
		t.Error("missing second constraint")
	}
}

func TestProspectToMissionText_WithEdgeCases(t *testing.T) {
	ctx := &ProspectContext{
		EntityName:    "TestCo",
		Summary:       "Test summary",
		ServiceScores: map[string]float64{},
		Findings:      map[string]string{},
		EdgeCases:     []string{"Total data loss during migration", "API rate limiting under load"},
	}

	text := ProspectToMissionText(ctx)

	if !strings.Contains(text, "Edge cases and failure scenarios:") {
		t.Error("missing edge cases section header")
	}
	if !strings.Contains(text, "Total data loss during migration") {
		t.Error("missing edge case content")
	}
	if !strings.Contains(text, "API rate limiting under load") {
		t.Error("missing second edge case")
	}
}

func TestProspectToMissionText_WithStakeholders(t *testing.T) {
	ctx := &ProspectContext{
		EntityName:    "TestCo",
		Summary:       "Test summary",
		ServiceScores: map[string]float64{},
		Findings:      map[string]string{},
		Stakeholders:  []string{"Existing CRM system", "Payment gateway (Stripe)"},
	}

	text := ProspectToMissionText(ctx)

	if !strings.Contains(text, "Stakeholders and existing integrations:") {
		t.Error("missing stakeholders section header")
	}
	if !strings.Contains(text, "Existing CRM system") {
		t.Error("missing stakeholder content")
	}
	if !strings.Contains(text, "Payment gateway (Stripe)") {
		t.Error("missing second stakeholder")
	}
}

func TestProspectContext_InterviewFieldsRoundTrip(t *testing.T) {
	ctx := &ProspectContext{
		EntityName:    "RoundTripCo",
		Summary:       "round trip test",
		ServiceScores: map[string]float64{"secure": 50},
		Findings:      map[string]string{},
		Constraints:   []string{"[Regulatory] GDPR", "[Budget] $50k max"},
		EdgeCases:     []string{"Network partition", "Clock skew"},
		Stakeholders:  []string{"Kafka cluster", "PostgreSQL"},
	}

	// Marshal
	data, err := json.Marshal(ctx)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Unmarshal
	var ctx2 ProspectContext
	if err := json.Unmarshal(data, &ctx2); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if len(ctx2.Constraints) != 2 {
		t.Errorf("constraints: expected 2, got %d", len(ctx2.Constraints))
	}
	if len(ctx2.EdgeCases) != 2 {
		t.Errorf("edge cases: expected 2, got %d", len(ctx2.EdgeCases))
	}
	if len(ctx2.Stakeholders) != 2 {
		t.Errorf("stakeholders: expected 2, got %d", len(ctx2.Stakeholders))
	}

	// Verify content round-trips
	if ctx2.Constraints[0] != "[Regulatory] GDPR" {
		t.Errorf("constraint[0] = %q", ctx2.Constraints[0])
	}
	if ctx2.EdgeCases[1] != "Clock skew" {
		t.Errorf("edge_case[1] = %q", ctx2.EdgeCases[1])
	}
	if ctx2.Stakeholders[0] != "Kafka cluster" {
		t.Errorf("stakeholder[0] = %q", ctx2.Stakeholders[0])
	}
}
