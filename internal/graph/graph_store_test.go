package graph

import (
	"testing"
)

// ------------------------------------------------
// Node operations
// ------------------------------------------------

func TestGraphStore_AddAndGetNode(t *testing.T) {
	tests := []struct {
		name     string
		node     Node
		wantLabel string
		wantType  NodeType
	}{
		{
			name:      "company node",
			node:      Node{ID: "apple", Label: "Apple Inc.", NodeType: NodeCompany},
			wantLabel: "Apple Inc.",
			wantType:  NodeCompany,
		},
		{
			name:      "person node",
			node:      Node{ID: "tim-cook", Label: "Tim Cook", NodeType: NodePerson},
			wantLabel: "Tim Cook",
			wantType:  NodePerson,
		},
		{
			name:      "filing node",
			node:      Node{ID: "10k-2023", Label: "Apple 10-K 2023", NodeType: NodeFiling},
			wantLabel: "Apple 10-K 2023",
			wantType:  NodeFiling,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gs := NewGraphStore()
			id := gs.AddNode(tt.node)
			if id != tt.node.ID {
				t.Errorf("AddNode returned ID %q, want %q", id, tt.node.ID)
			}

			got := gs.GetNode(tt.node.ID)
			if got == nil {
				t.Fatal("GetNode returned nil")
			}
			if got.Label != tt.wantLabel {
				t.Errorf("Label = %q, want %q", got.Label, tt.wantLabel)
			}
			if got.NodeType != tt.wantType {
				t.Errorf("NodeType = %q, want %q", got.NodeType, tt.wantType)
			}
		})
	}
}

func TestGraphStore_NodeCount(t *testing.T) {
	gs := NewGraphStore()
	if gs.NodeCount() != 0 {
		t.Errorf("empty store should have 0 nodes, got %d", gs.NodeCount())
	}

	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c", Label: "C", NodeType: NodePerson})

	if gs.NodeCount() != 3 {
		t.Errorf("expected 3 nodes, got %d", gs.NodeCount())
	}
}

func TestGraphStore_UpdateNode(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "apple", Label: "Apple", NodeType: NodeCompany})

	// Update the label.
	gs.AddNode(Node{ID: "apple", Label: "Apple Inc.", NodeType: NodeCompany})

	got := gs.GetNode("apple")
	if got == nil {
		t.Fatal("GetNode returned nil after update")
	}
	if got.Label != "Apple Inc." {
		t.Errorf("Label after update = %q, want %q", got.Label, "Apple Inc.")
	}
	if gs.NodeCount() != 1 {
		t.Errorf("node count after update = %d, want 1", gs.NodeCount())
	}
}

func TestGraphStore_RemoveNode(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})
	gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeOwns})

	if !gs.RemoveNode("a") {
		t.Error("RemoveNode should return true")
	}
	if gs.NodeCount() != 1 {
		t.Errorf("node count after remove = %d, want 1", gs.NodeCount())
	}
	if gs.EdgeCount() != 0 {
		t.Errorf("edge count after removing connected node = %d, want 0", gs.EdgeCount())
	}
	if gs.GetNode("a") != nil {
		t.Error("GetNode should return nil for removed node")
	}
}

func TestGraphStore_RemoveNonexistent(t *testing.T) {
	gs := NewGraphStore()
	if gs.RemoveNode("nonexistent") {
		t.Error("RemoveNode should return false for nonexistent node")
	}
}

func TestGraphStore_GetNodesByLabel(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "apple", Label: "Apple Inc.", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "apple-store", Label: "Apple Inc.", NodeType: NodeCompany})

	results := gs.GetNodesByLabel("apple inc.")
	if len(results) != 2 {
		t.Errorf("expected 2 nodes with label 'Apple Inc.', got %d", len(results))
	}

	results = gs.GetNodesByLabel("nonexistent")
	if len(results) != 0 {
		t.Errorf("expected 0 nodes for nonexistent label, got %d", len(results))
	}
}

