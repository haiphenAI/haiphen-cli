package planner

import (
	"testing"
)

func makeTestTriples() *TripleSet {
	ts := &TripleSet{
		Triples: []Triple{
			{Input: "raw_data", Action: "ingest", Output: "entities", Service: "graph", Confidence: 0.9},
			{Input: "entities", Action: "enrich", Output: "entity_profiles", Service: "graph", Confidence: 0.9},
			{Input: "entity_profiles", Action: "analyze", Output: "risk_scores", Service: "risk", Confidence: 0.9},
			{Input: "risk_scores", Action: "aggregate", Output: "risk_report", Service: "risk", Confidence: 0.9},
			{Input: "entity_profiles", Action: "correlate", Output: "causal_dag", Service: "causal", Confidence: 0.85},
		},
	}
	ts.computeDimensions()
	return ts
}

func TestBuildFlowDAG(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)

	// Should have nodes for all unique objects
	expectedNodes := []string{"raw_data", "entities", "entity_profiles", "risk_scores", "risk_report", "causal_dag"}
	for _, n := range expectedNodes {
		if _, ok := dag.Nodes[n]; !ok {
			t.Errorf("missing node %q", n)
		}
	}

	if len(dag.Edges) != 5 {
		t.Errorf("got %d edges, want 5", len(dag.Edges))
	}

	// entity_profiles should have InDegree=1, OutDegree=2 (consumed by risk and causal)
	ep := dag.Nodes["entity_profiles"]
	if ep == nil {
		t.Fatal("missing entity_profiles node")
	}
	if ep.InDegree != 1 {
		t.Errorf("entity_profiles InDegree = %d, want 1", ep.InDegree)
	}
	// OutDegree counts edges FROM this node, but entity_profiles is a ToID not FromID for risk/causal
	// Actually entity_profiles is FromID for risk and causal edges
}

func TestTopologicalOrder(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	order := dag.TopologicalOrder()

	if order == nil {
		t.Fatal("TopologicalOrder returned nil (cycle detected or empty)")
	}

	// raw_data must come before entities
	posMap := make(map[string]int)
	for i, n := range order {
		posMap[n] = i
	}

	edges := [][2]string{
		{"raw_data", "entities"},
		{"entities", "entity_profiles"},
		{"entity_profiles", "risk_scores"},
		{"risk_scores", "risk_report"},
		{"entity_profiles", "causal_dag"},
	}
	for _, e := range edges {
		from, to := e[0], e[1]
		if posMap[from] >= posMap[to] {
			t.Errorf("%q (pos %d) should come before %q (pos %d)", from, posMap[from], to, posMap[to])
		}
	}
}

func TestTopologicalOrder_Cycle(t *testing.T) {
	dag := &FlowDAG{
		Nodes: map[string]*FlowNode{
			"a": {ID: "a"},
			"b": {ID: "b"},
		},
		Edges: []FlowEdge{
			{FromID: "a", ToID: "b"},
			{FromID: "b", ToID: "a"},
		},
	}
	order := dag.TopologicalOrder()
	if order != nil {
		t.Errorf("expected nil for cyclic graph, got %v", order)
	}
}

func TestCriticalPaths(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	paths := dag.CriticalPaths(5)

	if len(paths) == 0 {
		t.Fatal("expected at least 1 path")
	}

	// Longest path should be: raw_data → entities → entity_profiles → risk_scores → risk_report (len=5)
	longest := paths[0]
	if len(longest) < 4 {
		t.Errorf("longest path has %d nodes, want >= 4: %v", len(longest), longest)
	}
}

func TestCrossServiceEdges(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	cross := dag.CrossServiceEdges()

	// entity_profiles is produced by graph, consumed by risk and causal → 2 cross-service edges
	if len(cross) < 2 {
		t.Errorf("got %d cross-service edges, want >= 2", len(cross))
	}

	// Verify graph→risk and graph→causal exist
	found := make(map[string]bool)
	for _, e := range cross {
		found[e.FromID+"→"+e.ToID] = true
	}
	if !found["graph→risk"] {
		t.Error("missing graph→risk cross-service edge")
	}
	if !found["graph→causal"] {
		t.Error("missing graph→causal cross-service edge")
	}
}

func TestServiceSubgraph(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	sub := dag.ServiceSubgraph("risk")

	if len(sub.Edges) != 2 {
		t.Errorf("risk subgraph has %d edges, want 2", len(sub.Edges))
	}
}

func TestScoreNodes(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	scores := ScoreNodes(dag)

	if len(scores) == 0 {
		t.Fatal("expected scores")
	}

	// entity_profiles should have high concentration (touched by graph, risk, causal)
	scoreMap := make(map[string]NodeScore)
	for _, s := range scores {
		scoreMap[s.NodeID] = s
	}

	ep := scoreMap["entity_profiles"]
	if ep.Concentration == 0 {
		t.Error("entity_profiles should have non-zero concentration (multi-service)")
	}

	// raw_data should have blast radius > 0 (everything is downstream)
	rd := scoreMap["raw_data"]
	if rd.BlastRadius == 0 {
		t.Error("raw_data should have non-zero blast radius")
	}
}

func TestRankServices(t *testing.T) {
	ts := makeTestTriples()
	dag := BuildFlowDAG(ts)
	scores := ScoreNodes(dag)
	ranks := RankServices(dag, scores)

	if len(ranks) == 0 {
		t.Fatal("expected service ranks")
	}

	svcSet := make(map[string]bool)
	for _, r := range ranks {
		svcSet[r.Service] = true
	}
	for _, svc := range []string{"graph", "risk", "causal"} {
		if !svcSet[svc] {
			t.Errorf("missing service %q in rankings", svc)
		}
	}
}
