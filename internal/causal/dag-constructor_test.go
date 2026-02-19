package causal

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
)

// ---------- Helper ----------

// makeEvent creates an event with the given fields.
func makeEvent(id string, tsNS int64, source, eventType string) Event {
	return Event{
		ID:          id,
		TimestampNS: tsNS,
		Source:      source,
		EventType:   eventType,
	}
}

// makeEventWithPayload creates an event with a payload.
func makeEventWithPayload(id string, tsNS int64, source, eventType string, payload map[string]any) Event {
	return Event{
		ID:          id,
		TimestampNS: tsNS,
		Source:      source,
		EventType:   eventType,
		Payload:     payload,
	}
}

// hasEdge checks if the DAG contains an edge from→to with the given type.
func hasEdge(dag *CausalDAG, fromID, toID string, edgeType EdgeType) bool {
	for _, e := range dag.Edges {
		if e.FromID == fromID && e.ToID == toID && e.Type == edgeType {
			return true
		}
	}
	return false
}

// hasAnyEdge checks if the DAG contains any edge from→to.
func hasAnyEdge(dag *CausalDAG, fromID, toID string) bool {
	for _, e := range dag.Edges {
		if e.FromID == fromID && e.ToID == toID {
			return true
		}
	}
	return false
}

// isRoot checks if a node ID is in the root candidates.
func isRoot(dag *CausalDAG, nodeID string) bool {
	for _, r := range dag.RootCandidates {
		if r == nodeID {
			return true
		}
	}
	return false
}

// ---------- Test: Simple 5-Event Sequence ----------