func TestGraphStore_GetNodesByType(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "p", Label: "P", NodeType: NodePerson})

	companies := gs.GetNodesByType(NodeCompany)
	if len(companies) != 2 {
		t.Errorf("expected 2 company nodes, got %d", len(companies))
	}

	persons := gs.GetNodesByType(NodePerson)
	if len(persons) != 1 {
		t.Errorf("expected 1 person node, got %d", len(persons))
	}
}

// ------------------------------------------------
// Edge operations
// ------------------------------------------------

func TestGraphStore_AddAndGetEdge(t *testing.T) {
	tests := []struct {
		name     string
		edge     Edge
		wantType EdgeType
		wantErr  bool
	}{
		{
			name:     "ownership edge",
			edge:     Edge{SourceID: "parent", TargetID: "child", EdgeType: EdgeOwns},
			wantType: EdgeOwns,
		},
		{
			name:     "directorship edge",
			edge:     Edge{SourceID: "person", TargetID: "company", EdgeType: EdgeDirects},
			wantType: EdgeDirects,
		},
		{
			name:    "missing source",
			edge:    Edge{SourceID: "nonexistent", TargetID: "company", EdgeType: EdgeOwns},
			wantErr: true,
		},
		{
			name:    "missing target",
			edge:    Edge{SourceID: "parent", TargetID: "nonexistent", EdgeType: EdgeOwns},
			wantErr: true,
		},
	}

	gs := NewGraphStore()
	gs.AddNode(Node{ID: "parent", Label: "Parent Corp", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "child", Label: "Child LLC", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "person", Label: "Jane Doe", NodeType: NodePerson})
	gs.AddNode(Node{ID: "company", Label: "Acme Inc", NodeType: NodeCompany})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, err := gs.AddEdge(tt.edge)
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if id == "" {
				t.Error("expected non-empty edge ID")
			}

			got := gs.GetEdge(id)
			if got == nil {
				t.Fatal("GetEdge returned nil")
			}
			if got.EdgeType != tt.wantType {
				t.Errorf("EdgeType = %q, want %q", got.EdgeType, tt.wantType)
			}
		})
	}
}

func TestGraphStore_EdgeCount(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c", Label: "C", NodeType: NodeCompany})

	gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeOwns})
	gs.AddEdge(Edge{SourceID: "b", TargetID: "c", EdgeType: EdgeSupplies})

	if gs.EdgeCount() != 2 {
		t.Errorf("expected 2 edges, got %d", gs.EdgeCount())
	}
}

func TestGraphStore_EdgesFromAndTo(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c", Label: "C", NodeType: NodeCompany})

	gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeOwns})
	gs.AddEdge(Edge{SourceID: "a", TargetID: "c", EdgeType: EdgeSupplies})
	gs.AddEdge(Edge{SourceID: "b", TargetID: "c", EdgeType: EdgePartnerOf})

	fromA := gs.EdgesFrom("a")
	if len(fromA) != 2 {
		t.Errorf("expected 2 edges from A, got %d", len(fromA))
	}

	toC := gs.EdgesTo("c")
	if len(toC) != 2 {
		t.Errorf("expected 2 edges to C, got %d", len(toC))
	}
}

func TestGraphStore_EdgesBetween(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})

	gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeOwns})
	gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeSupplies})

	between := gs.EdgesBetween("a", "b")
	if len(between) != 2 {
		t.Errorf("expected 2 edges between A and B, got %d", len(between))
	}

	reverse := gs.EdgesBetween("b", "a")
	if len(reverse) != 0 {
		t.Errorf("expected 0 edges from B to A, got %d", len(reverse))
	}
}

func TestGraphStore_RemoveEdge(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})

	eid, _ := gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeOwns})

	if !gs.RemoveEdge(eid) {
		t.Error("RemoveEdge should return true")
	}
	if gs.EdgeCount() != 0 {
		t.Errorf("edge count after remove = %d, want 0", gs.EdgeCount())
	}
	if gs.RemoveEdge(eid) {
		t.Error("RemoveEdge should return false for already removed edge")
	}
}

