package graph

import (
	"testing"
)

// ------------------------------------------------
// Basic interlock detection
// ------------------------------------------------

func TestInterlockDetector_BasicSharedDirector(t *testing.T) {
	gs := NewGraphStore()

	// Companies.
	gs.AddNode(Node{ID: "apple", Label: "Apple Inc.", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "disney", Label: "Walt Disney Co.", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "google", Label: "Alphabet Inc.", NodeType: NodeCompany})

	// Person serving on two boards.
	gs.AddNode(Node{ID: "bob-iger", Label: "Bob Iger", NodeType: NodePerson})

	gs.AddEdge(Edge{
		SourceID: "bob-iger", TargetID: "apple",
		EdgeType: EdgeDirects, Subtype: "director",
	})
	gs.AddEdge(Edge{
		SourceID: "bob-iger", TargetID: "disney",
		EdgeType: EdgeDirects, Subtype: "chair",
	})

	detector := NewInterlockDetector(gs)
	interlocks := detector.DetectInterlocks([]string{"apple", "disney", "google"})

	if len(interlocks) == 0 {
		t.Fatal("expected at least one interlock")
	}

	found := false
	for _, il := range interlocks {
		if il.Person.ID == "bob-iger" {
			found = true
			if len(il.Companies) != 2 {
				t.Errorf("expected 2 companies for Bob Iger interlock, got %d", len(il.Companies))
			}
			if il.SignificanceScore <= 0 {
				t.Error("expected positive significance score")
			}
			break
		}
	}
	if !found {
		t.Error("expected Bob Iger in interlocks")
	}
}

func TestInterlockDetector_MultipleInterlocks(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "c1", Label: "Company 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c2", Label: "Company 2", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c3", Label: "Company 3", NodeType: NodeCompany})

	gs.AddNode(Node{ID: "p1", Label: "Person A", NodeType: NodePerson})
	gs.AddNode(Node{ID: "p2", Label: "Person B", NodeType: NodePerson})

	// Person A: director at c1 and c2.
	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c1", EdgeType: EdgeDirects, Subtype: "chair"})
	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c2", EdgeType: EdgeDirects, Subtype: "director"})

	// Person B: director at c2 and c3.
	gs.AddEdge(Edge{SourceID: "p2", TargetID: "c2", EdgeType: EdgeDirects, Subtype: "independent_director"})
	gs.AddEdge(Edge{SourceID: "p2", TargetID: "c3", EdgeType: EdgeOfficerOf, Subtype: "CEO"})

	detector := NewInterlockDetector(gs)
	interlocks := detector.DetectInterlocks([]string{"c1", "c2", "c3"})

	if len(interlocks) != 2 {
		t.Errorf("expected 2 interlocks, got %d", len(interlocks))
	}
}

// ------------------------------------------------
// Significance scoring
// ------------------------------------------------

func TestInterlockDetector_SignificanceRanking(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "c1", Label: "Company 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c2", Label: "Company 2", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c3", Label: "Company 3", NodeType: NodeCompany})

	// Person 1: chair at two companies (high significance).
	gs.AddNode(Node{ID: "chair-person", Label: "Chair Person", NodeType: NodePerson})
	gs.AddEdge(Edge{SourceID: "chair-person", TargetID: "c1", EdgeType: EdgeDirects, Subtype: "chair"})
	gs.AddEdge(Edge{SourceID: "chair-person", TargetID: "c2", EdgeType: EdgeDirects, Subtype: "chair"})

	// Person 2: advisory at two companies (low significance).
	gs.AddNode(Node{ID: "advisor", Label: "Advisor Person", NodeType: NodePerson})
	gs.AddEdge(Edge{SourceID: "advisor", TargetID: "c2", EdgeType: EdgeDirects, Subtype: "advisory"})
	gs.AddEdge(Edge{SourceID: "advisor", TargetID: "c3", EdgeType: EdgeDirects, Subtype: "advisory"})

	detector := NewInterlockDetector(gs)
	interlocks := detector.DetectInterlocks([]string{"c1", "c2", "c3"})

	if len(interlocks) < 2 {
		t.Fatalf("expected at least 2 interlocks, got %d", len(interlocks))
	}

	// Results should be sorted by significance (chair > advisory).
	if interlocks[0].Person.ID != "chair-person" {
		t.Errorf("expected chair-person to rank first, got %q", interlocks[0].Person.ID)
	}
	if interlocks[0].SignificanceScore <= interlocks[1].SignificanceScore {
		t.Errorf("chair score (%f) should be > advisory score (%f)",
			interlocks[0].SignificanceScore, interlocks[1].SignificanceScore)
	}
}

// ------------------------------------------------
// No interlocks
// ------------------------------------------------

func TestInterlockDetector_NoInterlocks(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "c1", Label: "Company 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c2", Label: "Company 2", NodeType: NodeCompany})

	// Different directors at each company.
	gs.AddNode(Node{ID: "p1", Label: "Person A", NodeType: NodePerson})
	gs.AddNode(Node{ID: "p2", Label: "Person B", NodeType: NodePerson})

	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c1", EdgeType: EdgeDirects})
	gs.AddEdge(Edge{SourceID: "p2", TargetID: "c2", EdgeType: EdgeDirects})

	detector := NewInterlockDetector(gs)
	interlocks := detector.DetectInterlocks([]string{"c1", "c2"})

	if len(interlocks) != 0 {
		t.Errorf("expected 0 interlocks, got %d", len(interlocks))
	}
}

// ------------------------------------------------
// Single company in portfolio
// ------------------------------------------------