func TestConstruct_Simple5EventSequence(t *testing.T) {
	// 5 events from the same source, sequential, within lag window.
	baseNS := int64(1_000_000_000_000) // 1s in ns
	events := []Event{
		makeEvent("e1", baseNS+0, "exchange-a", "price_update"),
		makeEvent("e2", baseNS+1000, "exchange-a", "signal"),      // +1μs
		makeEvent("e3", baseNS+2000, "exchange-a", "order_submit"), // +2μs
		makeEvent("e4", baseNS+3000, "exchange-a", "order_ack"),    // +3μs
		makeEvent("e5", baseNS+5000, "exchange-a", "order_fill"),   // +5μs
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10 // 10μs window
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	// Should have 5 nodes.
	if len(dag.Nodes) != 5 {
		t.Fatalf("expected 5 nodes, got %d", len(dag.Nodes))
	}

	// Domain edges: price_update→signal, signal→order_submit,
	// order_submit→order_ack, order_ack→order_fill.
	if !hasEdge(dag, "e1", "e2", EdgeDomain) {
		t.Error("expected domain edge price_update→signal")
	}
	if !hasEdge(dag, "e2", "e3", EdgeDomain) {
		t.Error("expected domain edge signal→order_submit")
	}
	if !hasEdge(dag, "e3", "e4", EdgeDomain) {
		t.Error("expected domain edge order_submit→order_ack")
	}
	if !hasEdge(dag, "e4", "e5", EdgeDomain) {
		t.Error("expected domain edge order_ack→order_fill")
	}

	// e1 should be the only root.
	if !isRoot(dag, "e1") {
		t.Error("expected e1 to be a root candidate")
	}
	if len(dag.RootCandidates) != 1 {
		t.Errorf("expected 1 root, got %d: %v", len(dag.RootCandidates), dag.RootCandidates)
	}

	// e1 should have OutDegree > 0 and InDegree == 0.
	if dag.Nodes["e1"].InDegree != 0 {
		t.Errorf("e1 InDegree = %d, want 0", dag.Nodes["e1"].InDegree)
	}
	if dag.Nodes["e1"].OutDegree == 0 {
		t.Error("e1 OutDegree should be > 0")
	}

	// e5 should have InDegree > 0 and OutDegree == 0.
	if dag.Nodes["e5"].OutDegree != 0 {
		t.Errorf("e5 OutDegree = %d, want 0", dag.Nodes["e5"].OutDegree)
	}
	if dag.Nodes["e5"].InDegree == 0 {
		t.Error("e5 InDegree should be > 0")
	}
}

// ---------- Test: Clock Skew Correction ----------

func TestConstruct_ClockSkewCorrection(t *testing.T) {
	// Two sources with a known 50μs clock offset.
	// Source B's clock is 50μs ahead of source A.
	baseNS := int64(1_000_000_000_000)
	skewNS := int64(50_000) // 50μs in ns

	events := []Event{
		// Source A events (reference clock).
		makeEvent("a1", baseNS+0, "source-a", "order_submit"),
		makeEvent("a2", baseNS+100_000, "source-a", "price_update"), // +100μs

		// Source B events (clock is 50μs ahead).
		// B's order_ack should logically follow A's order_submit.
		makeEvent("b1", baseNS+50_000+skewNS, "source-b", "order_ack"), // true: +50μs, measured: +100μs
		makeEvent("b2", baseNS+200_000+skewNS, "source-b", "order_fill"), // true: +200μs, measured: +250μs
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 500 // 500μs window
	cfg.ClockSkewUS = 100
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	// After skew correction, the ordering should be preserved.
	if len(dag.Nodes) != 4 {
		t.Fatalf("expected 4 nodes, got %d", len(dag.Nodes))
	}

	// Domain edge: order_submit → order_ack should exist.
	if !hasEdge(dag, "a1", "b1", EdgeDomain) {
		t.Error("expected domain edge order_submit→order_ack after skew correction")
	}

	// Domain edge: order_ack → order_fill should exist.
	if !hasEdge(dag, "b1", "b2", EdgeDomain) {
		t.Error("expected domain edge order_ack→order_fill after skew correction")
	}
}

func TestClockSkewCorrection_KnownOffsets(t *testing.T) {
	// Test that clock skew correction brings events within tolerance.
	baseNS := int64(1_000_000_000_000)
	// Source B is 80μs ahead.
	skewNS := int64(80_000)

	events := []Event{
		makeEvent("a1", baseNS, "src-a", "order_submit"),
		makeEvent("a2", baseNS+200_000, "src-a", "order_submit"),
		makeEvent("b1", baseNS+100_000+skewNS, "src-b", "order_ack"),
		makeEvent("b2", baseNS+300_000+skewNS, "src-b", "order_ack"),
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 1000
	cfg.ClockSkewUS = 100
	dc := NewDAGConstructor(cfg)

	// Run clock skew correction.
	sorted := dc.sortEvents(events)
	corrected := dc.correctClockSkew(sorted)

	// After correction, b1 should be closer to a1+100μs than before.
	var b1Corrected, a1Corrected int64
	for _, e := range corrected {
		if e.ID == "b1" {
			b1Corrected = e.TimestampNS
		}
		if e.ID == "a1" {
			a1Corrected = e.TimestampNS
		}
	}

	lagUS := (b1Corrected - a1Corrected) / 1000
	// The lag should be less than the uncorrected lag of 180μs.
	if lagUS >= 180 {
		t.Errorf("clock skew correction did not reduce lag: got %dμs", lagUS)
	}
}

// ---------- Test: Granger Causality ----------

func TestGrangerCausality_CorrelatedSeries(t *testing.T) {
	// Create two series where X's inter-arrival times predict Y's.
	// X has variable spacing; Y mirrors X's spacing with a fixed lag offset.
	// This creates a genuine lead-lag structure in the IAT domain.
	baseNS := int64(1_000_000_000_000)
	rng := rand.New(rand.NewSource(42))
	n := 60

	// Build X with variable inter-arrival times.
	xTS := make([]int64, n)
	xTS[0] = baseNS
	for i := 1; i < n; i++ {
		// Variable interval: 500μs to 2500μs (in nanoseconds).
		intervalNS := int64(500_000 + rng.Intn(2_000_000))
		xTS[i] = xTS[i-1] + intervalNS
	}

	// Build Y: mirrors X's inter-arrival pattern with a 2-step lag + noise.
	// Y[i] arrives after X[i] + fixed offset, and Y's IAT tracks X's IAT
	// from 2 steps prior.
	yTS := make([]int64, n)
	yTS[0] = xTS[0] + 3_000_000 // 3ms offset
	yTS[1] = xTS[1] + 3_000_000
	for i := 2; i < n; i++ {
		// Y's IAT mirrors X's IAT from 2 steps ago + small independent noise.
		xIAT := xTS[i-2+1] - xTS[i-2]
		noise := int64(rng.Intn(200_000)) - 100_000 // +/- 100μs
		yTS[i] = yTS[i-1] + xIAT + noise
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 5000 // 5ms
	cfg.GrangerMaxLag = 5
	cfg.GrangerPThreshold = 0.05
	cfg.MinConfidence = 0.3
	dc := NewDAGConstructor(cfg)

	result := dc.grangerTest(xTS, yTS)
	if result == nil {
		t.Fatal("Granger test returned nil for correlated series")
	}
	if !result.Significant {
		t.Errorf("expected significant Granger causality (p=%.4f, threshold=%.4f)",
			result.PValue, cfg.GrangerPThreshold)
	}
	if result.PValue >= cfg.GrangerPThreshold {
		t.Errorf("p-value %.4f should be < %.4f", result.PValue, cfg.GrangerPThreshold)
	}
}

func TestGrangerCausality_UncorrelatedSeries(t *testing.T) {
	// Two independent random series should not show Granger causality.
	rng := rand.New(rand.NewSource(99))
	baseNS := int64(1_000_000_000_000)
	n := 50

	xTS := make([]int64, n)
	yTS := make([]int64, n)

	for i := 0; i < n; i++ {
		xTS[i] = baseNS + int64(i)*1_000_000 + int64(rng.Intn(500_000))
		yTS[i] = baseNS + int64(i)*1_000_000 + int64(rng.Intn(500_000))
	}

	cfg := DefaultConfig()
	cfg.GrangerMaxLag = 5
	cfg.GrangerPThreshold = 0.05
	dc := NewDAGConstructor(cfg)

	result := dc.grangerTest(xTS, yTS)
	// Either nil or not significant.
	if result != nil && result.Significant {
		t.Errorf("independent series should not show Granger causality (p=%.4f, F=%.4f)",
			result.PValue, result.FStatistic)
	}
}

func TestGrangerCausality_InsufficientData(t *testing.T) {
	cfg := DefaultConfig()
	cfg.GrangerMaxLag = 5
	dc := NewDAGConstructor(cfg)

	// Too few data points.
	xTS := []int64{1000, 2000, 3000}
	yTS := []int64{1500, 2500, 3500}

	result := dc.grangerTest(xTS, yTS)
	if result != nil {
		t.Error("expected nil result for insufficient data")
	}
}

// ---------- Test: Root Detection ----------

func TestFindRoots(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxLagUS = 100
	dc := NewDAGConstructor(cfg)

	// Two independent chains: A→B→C and D→E.
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("a", baseNS, "src", "order_submit"),
		makeEvent("b", baseNS+10_000, "src", "order_ack"),
		makeEvent("c", baseNS+20_000, "src", "order_fill"),
		makeEvent("d", baseNS+50_000, "src2", "market_halt"),
		makeEvent("e", baseNS+60_000, "src2", "order_reject"),
	}

	dag := dc.Construct(events)

	// "a" and "d" should be roots.
	if !isRoot(dag, "a") {
		t.Error("expected 'a' to be a root")
	}
	if !isRoot(dag, "d") {
		t.Error("expected 'd' to be a root")
	}

	// "c" and "e" should NOT be roots.
	if isRoot(dag, "c") {
		t.Error("'c' should not be a root")
	}
	if isRoot(dag, "e") {
		t.Error("'e' should not be a root")
	}
}

func TestFindRoots_AllIsolated(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxLagUS = 1 // Very small window: no edges.
	dc := NewDAGConstructor(cfg)

	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("x", baseNS, "src-a", "misc"),
		makeEvent("y", baseNS+1_000_000, "src-b", "misc"), // 1ms apart, well beyond 1μs window.
	}

	dag := dc.Construct(events)

	// Both should be roots (no edges).
	if len(dag.RootCandidates) != 2 {
		t.Errorf("expected 2 roots, got %d", len(dag.RootCandidates))
	}
}

// ---------- Test: Cycle Prevention ----------

func TestDAG_IsAcyclic(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxLagUS = 1000
	dc := NewDAGConstructor(cfg)

	// Create events that might cause cycles due to close timestamps.
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("e1", baseNS, "src", "price_update"),
		makeEvent("e2", baseNS+100, "src", "signal"),
		makeEvent("e3", baseNS+200, "src", "order_submit"),
		makeEvent("e4", baseNS+300, "src", "order_ack"),
		makeEvent("e5", baseNS+400, "src", "order_fill"),
	}

	dag := dc.Construct(events)

	// Verify acyclicity: topological sort should include all nodes.
	topoOrder := dag.TopologicalSort()
	if len(topoOrder) != len(dag.Nodes) {
		t.Errorf("topological sort returned %d nodes, expected %d (cycle detected)",
			len(topoOrder), len(dag.Nodes))
	}

	// Also verify with a DFS-based cycle check.
	if hasCycle(dag) {
		t.Error("DAG contains a cycle")
	}
}

// hasCycle checks for cycles using DFS.
func hasCycle(dag *CausalDAG) bool {
	adj := make(map[string][]string)
	for _, e := range dag.Edges {
		adj[e.FromID] = append(adj[e.FromID], e.ToID)
	}

	const (
		white = 0
		gray  = 1
		black = 2
	)
	color := make(map[string]int)

	var dfs func(string) bool
	dfs = func(node string) bool {
		color[node] = gray
		for _, next := range adj[node] {
			if color[next] == gray {
				return true // Back edge = cycle.
			}
			if color[next] == white && dfs(next) {
				return true
			}
		}
		color[node] = black
		return false
	}

	for id := range dag.Nodes {
		if color[id] == white {
			if dfs(id) {
				return true
			}
		}
	}
	return false
}

// ---------- Test: Simultaneous Timestamps ----------

func TestConstruct_SimultaneousTimestamps(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("s1", baseNS, "src-a", "price_update"),
		makeEvent("s2", baseNS, "src-b", "price_update"), // Same timestamp.
		makeEvent("s3", baseNS, "src-c", "signal"),        // Same timestamp.
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	// All three should be nodes.
	if len(dag.Nodes) != 3 {
		t.Fatalf("expected 3 nodes, got %d", len(dag.Nodes))
	}

	// No causal edges between simultaneous events (lag = 0, not strictly before).
	for _, e := range dag.Edges {
		fromTS := dag.Nodes[e.FromID].Event.TimestampNS
		toTS := dag.Nodes[e.ToID].Event.TimestampNS
		if fromTS > toTS {
			t.Errorf("edge %s→%s violates temporal ordering (from=%d, to=%d)",
				e.FromID, e.ToID, fromTS, toTS)
		}
	}

	// DAG must still be acyclic.
	if hasCycle(dag) {
		t.Error("DAG with simultaneous timestamps contains a cycle")
	}
}

// ---------- Test: Empty Input ----------

func TestConstruct_EmptyInput(t *testing.T) {
	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(nil)

	if len(dag.Nodes) != 0 {
		t.Errorf("expected 0 nodes, got %d", len(dag.Nodes))
	}
	if len(dag.Edges) != 0 {
		t.Errorf("expected 0 edges, got %d", len(dag.Edges))
	}
	if dag.RootCandidates != nil {
		t.Errorf("expected nil root candidates, got %v", dag.RootCandidates)
	}
}

func TestConstruct_SingleEvent(t *testing.T) {
	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct([]Event{
		makeEvent("only", 1000, "src", "misc"),
	})

	if len(dag.Nodes) != 1 {
		t.Fatalf("expected 1 node, got %d", len(dag.Nodes))
	}
	if len(dag.Edges) != 0 {
		t.Errorf("expected 0 edges for single event, got %d", len(dag.Edges))
	}
	if !isRoot(dag, "only") {
		t.Error("single event should be a root")
	}
}

// ---------- Test: Domain Rules ----------

func TestDomainRules_FullOrderLifecycle(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("pu", baseNS, "market", "price_update"),
		makeEvent("sig", baseNS+1_000, "engine", "signal"),          // +1μs
		makeEvent("sub", baseNS+2_000, "gateway", "order_submit"),   // +2μs
		makeEvent("ack", baseNS+4_000, "exchange", "order_ack"),     // +4μs
		makeEvent("fill", baseNS+8_000, "exchange", "order_fill"),   // +8μs
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 20 // 20μs window — comfortably contains all events
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	// Full domain chain: price_update → signal → order_submit → order_ack → order_fill.
	expectedEdges := [][2]string{
		{"pu", "sig"},
		{"sig", "sub"},
		{"sub", "ack"},
		{"ack", "fill"},
	}
	for _, pair := range expectedEdges {
		if !hasEdge(dag, pair[0], pair[1], EdgeDomain) {
			t.Errorf("missing domain edge %s→%s", pair[0], pair[1])
		}
	}

	// All domain edges should have confidence >= 0.75.
	for _, e := range dag.Edges {
		if e.Type == EdgeDomain && e.Confidence < 0.75 {
			t.Errorf("domain edge %s→%s has low confidence: %.2f", e.FromID, e.ToID, e.Confidence)
		}
	}
}

func TestDomainRules_MarketHaltReject(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("halt", baseNS, "exchange", "market_halt"),
		makeEvent("reject", baseNS+500, "exchange", "order_reject"),
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	if !hasEdge(dag, "halt", "reject", EdgeDomain) {
		t.Error("expected domain edge market_halt→order_reject")
	}
}

// ---------- Test: Confidence Threshold ----------

func TestConfidenceThreshold(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("a", baseNS, "src", "misc"),
		// Very close to max lag: confidence should be near MinConfidence.
		makeEvent("b", baseNS+9_500_000, "src", "misc"), // 9.5ms in a 10ms window.
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10_000 // 10ms
	cfg.MinConfidence = 0.5
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	// The temporal edge confidence should be low: 1 - (9500/10000) = 0.05.
	// This is below MinConfidence, so it should be pruned.
	if hasEdge(dag, "a", "b", EdgeTemporal) {
		t.Error("expected temporal edge to be pruned due to low confidence")
	}
}

// ---------- Test: Ancestors and Descendants ----------

func TestAncestorsAndDescendants(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("a", baseNS, "src", "order_submit"),
		makeEvent("b", baseNS+1000, "src", "order_ack"),
		makeEvent("c", baseNS+2000, "src", "order_fill"),
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	// c's ancestors should include a and b.
	ancestors := dag.Ancestors("c")
	if len(ancestors) < 1 {
		t.Fatal("expected at least 1 ancestor for 'c'")
	}
	foundA := false
	for _, anc := range ancestors {
		if anc == "a" {
			foundA = true
		}
	}
	if !foundA {
		t.Error("expected 'a' to be an ancestor of 'c'")
	}

	// a's descendants should include b and c.
	desc := dag.Descendants("a")
	if len(desc) < 1 {
		t.Fatal("expected at least 1 descendant for 'a'")
	}
	foundC := false
	for _, d := range desc {
		if d == "c" {
			foundC = true
		}
	}
	if !foundC {
		t.Error("expected 'c' to be a descendant of 'a'")
	}
}

// ---------- Test: Topological Sort ----------

func TestTopologicalSort(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("a", baseNS, "src", "order_submit"),
		makeEvent("b", baseNS+1000, "src", "order_ack"),
		makeEvent("c", baseNS+2000, "src", "order_fill"),
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	order := dag.TopologicalSort()

	if len(order) != 3 {
		t.Fatalf("expected 3 in topological order, got %d", len(order))
	}

	// In topological order, for every edge u→v, u must appear before v.
	pos := make(map[string]int)
	for i, id := range order {
		pos[id] = i
	}
	for _, e := range dag.Edges {
		if pos[e.FromID] >= pos[e.ToID] {
			t.Errorf("topological violation: %s (pos %d) → %s (pos %d)",
				e.FromID, pos[e.FromID], e.ToID, pos[e.ToID])
		}
	}
}

// ---------- Test: Auto-Generated IDs ----------

func TestConstruct_AutoGeneratedIDs(t *testing.T) {
	events := []Event{
		{TimestampNS: 1000, Source: "src", EventType: "misc"},
		{TimestampNS: 2000, Source: "src", EventType: "misc"},
	}

	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	if len(dag.Nodes) != 2 {
		t.Fatalf("expected 2 nodes, got %d", len(dag.Nodes))
	}

	// IDs should be non-empty and unique.
	ids := make(map[string]bool)
	for id := range dag.Nodes {
		if id == "" {
			t.Error("node has empty ID")
		}
		if ids[id] {
			t.Errorf("duplicate ID: %s", id)
		}
		ids[id] = true
	}
}

// ---------- Test: Payload Preservation ----------

func TestConstruct_PayloadPreserved(t *testing.T) {
	payload := map[string]any{"price": 150.25, "qty": 100}
	events := []Event{
		makeEventWithPayload("p1", 1000, "src", "misc", payload),
	}

	cfg := DefaultConfig()
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	node := dag.Nodes["p1"]
	if node == nil {
		t.Fatal("node p1 not found")
	}
	if node.Event.Payload["price"] != 150.25 {
		t.Errorf("expected price=150.25, got %v", node.Event.Payload["price"])
	}
}

// ---------- Test: 10K Events Performance ----------

func TestConstruct_10KEvents(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping 10K event test in short mode")
	}

	rng := rand.New(rand.NewSource(12345))
	baseNS := int64(1_000_000_000_000)
	eventTypes := []string{
		"price_update", "signal", "order_submit", "order_ack", "order_fill",
	}
	sources := []string{"exchange-a", "exchange-b", "engine", "gateway"}

	n := 10_000
	events := make([]Event, n)
	for i := 0; i < n; i++ {
		events[i] = Event{
			ID:          fmt.Sprintf("e%d", i),
			TimestampNS: baseNS + int64(i)*1000 + int64(rng.Intn(500)),
			Source:      sources[rng.Intn(len(sources))],
			EventType:   eventTypes[rng.Intn(len(eventTypes))],
		}
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 5           // 5μs window — keeps edges manageable.
	cfg.GrangerMaxLag = 0      // Disable Granger for performance test.
	cfg.MinConfidence = 0.5
	dc := NewDAGConstructor(cfg)

	dag := dc.Construct(events)

	// Basic sanity checks.
	if len(dag.Nodes) != n {
		t.Errorf("expected %d nodes, got %d", n, len(dag.Nodes))
	}

	// DAG must be acyclic.
	if hasCycle(dag) {
		t.Error("10K event DAG contains a cycle")
	}

	// Should have edges.
	if len(dag.Edges) == 0 {
		t.Error("expected edges in 10K event DAG")
	}

	// Should have root candidates.
	if len(dag.RootCandidates) == 0 {
		t.Error("expected root candidates in 10K event DAG")
	}

	// Topological sort should cover all nodes.
	topo := dag.TopologicalSort()
	if len(topo) != n {
		t.Errorf("topological sort returned %d of %d nodes", len(topo), n)
	}
}

// ---------- Test: Edge Lag Accuracy ----------

func TestEdgeLagAccuracy(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("a", baseNS, "src", "order_submit"),
		makeEvent("b", baseNS+3_000, "src", "order_ack"), // 3μs later
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	for _, e := range dag.Edges {
		if e.FromID == "a" && e.ToID == "b" {
			if e.LagUS != 3 {
				t.Errorf("expected lag 3μs, got %dμs", e.LagUS)
			}
			return
		}
	}
	t.Error("expected edge a→b not found")
}

// ---------- Test: Config Defaults ----------

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.MaxLagUS <= 0 {
		t.Error("MaxLagUS should be positive")
	}
	if cfg.MinConfidence <= 0 || cfg.MinConfidence >= 1 {
		t.Errorf("MinConfidence should be in (0,1), got %f", cfg.MinConfidence)
	}
	if cfg.ClockSkewUS < 0 {
		t.Error("ClockSkewUS should be non-negative")
	}
	if cfg.GrangerMaxLag <= 0 {
		t.Error("GrangerMaxLag should be positive")
	}
	if cfg.GrangerPThreshold <= 0 || cfg.GrangerPThreshold >= 1 {
		t.Errorf("GrangerPThreshold should be in (0,1), got %f", cfg.GrangerPThreshold)
	}
}

