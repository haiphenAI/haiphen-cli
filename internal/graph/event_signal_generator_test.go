package graph

import (
	"testing"
	"time"
)

// ------------------------------------------------
// Basic signal generation from entity events
// ------------------------------------------------

func TestEventSignalGenerator_BasicAcquisition(t *testing.T) {
	gs := buildSignalTestGraph()
	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	text := `Apple Inc. acquired Beats Electronics LLC for $3 billion.`
	entities := ExtractEntities(text, DocNews)

	signals := esg.GenerateFromEntities(entities)

	// Should generate an acquisition signal.
	found := false
	for _, s := range signals {
		if s.EventType == EventAcquisition {
			found = true
			if s.SignalStrength < 0.80 {
				t.Errorf("acquisition signal strength = %f, want >= 0.80", s.SignalStrength)
			}
			break
		}
	}
	if !found {
		var types []string
		for _, s := range signals {
			types = append(types, string(s.EventType))
		}
		t.Errorf("expected acquisition signal, got event types: %v", types)
	}
}

func TestEventSignalGenerator_SignalPropagation(t *testing.T) {
	gs := buildSignalTestGraph()
	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	text := `Apple Inc. announced a major restructuring of its operations.`
	entities := ExtractEntities(text, DocNews)

	signals := esg.GenerateFromEntities(entities)

	// Should have affected entities propagated from Apple through the graph.
	for _, s := range signals {
		if s.EventType == EventRestructuring && s.PrimaryEntity.Label == "Apple Inc." {
			if len(s.AffectedEntities) == 0 {
				t.Error("expected affected entities from propagation")
			}
			// Check signal decay with distance.
			for _, ae := range s.AffectedEntities {
				if ae.Distance == 0 {
					t.Error("affected entity should have distance > 0")
				}
				if ae.Strength >= s.SignalStrength {
					t.Errorf("affected entity strength (%f) should be < primary (%f)",
						ae.Strength, s.SignalStrength)
				}
			}
			return
		}
	}
}

func TestEventSignalGenerator_MultipleEventTypes(t *testing.T) {
	tests := []struct {
		name      string
		text      string
		wantEvent EventType
	}{
		{
			name:      "bankruptcy",
			text:      "The company filed for bankruptcy protection yesterday.",
			wantEvent: EventBankruptcy,
		},
		{
			name:      "workforce reduction",
			text:      "A workforce reduction affecting 5000 employees was announced.",
			wantEvent: EventWorkforce,
		},
		{
			name:      "data breach",
			text:      "The company disclosed a data breach affecting millions of customers.",
			wantEvent: EventCybersecurity,
		},
		{
			name:      "stock split",
			text:      "The board approved a 4-for-1 stock split effective next month.",
			wantEvent: EventStockSplit,
		},
		{
			name:      "share buyback",
			text:      "The company authorized a $90 billion share buyback program.",
			wantEvent: EventShareBuyback,
		},
		{
			name:      "merger",
			text:      "Sprint Corporation merged with T-Mobile US Inc.",
			wantEvent: EventMerger,
		},
		{
			name:      "IPO",
			text:      "The company went public in an initial public offering.",
			wantEvent: EventIPO,
		},
		{
			name:      "partnership",
			text:      "The firms announced a strategic partnership for cloud services.",
			wantEvent: EventPartnership,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gs := NewGraphStore()
			esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

			entities := ExtractEntities(tt.text, DocNews)
			signals := esg.GenerateFromEntities(entities)

			found := false
			for _, s := range signals {
				if s.EventType == tt.wantEvent {
					found = true
					break
				}
			}
			if !found {
				var types []string
				for _, s := range signals {
					types = append(types, string(s.EventType))
				}
				t.Errorf("expected %s signal, got: %v", tt.wantEvent, types)
			}
		})
	}
}

// ------------------------------------------------
// Signal generation from new edges
// ------------------------------------------------

