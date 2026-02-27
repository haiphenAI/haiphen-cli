package report

import (
	"strings"
	"testing"

	"github.com/haiphen/haiphen-cli/internal/planner"
)

func TestRequirementsToLaTeX_Tier3Fields(t *testing.T) {
	doc := &planner.RequirementsDoc{
		Provenance: planner.ProvenanceSummary{RequirementCount: 1, CoordinateCount: 1},
		Coordinates: []planner.CoordinateRequirement{
			{
				Name: "detect", DisplayName: "Detection", Mass: 1.0, Damping: 0.1,
				Items: []planner.RequirementItem{
					{
						Title:       "Detect anomalies",
						Description: "Monitor for anomalous patterns",
						Tier:        2,
						Score:       0.85,
						Solution:    "Deploy ML anomaly detector",
						MVPComposition: map[string]int{
							"cli/deploy": 2,
							"api/webhook": 1,
						},
						IntegrationObjects: []string{"event_bus", "alert_sink"},
						EffortSignal:       &planner.EffortSignal{Mass: 1.5, Force: 3.2},
					},
				},
			},
		},
	}

	out := RequirementsToLaTeX(doc)

	checks := []string{
		"Solution: Deploy ML anomaly detector",
		"MVP scope:",
		"cli/deploy",
		"api/webhook",
		"Integration:",
		"event\\_bus",
		"alert\\_sink",
		"Effort: mass=1.50, peak force=3.2",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

func TestRequirementsToLaTeX_TrajectorySection(t *testing.T) {
	doc := &planner.RequirementsDoc{
		Provenance: planner.ProvenanceSummary{RequirementCount: 1, CoordinateCount: 1},
		Coordinates: []planner.CoordinateRequirement{
			{Name: "c1", DisplayName: "Coord1", Mass: 1.0},
		},
	}

	traj := &planner.TrajectoryData{
		Converged:       true,
		Iterations:      12,
		ClassicalAction: 0.4567,
		EOMResidual:     1.23e-5,
		Phases: []planner.TrajPhase{
			{
				Phase: 1,
				Time:  []float64{0.0, 0.5},
				Forces: map[string]float64{
					"detect": 2.1,
					"respond": 3.7,
				},
			},
			{
				Phase: 2,
				Time:  []float64{0.5, 1.0},
				Forces: map[string]float64{
					"detect": 0.5,
				},
			},
		},
		Coordinates: []planner.TrajCoord{
			{Name: "detect", Values: []float64{0.0, 0.3, 0.8}},
			{Name: "respond", Values: []float64{0.1, 0.5, 0.9}},
		},
	}

	out := RequirementsToLaTeX(doc, traj)

	checks := []string{
		"Solver Dynamics",
		"converged in 12 iterations",
		"Classical action $S = 0.4567$",
		"EOM residual $= 1.23e-05$",
		"P1",
		"P2",
		"Coordinate Evolution",
		"detect",
		"0.000",
		"0.800",
		"respond",
		"0.100",
		"0.900",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

func TestRequirementsToLaTeX_NilTrajectory(t *testing.T) {
	doc := &planner.RequirementsDoc{
		Provenance: planner.ProvenanceSummary{RequirementCount: 1, CoordinateCount: 1},
		Coordinates: []planner.CoordinateRequirement{
			{Name: "c1", DisplayName: "Coord1", Mass: 1.0},
		},
	}

	// No trajectory — should still work, no Solver Dynamics section
	out := RequirementsToLaTeX(doc)
	if strings.Contains(out, "Solver Dynamics") {
		t.Error("should not contain Solver Dynamics without trajectory")
	}

	// Nil trajectory pointer — same
	out2 := RequirementsToLaTeX(doc, nil)
	if strings.Contains(out2, "Solver Dynamics") {
		t.Error("should not contain Solver Dynamics with nil trajectory")
	}
}

func TestParseMermaidBlocks(t *testing.T) {
	md := `# Architecture: Test

## System Overview

` + "```mermaid" + `
flowchart LR
    A["Node A"]
    B["Node B"]
    A --> B
` + "```" + `

## Detection

` + "```mermaid" + `
flowchart TD
    D1["Detect"]
    D2["Alert"]
    D1 --> D2
` + "```" + `

## Feature Inventory

Some table here, no mermaid.
`

	result := ParseMermaidBlocks(md)

	if len(result) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(result))
	}
	if _, ok := result["System Overview"]; !ok {
		t.Error("missing 'System Overview' key")
	}
	if _, ok := result["Detection"]; !ok {
		t.Error("missing 'Detection' key")
	}
	if !strings.Contains(result["System Overview"], "flowchart LR") {
		t.Error("System Overview should contain flowchart LR")
	}
	if !strings.Contains(result["Detection"], "flowchart TD") {
		t.Error("Detection should contain flowchart TD")
	}
	// Feature Inventory has no mermaid block
	if _, ok := result["Feature Inventory"]; ok {
		t.Error("Feature Inventory should not have a mermaid block")
	}
}

func TestRenderSystemOverviewTikZ(t *testing.T) {
	doc := &planner.RequirementsDoc{
		Coordinates: []planner.CoordinateRequirement{
			{Name: "detect", DisplayName: "detect_evaluate", Mass: 2.5, Items: []planner.RequirementItem{{Title: "a"}, {Title: "b"}}},
			{Name: "respond", DisplayName: "respond_mitigate", Mass: 1.2, Items: []planner.RequirementItem{{Title: "c"}}},
		},
		Couplings: []planner.CouplingSpec{
			{
				Coordinates:   []string{"detect", "respond"},
				SharedObjects: []string{"event_bus", "alert"},
				Strength:      0.8,
			},
		},
	}

	out := renderSystemOverviewTikZ(doc)

	checks := []string{
		"\\begin{figure*}",
		"coordbox",
		"haiphenRed", // mass 2.5 > 2.0
		"c0",
		"c1",
		"event\\_bus, alert", // coupling label
		"\\end{figure*}",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}

	// Nil doc produces empty
	if out := renderSystemOverviewTikZ(nil); out != "" {
		t.Error("nil doc should produce empty string")
	}
}

func TestRenderTierDistributionTikZ(t *testing.T) {
	doc := &planner.RequirementsDoc{
		Coordinates: []planner.CoordinateRequirement{
			{
				Name: "detect", DisplayName: "Detection",
				Items: []planner.RequirementItem{
					{Tier: 0}, {Tier: 0}, {Tier: 1}, {Tier: 2}, {Tier: 3},
				},
			},
			{
				Name: "respond", DisplayName: "Response",
				Items: []planner.RequirementItem{
					{Tier: 1}, {Tier: 2}, {Tier: 3}, {Tier: 3},
				},
			},
		},
	}

	out := renderTierDistributionTikZ(doc)

	checks := []string{
		"ybar stacked",
		"Detection",
		"Response",
		"Primitives",
		"Components",
		"Services",
		"Products",
		"\\begin{figure}",
		"\\end{figure}",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}

	// Nil doc produces empty
	if out := renderTierDistributionTikZ(nil); out != "" {
		t.Error("nil doc should produce empty string")
	}
}

func TestRenderTrajectoryProse(t *testing.T) {
	traj := &planner.TrajectoryData{
		Converged:       true,
		Iterations:      15,
		ClassicalAction: 1.234,
		Phases: []planner.TrajPhase{
			{Phase: 1, Forces: map[string]float64{"detect": 5.0, "respond": 2.0}},
			{Phase: 2, Forces: map[string]float64{"detect": 1.0}},
		},
		Coordinates: []planner.TrajCoord{
			{Name: "detect", Values: []float64{0.0, 0.5, 0.9}},
			{Name: "respond", Values: []float64{0.0, 0.3, 0.6}},
		},
	}

	out := renderTrajectoryProse(traj)

	checks := []string{
		"Solver Dynamics",
		"converged in 15 iterations",
		"$S = 1.2340$",
		"Peak force 5.0 occurred in phase 1",
		"1 of 2 coordinates",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}

	// Nil trajectory produces empty
	if out := renderTrajectoryProse(nil); out != "" {
		t.Error("nil traj should produce empty string")
	}
}

func TestFilterMermaidTiers(t *testing.T) {
	mermaid := `flowchart TD
    subgraph c0_t0 ["Primitives (CLI, Deploy)"]
        c0_feat_3["haiphen login"]
        c0_feat_7["haiphen broker init"]
    end
    subgraph c0_t1 ["Components (API, Webhooks)"]
        c0_feat_11["entry.signal"]
    end
    subgraph c0_t2 ["Services (Features, Steps)"]
        c0_feat_4["Encrypted credentials"]
        c0_feat_5["KPI sync"]
    end
    subgraph c0_t3 ["Products (Use Cases)"]
        c0_feat_0("RIA Technology Stack")
    end
    c0_feat_4 --> c0_feat_11
    c0_feat_5 --> c0_feat_3
    c0_feat_0 --> c0_feat_4
    style c0_feat_3 fill:#95a5a6,color:#fff
    style c0_feat_0 fill:#2ecc71,color:#fff,stroke:#27ae60`

	filtered := filterMermaidTiers(mermaid, 2)

	// Should keep tier 2 and 3
	if !strings.Contains(filtered, "Services") {
		t.Error("should keep Services subgraph")
	}
	if !strings.Contains(filtered, "Products") {
		t.Error("should keep Products subgraph")
	}
	if !strings.Contains(filtered, "c0_feat_4") {
		t.Error("should keep tier 2 node c0_feat_4")
	}
	if !strings.Contains(filtered, "c0_feat_0") {
		t.Error("should keep tier 3 node c0_feat_0")
	}

	// Should strip tier 0 and 1
	if strings.Contains(filtered, "Primitives") {
		t.Error("should strip Primitives subgraph")
	}
	if strings.Contains(filtered, "Components") {
		t.Error("should strip Components subgraph")
	}
	if strings.Contains(filtered, "c0_feat_3") {
		t.Error("should strip tier 0 node c0_feat_3")
	}
	if strings.Contains(filtered, "c0_feat_11") {
		t.Error("should strip tier 1 node c0_feat_11")
	}

	// Edge c0_feat_4 --> c0_feat_11 should be stripped (c0_feat_11 excluded)
	if strings.Contains(filtered, "c0_feat_11") {
		t.Error("edge to excluded node should be stripped")
	}

	// Edge c0_feat_0 --> c0_feat_4 should be kept (both tier 2+)
	if !strings.Contains(filtered, "c0_feat_0 --> c0_feat_4") {
		t.Error("edge between kept nodes should be preserved")
	}

	// No filtering needed — minTier=0 keeps everything
	all := filterMermaidTiers(mermaid, 0)
	if !strings.Contains(all, "Primitives") {
		t.Error("minTier=0 should keep everything")
	}
}

func TestRenderCouplingsList(t *testing.T) {
	doc := &planner.RequirementsDoc{
		Coordinates: []planner.CoordinateRequirement{
			{Name: "detect", DisplayName: "detect_evaluate"},
			{Name: "respond", DisplayName: "respond_mitigate"},
		},
		Couplings: []planner.CouplingSpec{
			{
				Coordinates:   []string{"detect", "respond"},
				SharedObjects: []string{"event_bus", "alert_sink"},
			},
		},
	}

	out := renderCouplingsList(doc)

	checks := []string{
		"Couplings",
		"Detect Evaluate",
		"Respond Mitigate",
		"event\\_bus, alert\\_sink",
		"$\\leftrightarrow$",
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}

	// No couplings → empty
	docNoCpl := &planner.RequirementsDoc{
		Coordinates: []planner.CoordinateRequirement{{Name: "c1"}},
	}
	if out := renderCouplingsList(docNoCpl); out != "" {
		t.Error("no couplings should produce empty string")
	}
}

func TestRenderPlanReport_NewSections(t *testing.T) {
	doc := &planner.RequirementsDoc{
		Coordinates: []planner.CoordinateRequirement{
			{
				Name: "detect", DisplayName: "detect_evaluate", Mass: 2.1,
				Items: []planner.RequirementItem{
					{Title: "a", Tier: 0}, {Title: "b", Tier: 1}, {Title: "c", Tier: 2, AssetType: "feature"},
				},
			},
			{
				Name: "respond", DisplayName: "respond_mitigate", Mass: 1.0,
				Items: []planner.RequirementItem{
					{Title: "d", Tier: 3, AssetType: "use_case", Description: "Use case D"},
				},
			},
		},
		Couplings: []planner.CouplingSpec{
			{Coordinates: []string{"detect", "respond"}, SharedObjects: []string{"bus"}, Strength: 0.5},
		},
	}
	traj := &planner.TrajectoryData{
		Converged:       true,
		Iterations:      10,
		ClassicalAction: 0.5,
		Phases:          []planner.TrajPhase{{Phase: 1, Forces: map[string]float64{"detect": 3.0}}},
		Coordinates:     []planner.TrajCoord{{Name: "detect", Values: []float64{0.0, 0.9}}},
	}
	// Mermaid with tier 2+ content so it survives filtering
	mermaidMap := map[string]string{
		"detect_evaluate": "flowchart TD\n" +
			"    subgraph c0_t2 [\"Services (Features, Steps)\"]\n" +
			"        c0_X[\"Feature X\"]\n" +
			"    end\n" +
			"    subgraph c0_t3 [\"Products (Use Cases)\"]\n" +
			"        c0_Y(\"Product Y\")\n" +
			"    end\n" +
			"    c0_Y --> c0_X",
	}
	rctx := &PlanReportContext{
		EntityName:      "TestCorp",
		MermaidDiagrams: mermaidMap,
	}

	out := RenderPlanReport("TestCorp", doc, traj, rctx)

	checks := []string{
		"figure*",               // system overview
		"Couplings",             // couplings list
		"Pipeline Architecture", // tier section
		"ybar stacked",          // tier chart
		"Solver Dynamics",       // trajectory prose
		"Key Workstream",        // coordinate DAG section
		"resizebox",             // full-width DAG scaling
		"twocolumn",             // full-width layout wrapper
		"captionof",             // figure caption outside float
	}
	for _, want := range checks {
		if !strings.Contains(out, want) {
			t.Errorf("RenderPlanReport output missing %q", want)
		}
	}
}