func TestGraphStore_Degree(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c", Label: "C", NodeType: NodeCompany})

	gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeOwns})
	gs.AddEdge(Edge{SourceID: "c", TargetID: "b", EdgeType: EdgeSupplies})
	gs.AddEdge(Edge{SourceID: "b", TargetID: "c", EdgeType: EdgePartnerOf})

	if gs.Degree("b") != 3 {
		t.Errorf("degree of B = %d, want 3 (1 out + 2 in)", gs.Degree("b"))
	}
	if gs.Degree("a") != 1 {
		t.Errorf("degree of A = %d, want 1", gs.Degree("a"))
	}
}

// ------------------------------------------------
// Traversal operations
// ------------------------------------------------

func TestGraphStore_Neighbors(t *testing.T) {
	gs := buildTestGraph()

	tests := []struct {
		name     string
		rootID   string
		depth    int
		filter   *TraversalFilter
		wantMin  int
	}{
		{
			name:    "depth 1 from center",
			rootID:  "apple",
			depth:   1,
			wantMin: 2,
		},
		{
			name:    "depth 2 reaches further",
			rootID:  "apple",
			depth:   2,
			wantMin: 3,
		},
		{
			name:   "filter by node type",
			rootID: "apple",
			depth:  2,
			filter: &TraversalFilter{NodeTypes: []NodeType{NodePerson}},
			wantMin: 1,
		},
		{
			name:   "filter by edge type",
			rootID: "apple",
			depth:  2,
			filter: &TraversalFilter{EdgeTypes: []EdgeType{EdgeOwns}},
			wantMin: 1,
		},
		{
			name:    "nonexistent root",
			rootID:  "nonexistent",
			depth:   1,
			wantMin: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := gs.Neighbors(tt.rootID, tt.depth, tt.filter)
			if len(result) < tt.wantMin {
				t.Errorf("Neighbors(%q, %d) returned %d nodes, want >= %d",
					tt.rootID, tt.depth, len(result), tt.wantMin)
			}
		})
	}
}

func TestGraphStore_Paths(t *testing.T) {
	gs := buildTestGraph()

	tests := []struct {
		name     string
		from     string
		to       string
		maxDepth int
		wantMin  int
	}{
		{
			name:     "direct path",
			from:     "apple",
			to:       "beats",
			maxDepth: 3,
			wantMin:  1,
		},
		{
			name:     "indirect path through subsidiary",
			from:     "tim-cook",
			to:       "beats",
			maxDepth: 5,
			wantMin:  0, // may or may not exist depending on edge direction
		},
		{
			name:     "no path between disconnected",
			from:     "apple",
			to:       "nonexistent",
			maxDepth: 3,
			wantMin:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := gs.Paths(tt.from, tt.to, tt.maxDepth, 10)
			if len(result) < tt.wantMin {
				t.Errorf("Paths(%q, %q) returned %d paths, want >= %d",
					tt.from, tt.to, len(result), tt.wantMin)
			}
			// Verify path structure.
			for _, p := range result {
				if len(p.Nodes) == 0 {
					t.Error("path has 0 nodes")
				}
				if p.Hops != len(p.Edges) {
					t.Errorf("hops=%d but edges=%d", p.Hops, len(p.Edges))
				}
			}
		})
	}
}

func TestGraphStore_Subgraph(t *testing.T) {
	gs := buildTestGraph()

	result := gs.Subgraph("apple", 2)
	if result == nil {
		t.Fatal("Subgraph returned nil")
	}
	if result.Center.ID != "apple" {
		t.Errorf("center ID = %q, want 'apple'", result.Center.ID)
	}
	if len(result.Nodes) == 0 {
		t.Error("subgraph should contain at least one neighbor node")
	}
	if len(result.Edges) == 0 {
		t.Error("subgraph should contain at least one edge")
	}

	// Nonexistent center.
	if gs.Subgraph("nonexistent", 2) != nil {
		t.Error("Subgraph should return nil for nonexistent center")
	}
}

// ------------------------------------------------
// Snapshot operations
// ------------------------------------------------