func TestEventSignalGenerator_FromNewEdges(t *testing.T) {
	gs := buildSignalTestGraph()
	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	newEdges := []Edge{
		{SourceID: "apple", TargetID: "beats", EdgeType: EdgeAcquired},
		{SourceID: "apple", TargetID: "msft", EdgeType: EdgePartnerOf},
	}

	signals := esg.GenerateFromNewEdges(newEdges)

	if len(signals) == 0 {
		t.Fatal("expected signals from new edges")
	}

	hasAcq := false
	hasPartner := false
	for _, s := range signals {
		if s.EventType == EventAcquisition {
			hasAcq = true
		}
		if s.EventType == EventPartnership {
			hasPartner = true
		}
	}

	if !hasAcq {
		t.Error("expected acquisition signal from new edge")
	}
	if !hasPartner {
		t.Error("expected partnership signal from new edge")
	}
}

// ------------------------------------------------
// Deduplication
// ------------------------------------------------

func TestEventSignalGenerator_Deduplication(t *testing.T) {
	gs := NewGraphStore()
	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	text := `The company acquired a smaller competitor.`
	entities := ExtractEntities(text, DocNews)

	// First call should produce signals.
	signals1 := esg.GenerateFromEntities(entities)

	// Second call with the same text should be deduplicated.
	signals2 := esg.GenerateFromEntities(entities)

	if len(signals1) == 0 {
		t.Fatal("expected signals from first call")
	}
	if len(signals2) != 0 {
		t.Errorf("expected 0 signals from duplicate call, got %d", len(signals2))
	}
}

func TestEventSignalGenerator_DedupeWindowExpiry(t *testing.T) {
	gs := NewGraphStore()
	cfg := DefaultEventSignalConfig()
	cfg.DedupeWindow = 1 * time.Millisecond // Very short window for testing.
	esg := NewEventSignalGenerator(gs, cfg)

	text := `The company acquired a smaller competitor.`
	entities := ExtractEntities(text, DocNews)

	signals1 := esg.GenerateFromEntities(entities)
	if len(signals1) == 0 {
		t.Fatal("expected signals from first call")
	}

	// Wait for the dedup window to expire.
	time.Sleep(5 * time.Millisecond)

	signals2 := esg.GenerateFromEntities(entities)
	if len(signals2) == 0 {
		t.Error("expected signals after dedup window expiry")
	}
}

func TestEventSignalGenerator_PurgeExpired(t *testing.T) {
	gs := NewGraphStore()
	cfg := DefaultEventSignalConfig()
	cfg.DedupeWindow = 1 * time.Millisecond
	esg := NewEventSignalGenerator(gs, cfg)

	text := `The company acquired a smaller competitor.`
	entities := ExtractEntities(text, DocNews)
	esg.GenerateFromEntities(entities)

	time.Sleep(5 * time.Millisecond)

	removed := esg.PurgeExpired()
	if removed == 0 {
		t.Error("expected at least one expired entry to be purged")
	}
}

// ------------------------------------------------
// Signal strength decay with distance
// ------------------------------------------------

func TestEventSignalGenerator_StrengthDecay(t *testing.T) {
	gs := NewGraphStore()

	// Build a chain: a -> b -> c -> d
	gs.AddNode(Node{ID: "a", Label: "Company A", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "b", Label: "Company B", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "c", Label: "Company C", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "d", Label: "Company D", NodeType: NodeCompany})

	gs.AddEdge(Edge{SourceID: "a", TargetID: "b", EdgeType: EdgeOwns})
	gs.AddEdge(Edge{SourceID: "b", TargetID: "c", EdgeType: EdgeOwns})
	gs.AddEdge(Edge{SourceID: "c", TargetID: "d", EdgeType: EdgeOwns})

	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	edges := []Edge{{SourceID: "a", TargetID: "b", EdgeType: EdgeAcquired}}
	signals := esg.GenerateFromNewEdges(edges)

	if len(signals) == 0 {
		t.Fatal("expected signals from new edge")
	}

	// Check that affected entities have decreasing strength.
	for _, s := range signals {
		if s.EventType == EventAcquisition {
			prevStrength := s.SignalStrength
			for _, ae := range s.AffectedEntities {
				if ae.Strength > prevStrength {
					t.Errorf("strength should decay: got %f at distance %d (prev %f)",
						ae.Strength, ae.Distance, prevStrength)
				}
			}
			return
		}
	}
}

