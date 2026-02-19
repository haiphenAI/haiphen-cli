package graph

import (
	"testing"
)

// ------------------------------------------------
// Basic ownership traversal
// ------------------------------------------------

func TestOwnershipTraversor_BasicChain(t *testing.T) {
	gs := NewGraphStore()

	// Build a 3-level ownership chain:
	// UBO Corp (100%) -> Holding LLC (80%) -> Target Inc.
	gs.AddNode(Node{ID: "ubo-corp", Label: "UBO Corp", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "holding-llc", Label: "Holding LLC", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "target-inc", Label: "Target Inc.", NodeType: NodeCompany})

	gs.AddEdge(Edge{
		SourceID: "target-inc", TargetID: "holding-llc",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "80"},
	})
	gs.AddEdge(Edge{
		SourceID: "holding-llc", TargetID: "ubo-corp",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "100"},
	})

	ot := NewOwnershipTraversor(gs, DefaultOwnershipConfig())
	chain := ot.TraceOwnership("target-inc")

	if chain == nil {
		t.Fatal("TraceOwnership returned nil")
	}
	if chain.Target.ID != "target-inc" {
		t.Errorf("target = %q, want 'target-inc'", chain.Target.ID)
	}
	if chain.UBO == nil {
		t.Fatal("expected UBO to be found")
	}
	if chain.UBO.ID != "ubo-corp" {
		t.Errorf("UBO = %q, want 'ubo-corp'", chain.UBO.ID)
	}
	if len(chain.Chain) < 2 {
		t.Errorf("expected at least 2 hops in chain, got %d", len(chain.Chain))
	}
	if chain.Confidence <= 0 || chain.Confidence > 1.0 {
		t.Errorf("invalid confidence %f", chain.Confidence)
	}
}

func TestOwnershipTraversor_FourLevelNesting(t *testing.T) {
	gs := NewGraphStore()

	// 4 levels: UBO -> L3 -> L2 -> L1 -> Target
	gs.AddNode(Node{ID: "ubo", Label: "Ultimate Owner", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "l3", Label: "Level 3 Holdings", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "l2", Label: "Level 2 Corp", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "l1", Label: "Level 1 LLC", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "target", Label: "Target Entity", NodeType: NodeCompany})

	gs.AddEdge(Edge{
		SourceID: "target", TargetID: "l1",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "100"},
	})
	gs.AddEdge(Edge{
		SourceID: "l1", TargetID: "l2",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "100"},
	})
	gs.AddEdge(Edge{
		SourceID: "l2", TargetID: "l3",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "90"},
	})
	gs.AddEdge(Edge{
		SourceID: "l3", TargetID: "ubo",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "100"},
	})

	ot := NewOwnershipTraversor(gs, DefaultOwnershipConfig())
	chain := ot.TraceOwnership("target")

	if chain == nil {
		t.Fatal("TraceOwnership returned nil")
	}
	if chain.UBO == nil {
		t.Fatal("expected UBO to be found")
	}
	if chain.UBO.ID != "ubo" {
		t.Errorf("UBO = %q, want 'ubo'", chain.UBO.ID)
	}
	if len(chain.Chain) != 4 {
		t.Errorf("expected 4 hops, got %d", len(chain.Chain))
	}
}

// ------------------------------------------------
// Circular ownership handling
// ------------------------------------------------

func TestOwnershipTraversor_CircularOwnership(t *testing.T) {
	gs := NewGraphStore()

	// Create a cycle: A owns B, B owns C, C owns A (10% cross-holding).
	gs.AddNode(Node{ID: "a", Label: "Company A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "Company B", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c", Label: "Company C", NodeType: NodeCompany})

	gs.AddEdge(Edge{
		SourceID: "a", TargetID: "b",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "60"},
	})
	gs.AddEdge(Edge{
		SourceID: "b", TargetID: "c",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "70"},
	})
	gs.AddEdge(Edge{
		SourceID: "c", TargetID: "a",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "10"},
	})

	ot := NewOwnershipTraversor(gs, DefaultOwnershipConfig())
	chain := ot.TraceOwnership("a")

	if chain == nil {
		t.Fatal("TraceOwnership returned nil")
	}

	// Should detect the cycle and not infinite loop.
	if len(chain.CyclesDetected) == 0 {
		t.Error("expected cycles to be detected")
	}

	// Confidence should be reduced due to cycles.
	if chain.Confidence >= 1.0 {
		t.Errorf("confidence should be < 1.0 due to cycles, got %f", chain.Confidence)
	}
}

// ------------------------------------------------
// Confidence decay
// ------------------------------------------------

func TestOwnershipTraversor_ConfidenceDecay(t *testing.T) {
	tests := []struct {
		name    string
		hops    int
		wantMin float64
		wantMax float64
	}{
		{name: "hop 1", hops: 1, wantMin: 0.93, wantMax: 0.96},
		{name: "hop 2", hops: 2, wantMin: 0.87, wantMax: 0.92},
		{name: "hop 3", hops: 3, wantMin: 0.80, wantMax: 0.87},
		{name: "hop 5", hops: 5, wantMin: 0.70, wantMax: 0.71},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conf := hopConfidence(tt.hops)
			if conf < tt.wantMin || conf > tt.wantMax {
				t.Errorf("hopConfidence(%d) = %f, want [%f, %f]",
					tt.hops, conf, tt.wantMin, tt.wantMax)
			}
		})
	}
}