// ---------- Test: Normalize ----------

func TestNormalize(t *testing.T) {
	s := []float64{1, 2, 3, 4, 5}
	n := normalize(s)
	if n == nil {
		t.Fatal("normalize returned nil for non-zero-variance series")
	}

	// Mean should be ~0.
	mean := 0.0
	for _, v := range n {
		mean += v
	}
	mean /= float64(len(n))
	if math.Abs(mean) > 1e-10 {
		t.Errorf("normalized mean should be ~0, got %f", mean)
	}

	// Variance should be ~1.
	variance := 0.0
	for _, v := range n {
		variance += v * v
	}
	variance /= float64(len(n))
	if math.Abs(variance-1.0) > 1e-10 {
		t.Errorf("normalized variance should be ~1, got %f", variance)
	}
}

func TestNormalize_ZeroVariance(t *testing.T) {
	s := []float64{5, 5, 5, 5}
	n := normalize(s)
	if n != nil {
		t.Error("normalize should return nil for zero-variance series")
	}
}

// ---------- Test: Median ----------

func TestMedianInt64(t *testing.T) {
	tests := []struct {
		vals []int64
		want int64
	}{
		{[]int64{5, 1, 3}, 3},
		{[]int64{4, 2, 6, 8}, 5}, // (4+6)/2
		{[]int64{42}, 42},
	}
	for _, tt := range tests {
		got := medianInt64(tt.vals)
		if got != tt.want {
			t.Errorf("medianInt64(%v) = %d, want %d", tt.vals, got, tt.want)
		}
	}
}

