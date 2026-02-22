package planner

import (
	"encoding/json"
	"fmt"
	"testing"
)

// TestWalkthrough traces the full extract pipeline step by step
// so you can see the intermediate data at each stage.
func TestWalkthrough(t *testing.T) {
	text := `graph:
extract entities from SEC filings
enrich entities into entity profiles

risk:
analyze entity profiles into risk scores

causal:
correlate entity profiles into causal dag
`

	// ---- STEP 1: Parse service sections ----
	sections := parseServiceSections(text)
	fmt.Println("=== STEP 1: Service Sections ===")
	for svc, body := range sections {
		fmt.Printf("  %q → %q\n", svc, body)
	}
	fmt.Println()

	// ---- STEP 2: Extract triples (regex matching) ----
	triples := ExtractTriplesMultiService(text)
	fmt.Println("=== STEP 2: Triples ===")
	for i, tr := range triples.Triples {
		fmt.Printf("  [%d] service=%s  (%s) --[%s]--> (%s)  conf=%.2f\n",
			i, tr.Service, tr.Input, tr.Action, tr.Output, tr.Confidence)
	}
	fmt.Printf("  Unique services: %v\n", triples.Services)
	fmt.Printf("  Unique actions:  %v\n", triples.Actions)
	fmt.Printf("  Unique objects:  %v\n", triples.Objects)
	fmt.Println()

	if len(triples.Triples) != 4 {
		t.Errorf("expected 4 triples, got %d", len(triples.Triples))
	}

	// ---- STEP 3: Build the Flow DAG ----
	dag := BuildFlowDAG(triples)
	fmt.Println("=== STEP 3: Flow DAG ===")
	fmt.Printf("  Nodes (%d):\n", len(dag.Nodes))
	for id, n := range dag.Nodes {
		fmt.Printf("    %-20s  in=%d  out=%d  service=%s\n", id, n.InDegree, n.OutDegree, n.Service)
	}
	fmt.Printf("  Edges (%d):\n", len(dag.Edges))
	for _, e := range dag.Edges {
		fmt.Printf("    (%s) --[%s]--> (%s)  service=%s\n", e.FromID, e.Action, e.ToID, e.Service)
	}
	fmt.Println()

	// ---- STEP 3b: Topological order ----
	order := dag.TopologicalOrder()
	fmt.Println("=== STEP 3b: Topological Order ===")
	for i, id := range order {
		fmt.Printf("  %d. %s\n", i+1, id)
	}
	fmt.Println()

	// ---- STEP 3c: Cross-service edges ----
	cross := dag.CrossServiceEdges()
	fmt.Println("=== STEP 3c: Cross-Service Dependencies ===")
	for _, e := range cross {
		fmt.Printf("  %s → %s  (via %s)\n", e.FromID, e.ToID, e.Action)
	}
	fmt.Println()

	// ---- STEP 4: Build the tensor ----
	tensor := BuildTensor(triples)
	fmt.Println("=== STEP 4: Tensor (Service × Action × Object) ===")
	fmt.Printf("  Dimensions: %d services × %d actions × %d objects = %d cells\n",
		tensor.DimS, tensor.DimA, tensor.DimO, len(tensor.Data))
	fmt.Printf("  Density: %.1f%% non-zero\n", tensor.Density()*100)
	fmt.Println()
	// Print non-zero entries
	fmt.Println("  Non-zero entries T[s,a,o] = 1:")
	for si, svc := range tensor.Services {
		for ai, act := range tensor.Actions {
			for oi, obj := range tensor.Objects {
				idx := si*tensor.DimA*tensor.DimO + ai*tensor.DimO + oi
				if tensor.Data[idx] != 0 {
					fmt.Printf("    T[%s, %s, %s] = 1\n", svc, act, obj)
				}
			}
		}
	}
	fmt.Println()

	// ---- STEP 5: Score nodes ----
	scores := ScoreNodes(dag)
	fmt.Println("=== STEP 5: Node Scores ===")
	fmt.Printf("  %-20s  %8s  %8s  %8s  %8s\n", "Node", "Priority", "Blast", "Conc", "Score")
	for _, s := range scores {
		fmt.Printf("  %-20s  %8.4f  %8.4f  %8.4f  %8.4f\n",
			s.NodeID, s.Priority, s.BlastRadius, s.Concentration, s.Composite)
	}
	fmt.Println()

	// ---- STEP 6: Build ProblemSpec ----
	config := DefaultPlanConfig()
	config.Name = "walkthrough"
	result := BuildProblemSpec(dag, scores, nil, triples, config, nil)

	specJSON, _ := json.MarshalIndent(result.ProblemSpec, "", "  ")
	fmt.Println("=== STEP 6: ProblemSpec (final output) ===")
	fmt.Println(string(specJSON))
}
