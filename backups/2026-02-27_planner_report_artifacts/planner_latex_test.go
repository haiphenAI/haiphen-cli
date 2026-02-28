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