// ---------- Test: F-Test P-Value ----------

func TestFTestPValue(t *testing.T) {
	// F=0 should give p=1.
	p := fTestPValue(0, 2, 10)
	if math.Abs(p-1.0) > 0.01 {
		t.Errorf("F=0: expected p~1.0, got %f", p)
	}

	// Very large F should give p close to 0.
	p = fTestPValue(100, 2, 50)
	if p > 0.01 {
		t.Errorf("F=100: expected p<0.01, got %f", p)
	}

	// Moderate F: p should be between 0 and 1.
	p = fTestPValue(3.0, 2, 20)
	if p <= 0 || p >= 1 {
		t.Errorf("F=3.0: expected 0<p<1, got %f", p)
	}
}

func TestFTestPValue_InvalidInputs(t *testing.T) {
	if p := fTestPValue(-1, 2, 10); p != 1.0 {
		t.Errorf("negative F: expected p=1.0, got %f", p)
	}
	if p := fTestPValue(5, 0, 10); p != 1.0 {
		t.Errorf("df1=0: expected p=1.0, got %f", p)
	}
	if p := fTestPValue(5, 2, 0); p != 1.0 {
		t.Errorf("df2=0: expected p=1.0, got %f", p)
	}
}

// ---------- Test: Inter-Arrival Times ----------

