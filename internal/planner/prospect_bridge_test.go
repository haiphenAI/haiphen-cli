package planner

import (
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