// ------------------------------------------------
// Edge cases
// ------------------------------------------------

func TestEventSignalGenerator_EmptyEntities(t *testing.T) {
	gs := NewGraphStore()
	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	signals := esg.GenerateFromEntities(nil)
	if len(signals) != 0 {
		t.Errorf("expected 0 signals for nil entities, got %d", len(signals))
	}

	signals = esg.GenerateFromEntities(&EntitySet{})
	if len(signals) != 0 {
		t.Errorf("expected 0 signals for empty entities, got %d", len(signals))
	}
}

func TestEventSignalGenerator_EmptyEdges(t *testing.T) {
	gs := NewGraphStore()
	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	signals := esg.GenerateFromNewEdges(nil)
	if len(signals) != 0 {
		t.Errorf("expected 0 signals for nil edges, got %d", len(signals))
	}
}

func TestEventSignalGenerator_SignalFingerprint(t *testing.T) {
	gs := NewGraphStore()
	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	text := `The company acquired a smaller competitor.`
	entities := ExtractEntities(text, DocNews)
	signals := esg.GenerateFromEntities(entities)

	for _, s := range signals {
		if s.Fingerprint == "" {
			t.Error("expected non-empty fingerprint")
		}
		if len(s.Fingerprint) < 16 {
			t.Errorf("fingerprint too short: %q", s.Fingerprint)
		}
	}
}

func TestEventSignalGenerator_NoEventsInPlainText(t *testing.T) {
	gs := NewGraphStore()
	esg := NewEventSignalGenerator(gs, DefaultEventSignalConfig())

	text := `The weather is nice today. The sky is blue.`
	entities := ExtractEntities(text, DocNews)
	signals := esg.GenerateFromEntities(entities)

	if len(signals) != 0 {
		t.Errorf("expected 0 signals for plain text, got %d", len(signals))
	}
}

// ------------------------------------------------
// Propagation weight by relationship type
// ------------------------------------------------

func TestRelationshipPropWeight(t *testing.T) {
	tests := []struct {
		edgeType EdgeType
		wantMin  float64
		wantMax  float64
	}{
		{EdgeOwns, 0.95, 1.05},
		{EdgeSubsidiaryOf, 0.95, 1.05},
		{EdgeAcquired, 0.90, 1.0},
		{EdgeDirects, 0.65, 0.75},
		{EdgeSupplies, 0.45, 0.55},
		{EdgePartnerOf, 0.45, 0.55},
		{EdgeCreditorOf, 0.35, 0.45},
		{EdgeAffiliatedTo, 0.25, 0.35},
	}

	for _, tt := range tests {
		t.Run(string(tt.edgeType), func(t *testing.T) {
			got := relationshipPropWeight(tt.edgeType)
			if got < tt.wantMin || got > tt.wantMax {
				t.Errorf("relationshipPropWeight(%s) = %f, want [%f, %f]",
					tt.edgeType, got, tt.wantMin, tt.wantMax)
			}
		})
	}
}

// ------------------------------------------------
// Helper
// ------------------------------------------------

func buildSignalTestGraph() *GraphStore {
	gs := NewGraphStore()

	gs.AddNode(Node{ID: "apple", Label: "Apple Inc.", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "apple-inc", Label: "Apple Inc.", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "beats", Label: "Beats Electronics LLC", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "msft", Label: "Microsoft Corporation", NodeType: NodeCompany})
	gs.AddNode(Node{ID: "tim-cook", Label: "Tim Cook", NodeType: NodePerson})

	gs.AddEdge(Edge{SourceID: "apple", TargetID: "beats", EdgeType: EdgeOwns})
	gs.AddEdge(Edge{SourceID: "tim-cook", TargetID: "apple", EdgeType: EdgeOfficerOf})
	gs.AddEdge(Edge{SourceID: "apple", TargetID: "msft", EdgeType: EdgePartnerOf})

	return gs
}