func TestGraphStore_Snapshots(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "a", Label: "A", NodeType: NodeCompany})

	s1 := gs.TakeSnapshot()
	if s1.Version != 1 {
		t.Errorf("first snapshot version = %d, want 1", s1.Version)
	}
	if s1.NodeCount != 1 {
		t.Errorf("snapshot node count = %d, want 1", s1.NodeCount)
	}

	gs.AddNode(Node{ID: "b", Label: "B", NodeType: NodeCompany})
	gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeOwns})

	s2 := gs.TakeSnapshot()
	if s2.Version != 2 {
		t.Errorf("second snapshot version = %d, want 2", s2.Version)
	}
	if s2.NodeCount != 2 {
		t.Errorf("snapshot node count = %d, want 2", s2.NodeCount)
	}
	if s2.EdgeCount != 1 {
		t.Errorf("snapshot edge count = %d, want 1", s2.EdgeCount)
	}

	all := gs.Snapshots()
	if len(all) != 2 {
		t.Errorf("expected 2 snapshots, got %d", len(all))
	}
}

// ------------------------------------------------
// Concurrency safety
// ------------------------------------------------

func TestGraphStore_ConcurrentAccess(t *testing.T) {
	gs := NewGraphStore()

	// Preload some nodes.
	for i := 0; i < 100; i++ {
		gs.AddNode(Node{
			ID:       nodeID(i),
			Label:    nodeLbl(i),
			NodeType: NodeCompany,
		})
	}

	// Add edges between consecutive nodes.
	for i := 0; i < 99; i++ {
		gs.AddEdge(Edge{
			SourceID: nodeID(i),
			TargetID: nodeID(i + 1),
			EdgeType: EdgeOwns,
		})
	}

	// Concurrent reads should not panic.
	done := make(chan bool, 10)
	for i := 0; i < 10; i++ {
		go func(idx int) {
			defer func() { done <- true }()
			gs.GetNode(nodeID(idx * 10))
			gs.Neighbors(nodeID(idx*10), 2, nil)
			gs.Degree(nodeID(idx * 10))
		}(i)
	}
	for i := 0; i < 10; i++ {
		<-done
	}
}

// ------------------------------------------------
// Helper: build a test graph
// ------------------------------------------------

func buildTestGraph() *GraphStore {
	gs := NewGraphStore()

	// Companies
	gs.AddNode(Node{ID: "apple", Label: "Apple Inc.", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "beats", Label: "Beats Electronics LLC", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "msft", Label: "Microsoft Corporation", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "alphabet", Label: "Alphabet Inc.", NodeType: NodeCompany})

	// People
	gs.AddNode(Node{ID: "tim-cook", Label: "Tim Cook", NodeType: NodePerson})
	gs.AddNode(Node{ID: "satya", Label: "Satya Nadella", NodeType: NodePerson})

	// Edges
	gs.AddEdge(Edge{SourceID: "apple", TargetID: "beats", EdgeType: EdgeOwns, Weight: 1.0})
	gs.AddEdge(Edge{SourceID: "tim-cook", TargetID: "apple", EdgeType: EdgeOfficerOf, Subtype: "CEO"})
	gs.AddEdge(Edge{SourceID: "satya", TargetID: "msft", EdgeType: EdgeOfficerOf, Subtype: "CEO"})
	gs.AddEdge(Edge{SourceID: "apple", TargetID: "msft", EdgeType: EdgePartnerOf})
	gs.AddEdge(Edge{SourceID: "alphabet", TargetID: "apple", EdgeType: EdgeCustomerOf})

	return gs
}

func nodeID(i int) string {
	return "node-" + intStr(i)
}

func nodeLbl(i int) string {
	return "Company " + intStr(i)
}

func intStr(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		digits = append(digits, byte('0'+n%10))
		n /= 10
	}
	if neg {
		digits = append(digits, '-')
	}
	for i, j := 0, len(digits)-1; i < j; i, j = i+1, j-1 {
		digits[i], digits[j] = digits[j], digits[i]
	}
	return string(digits)
}