func TestInterlockDetector_SingleCompany(t *testing.T) {
	gs := NewGraphStore()
	gs.AddNode(Node{ID: "c1", Label: "Company 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "p1", Label: "Person A", NodeType: NodePerson})
	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c1", EdgeType: EdgeDirects})

	detector := NewInterlockDetector(gs)
	interlocks := detector.DetectInterlocks([]string{"c1"})

	if len(interlocks) != 0 {
		t.Errorf("expected 0 interlocks for single company, got %d", len(interlocks))
	}
}

// ------------------------------------------------
// Empty portfolio
// ------------------------------------------------

func TestInterlockDetector_EmptyPortfolio(t *testing.T) {
	gs := NewGraphStore()
	detector := NewInterlockDetector(gs)

	interlocks := detector.DetectInterlocks(nil)
	if len(interlocks) != 0 {
		t.Errorf("expected 0 interlocks for empty portfolio, got %d", len(interlocks))
	}

	interlocks = detector.DetectInterlocks([]string{})
	if len(interlocks) != 0 {
		t.Errorf("expected 0 interlocks for empty portfolio, got %d", len(interlocks))
	}
}

// ------------------------------------------------
// DetectNewInterlocks
// ------------------------------------------------

func TestInterlockDetector_DetectNewInterlocks(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "c1", Label: "Company 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c2", Label: "Company 2", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c3", Label: "Company 3", NodeType: NodeCompany})

	gs.AddNode(Node{ID: "p1", Label: "Person A", NodeType: NodePerson})
	gs.AddNode(Node{ID: "p2", Label: "Person B", NodeType: NodePerson})

	// Existing interlock: p1 at c1 and c2.
	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c1", EdgeType: EdgeDirects})
	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c2", EdgeType: EdgeDirects})

	detector := NewInterlockDetector(gs)
	existing := detector.DetectInterlocks([]string{"c1", "c2", "c3"})

	// Now add a new interlock: p2 at c2 and c3.
	gs.AddEdge(Edge{SourceID: "p2", TargetID: "c2", EdgeType: EdgeDirects})
	gs.AddEdge(Edge{SourceID: "p2", TargetID: "c3", EdgeType: EdgeDirects})

	newOnes := detector.DetectNewInterlocks([]string{"c1", "c2", "c3"}, existing)

	if len(newOnes) != 1 {
		t.Errorf("expected 1 new interlock, got %d", len(newOnes))
	}
	if len(newOnes) > 0 && newOnes[0].Person.ID != "p2" {
		t.Errorf("expected Person B as new interlock, got %q", newOnes[0].Person.ID)
	}
}

// ------------------------------------------------
// PersonInterlocks
// ------------------------------------------------

func TestInterlockDetector_PersonInterlocks(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "c1", Label: "Company 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c2", Label: "Company 2", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c3", Label: "Company 3", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "p1", Label: "Person A", NodeType: NodePerson})

	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c1", EdgeType: EdgeDirects, Subtype: "chair"})
	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c2", EdgeType: EdgeOfficerOf, Subtype: "CEO"})
	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c3", EdgeType: EdgeDirects, Subtype: "director"})

	detector := NewInterlockDetector(gs)
	il := detector.PersonInterlocks("p1")

	if il == nil {
		t.Fatal("expected non-nil interlock for p1")
	}
	if len(il.Companies) != 3 {
		t.Errorf("expected 3 companies, got %d", len(il.Companies))
	}
}

func TestInterlockDetector_PersonInterlocksSingleCompany(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "c1", Label: "Company 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "p1", Label: "Person A", NodeType: NodePerson})
	gs.AddEdge(Edge{SourceID: "p1", TargetID: "c1", EdgeType: EdgeDirects})

	detector := NewInterlockDetector(gs)
	il := detector.PersonInterlocks("p1")

	if il != nil {
		t.Error("expected nil interlock for person at single company")
	}
}

// ------------------------------------------------
// Role weight function
// ------------------------------------------------

func TestRoleWeight(t *testing.T) {
	tests := []struct {
		role    string
		wantMin float64
		wantMax float64
	}{
		{"chair", 0.95, 1.01},
		{"chairman", 0.95, 1.01},
		{"executive_director", 0.85, 0.95},
		{"CEO", 0.80, 0.90},
		{"director", 0.60, 0.70},
		{"advisory", 0.25, 0.35},
		{"unknown_role", 0.45, 0.55},
	}

	for _, tt := range tests {
		t.Run(tt.role, func(t *testing.T) {
			got := roleWeight(tt.role)
			if got < tt.wantMin || got > tt.wantMax {
				t.Errorf("roleWeight(%q) = %f, want [%f, %f]",
					tt.role, got, tt.wantMin, tt.wantMax)
			}
		})
	}
}

// ------------------------------------------------
// Using reverse edge direction (directed_by / has_officer)
// ------------------------------------------------

func TestInterlockDetector_ReverseEdgeDirection(t *testing.T) {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "c1", Label: "Company 1", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c2", Label: "Company 2", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "p1", Label: "Person A", NodeType: NodePerson})

	// Use directed_by edges (company -> person).
	gs.AddEdge(Edge{SourceID: "c1", TargetID: "p1", EdgeType: EdgeDirectedBy, Subtype: "director"})
	gs.AddEdge(Edge{SourceID: "c2", TargetID: "p1", EdgeType: EdgeHasOfficer, Subtype: "CEO"})

	detector := NewInterlockDetector(gs)
	interlocks := detector.DetectInterlocks([]string{"c1", "c2"})

	if len(interlocks) != 1 {
		t.Errorf("expected 1 interlock via reverse edges, got %d", len(interlocks))
	}
}