// ------------------------------------------------
// Partial ownership / min threshold
// ------------------------------------------------

func TestOwnershipTraversor_MinOwnershipThreshold(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "parent", Label: "Parent", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "target", Label: "Target", NodeType: NodeCompany})

	// 3% ownership stake -- below the 5% default threshold.
	gs.AddEdge(Edge{
		SourceID: "target", TargetID: "parent",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "3"},
	})

	ot := NewOwnershipTraversor(gs, DefaultOwnershipConfig())
	chain := ot.TraceOwnership("target")

	if chain == nil {
		t.Fatal("TraceOwnership returned nil")
	}
	// Should not traverse the 3% link because it's below MinOwnershipPct=5%.
	if chain.UBO != nil {
		t.Errorf("expected no UBO for below-threshold ownership, got %q", chain.UBO.Label)
	}
}

func TestOwnershipTraversor_CustomConfig(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "parent", Label: "Parent", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "target", Label: "Target", NodeType: NodeCompany})

	gs.AddEdge(Edge{
		SourceID: "target", TargetID: "parent",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "3"},
	})

	// Lower the threshold to 1%.
	cfg := OwnershipConfig{MaxDepth: 5, MinOwnershipPct: 1.0}
	ot := NewOwnershipTraversor(gs, cfg)
	chain := ot.TraceOwnership("target")

	if chain == nil {
		t.Fatal("TraceOwnership returned nil")
	}
	if chain.UBO == nil {
		t.Error("expected UBO with lowered threshold")
	}
}

// ------------------------------------------------
// Using inverse edge direction (owns/parent_of)
// ------------------------------------------------

func TestOwnershipTraversor_InverseEdgeDirection(t *testing.T) {
	gs := NewGraphStore()

	// Use "owns" and "parent_of" edges (inbound to the target).
	gs.AddNode(Node{ID: "ubo", Label: "Ultimate Owner", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "holding", Label: "Holding Co", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "target", Label: "Target", NodeType: NodeCompany})

	gs.AddEdge(Edge{
		SourceID: "ubo", TargetID: "holding",
		EdgeType: EdgeOwns,
		Properties: map[string]string{"ownership_pct": "100"},
	})
	gs.AddEdge(Edge{
		SourceID: "holding", TargetID: "target",
		EdgeType: EdgeOwns,
		Properties: map[string]string{"ownership_pct": "51"},
	})

	ot := NewOwnershipTraversor(gs, DefaultOwnershipConfig())
	chain := ot.TraceOwnership("target")

	if chain == nil {
		t.Fatal("TraceOwnership returned nil")
	}
	if chain.UBO == nil {
		t.Fatal("expected UBO via inverse edge direction")
	}
	if chain.UBO.ID != "ubo" {
		t.Errorf("UBO = %q, want 'ubo'", chain.UBO.ID)
	}
}

// ------------------------------------------------
// Nonexistent target
// ------------------------------------------------

func TestOwnershipTraversor_NonexistentTarget(t *testing.T) {
	gs := NewGraphStore()
	ot := NewOwnershipTraversor(gs, DefaultOwnershipConfig())

	chain := ot.TraceOwnership("nonexistent")
	if chain != nil {
		t.Error("expected nil for nonexistent target")
	}
}

// ------------------------------------------------
// TraceMultiple
// ------------------------------------------------

func TestOwnershipTraversor_TraceMultiple(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "ubo", Label: "UBO", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "t1", Label: "Target 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "t2", Label: "Target 2", NodeType: NodeCompany})

	gs.AddEdge(Edge{
		SourceID: "t1", TargetID: "ubo",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "100"},
	})
	gs.AddEdge(Edge{
		SourceID: "t2", TargetID: "ubo",
		EdgeType: EdgeOwnedBy,
		Properties: map[string]string{"ownership_pct": "60"},
	})

	ot := NewOwnershipTraversor(gs, DefaultOwnershipConfig())
	results := ot.TraceMultiple([]string{"t1", "t2", "nonexistent"})

	// Should have 2 results (nonexistent is skipped).
	if len(results) != 2 {
		t.Errorf("expected 2 results, got %d", len(results))
	}
}

// ------------------------------------------------
// No ownership edges (isolated node)
// ------------------------------------------------

func TestOwnershipTraversor_IsolatedNode(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "isolated", Label: "Isolated Corp", NodeType: NodeCompany})

	ot := NewOwnershipTraversor(gs, DefaultOwnershipConfig())
	chain := ot.TraceOwnership("isolated")

	if chain == nil {
		t.Fatal("expected non-nil chain for isolated node")
	}
	if chain.UBO != nil {
		t.Error("expected no UBO for isolated node")
	}
	if len(chain.Chain) != 0 {
		t.Errorf("expected empty chain for isolated node, got %d hops", len(chain.Chain))
	}
}
