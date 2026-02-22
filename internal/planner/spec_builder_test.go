package planner

import (
	"encoding/json"
	"testing"
)

func TestBuildProblemSpec(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	scores := ScoreNodes(dag)
	config := DefaultPlanConfig()
	config.Name = "test-problem"

	result := BuildProblemSpec(dag, scores, nil, ts, config, nil)

	if result.ProblemSpec == nil {
		t.Fatal("ProblemSpec is nil")
	}

	// Verify required fields
	name, ok := result.ProblemSpec["name"].(string)
	if !ok || name != "test-problem" {
		t.Errorf("name = %v, want test-problem", result.ProblemSpec["name"])
	}

	coords, ok := result.ProblemSpec["coordinates"].([]map[string]any)
	if !ok {
		t.Fatal("coordinates is not []map[string]any")
	}
	if len(coords) == 0 {
		t.Fatal("coordinates is empty")
	}

	// Each coordinate must have name, description, mass, damping, initial, final
	for _, c := range coords {
		for _, key := range []string{"name", "description", "mass", "damping", "initial", "final"} {
			if _, ok := c[key]; !ok {
				t.Errorf("coordinate %v missing field %q", c["name"], key)
			}
		}
	}
}

func TestBuildProblemSpec_Services(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	scores := ScoreNodes(dag)
	config := DefaultPlanConfig()

	result := BuildProblemSpec(dag, scores, nil, ts, config, nil)

	// Should have coordinates for graph, risk, causal
	coordNames := make(map[string]bool)
	for _, c := range result.Coordinates {
		coordNames[c.Name] = true
	}

	for _, svc := range []string{"graph", "risk", "causal"} {
		if !coordNames[svc] {
			t.Errorf("missing coordinate for service %q", svc)
		}
	}
}

func TestBuildProblemSpec_Dependencies(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	scores := ScoreNodes(dag)
	config := DefaultPlanConfig()

	result := BuildProblemSpec(dag, scores, nil, ts, config, nil)

	deps, ok := result.ProblemSpec["dependencies"]
	if !ok {
		t.Skip("no dependencies generated (may be expected for small test)")
	}

	depSlice, ok := deps.([]map[string]any)
	if !ok {
		t.Fatal("dependencies is not []map[string]any")
	}

	// graph→risk and graph→causal should exist (entity_profiles is shared)
	found := make(map[string]bool)
	for _, d := range depSlice {
		key := d["from"].(string) + "→" + d["to"].(string)
		found[key] = true
	}

	if !found["graph→risk"] {
		t.Error("missing dependency graph→risk")
	}
	if !found["graph→causal"] {
		t.Error("missing dependency graph→causal")
	}
}

func TestBuildProblemSpec_JSONSerializable(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	scores := ScoreNodes(dag)
	config := DefaultPlanConfig()

	result := BuildProblemSpec(dag, scores, nil, ts, config, nil)

	data, err := json.MarshalIndent(result.ProblemSpec, "", "  ")
	if err != nil {
		t.Fatalf("JSON marshal failed: %v", err)
	}

	// Verify it round-trips
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("JSON round-trip failed: %v", err)
	}

	if parsed["name"] != "auto-generated" {
		t.Errorf("round-trip name = %v", parsed["name"])
	}
}

func TestRunPipeline(t *testing.T) {
	text := `graph:
extract entities from SEC filings
enrich entities into entity profiles

risk:
analyze entity profiles into risk scores
compute risk scores into risk report

causal:
correlate entity profiles into causal dag
evaluate causal dag into root causes`

	config := DefaultPlanConfig()
	config.Name = "pipeline-test"

	result := RunPipeline(text, config)
	if result == nil {
		t.Fatal("RunPipeline returned nil")
	}

	if len(result.Coordinates) == 0 {
		t.Fatal("got 0 coordinates, want >= 1")
	}
	// In Tucker mode (ModeAuto with Python available), coordinates correspond to
	// latent action modes (rank_a), which may be fewer than the number of services.
	// In service mode, there would be >= 3. Accept either.
	if len(result.DiscoveredCoordinates) > 0 {
		t.Logf("Tucker mode: %d discovered coordinates", len(result.DiscoveredCoordinates))
	} else if len(result.Coordinates) < 3 {
		t.Errorf("service mode: got %d coordinates, want >= 3", len(result.Coordinates))
	}

	// Verify ProblemSpec is valid JSON
	data, err := json.MarshalIndent(result.ProblemSpec, "", "  ")
	if err != nil {
		t.Fatalf("ProblemSpec not serializable: %v", err)
	}
	t.Logf("ProblemSpec:\n%s", string(data))
}

func TestJaccardSimilarity(t *testing.T) {
	a := map[string]bool{"x": true, "y": true, "z": true}
	b := map[string]bool{"y": true, "z": true, "w": true}

	j := jaccardSimilarity(a, b)
	// intersection = {y, z} = 2, union = {x, y, z, w} = 4 → 0.5
	if j != 0.5 {
		t.Errorf("jaccard = %f, want 0.5", j)
	}
}