func TestInterArrivalTimes(t *testing.T) {
	ts := []int64{1000, 3000, 7000}
	iat := interArrivalTimes(ts)
	if len(iat) != 2 {
		t.Fatalf("expected 2 intervals, got %d", len(iat))
	}
	// (3000-1000)/1000 = 2.0μs, (7000-3000)/1000 = 4.0μs
	if math.Abs(iat[0]-2.0) > 0.01 {
		t.Errorf("iat[0] = %f, want 2.0", iat[0])
	}
	if math.Abs(iat[1]-4.0) > 0.01 {
		t.Errorf("iat[1] = %f, want 4.0", iat[1])
	}
}

func TestInterArrivalTimes_TooFew(t *testing.T) {
	if iat := interArrivalTimes([]int64{1000}); iat != nil {
		t.Error("expected nil for single timestamp")
	}
	if iat := interArrivalTimes(nil); iat != nil {
		t.Error("expected nil for nil input")
	}
}

// ---------- Test: Multiple Sources With Domain Edges ----------

func TestConstruct_MultipleSourcesDomainEdges(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("pu1", baseNS, "market-feed", "price_update"),
		makeEvent("sig1", baseNS+500, "strategy-engine", "signal"),
		makeEvent("os1", baseNS+1000, "oms-gateway", "order_submit"),
		makeEvent("oa1", baseNS+2000, "exchange", "order_ack"),
		makeEvent("of1", baseNS+4000, "exchange", "order_fill"),
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10
	cfg.MinConfidence = 0.5
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	// Cross-source domain edges should be created.
	if !hasEdge(dag, "pu1", "sig1", EdgeDomain) {
		t.Error("missing cross-source domain edge price_update→signal")
	}
	if !hasEdge(dag, "sig1", "os1", EdgeDomain) {
		t.Error("missing cross-source domain edge signal→order_submit")
	}
	if !hasEdge(dag, "os1", "oa1", EdgeDomain) {
		t.Error("missing cross-source domain edge order_submit→order_ack")
	}
	if !hasEdge(dag, "oa1", "of1", EdgeDomain) {
		t.Error("missing cross-source domain edge order_ack→order_fill")
	}
}

// ---------- Test: Beyond Max Lag ----------

func TestConstruct_BeyondMaxLag(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("early", baseNS, "src", "order_submit"),
		makeEvent("late", baseNS+100_000_000, "src", "order_ack"), // 100ms later.
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 10 // 10μs window.
	dc := NewDAGConstructor(cfg)
	dag := dc.Construct(events)

	// No edges should exist because the lag exceeds the window.
	if hasAnyEdge(dag, "early", "late") {
		t.Error("should not have edge beyond max lag window")
	}
}

// ---------- Benchmark ----------

func BenchmarkConstruct_1KEvents(b *testing.B) {
	rng := rand.New(rand.NewSource(42))
	baseNS := int64(1_000_000_000_000)
	eventTypes := []string{"price_update", "signal", "order_submit", "order_ack", "order_fill"}
	sources := []string{"src-a", "src-b", "src-c"}

	events := make([]Event, 1000)
	for i := range events {
		events[i] = Event{
			ID:          fmt.Sprintf("e%d", i),
			TimestampNS: baseNS + int64(i)*1000 + int64(rng.Intn(500)),
			Source:      sources[rng.Intn(len(sources))],
			EventType:   eventTypes[rng.Intn(len(eventTypes))],
		}
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 5
	cfg.GrangerMaxLag = 0 // Disable for pure DAG benchmark.
	dc := NewDAGConstructor(cfg)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dc.Construct(events)
	}
}

func BenchmarkConstruct_10KEvents(b *testing.B) {
	rng := rand.New(rand.NewSource(42))
	baseNS := int64(1_000_000_000_000)
	eventTypes := []string{"price_update", "signal", "order_submit", "order_ack", "order_fill"}
	sources := []string{"src-a", "src-b", "src-c", "src-d"}

	events := make([]Event, 10_000)
	for i := range events {
		events[i] = Event{
			ID:          fmt.Sprintf("e%d", i),
			TimestampNS: baseNS + int64(i)*1000 + int64(rng.Intn(500)),
			Source:      sources[rng.Intn(len(sources))],
			EventType:   eventTypes[rng.Intn(len(eventTypes))],
		}
	}

	cfg := DefaultConfig()
	cfg.MaxLagUS = 5
	cfg.GrangerMaxLag = 0
	dc := NewDAGConstructor(cfg)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dc.Construct(events)
	}
}
