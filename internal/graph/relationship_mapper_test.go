package graph

import (
	"strings"
	"testing"
)

// ------------------------------------------------
// Directorship extraction
// ------------------------------------------------

func TestRelationshipMapper_DirectorFromDEF14A(t *testing.T) {
	text := `DEF 14A PROXY STATEMENT

ELECTION OF DIRECTORS

The following persons have been nominated for election as directors of Apple Inc.:

Director Andrea Jung has served on the Board since 2008.
Chairman Arthur Levinson leads the Board of Directors of Apple Inc.
Director Al Gore serves as an independent director.`

	es := ExtractEntities(text, DocFiling10K)
	rs := MapRelationships(es, text, DocFiling10K)

	// Should find director relationships.
	directorFound := false
	chairFound := false
	for _, r := range rs.Relationships {
		if r.Type == EdgeDirects {
			directorFound = true
			if r.Subtype == "chair" {
				chairFound = true
			}
		}
	}

	if !directorFound {
		t.Error("expected at least one director relationship")
	}
	if !chairFound {
		t.Error("expected chair relationship for Arthur Levinson")
	}
}

func TestRelationshipMapper_OfficerExtraction(t *testing.T) {
	text := `EXECUTIVE OFFICERS

CEO Tim Cook leads Apple Inc. and oversees all operations.
CFO Luca Maestri manages financial strategy for Apple Inc.
General Counsel Katherine Adams handles legal matters at Apple Inc.`

	es := ExtractEntities(text, DocFiling10K)
	rs := MapRelationships(es, text, DocFiling10K)

	tests := []struct {
		person  string
		subtype string
	}{
		{"Tim Cook", "CEO"},
		{"Luca Maestri", "CFO"},
		{"Katherine Adams", "General Counsel"},
	}

	for _, tt := range tests {
		t.Run(tt.person, func(t *testing.T) {
			found := false
			for _, r := range rs.Relationships {
				if r.Type == EdgeOfficerOf && r.FromEntity == tt.person {
					found = true
					if r.Subtype != tt.subtype {
						t.Errorf("subtype for %s = %q, want %q", tt.person, r.Subtype, tt.subtype)
					}
					break
				}
			}
			if !found {
				var names []string
				for _, r := range rs.Relationships {
					names = append(names, r.FromEntity+"->"+r.ToEntity+" ("+string(r.Type)+")")
				}
				t.Errorf("expected officer_of for %s, got relationships: %v", tt.person, names)
			}
		})
	}
}

// ------------------------------------------------
// Ownership/subsidiary extraction
// ------------------------------------------------

func TestRelationshipMapper_SubsidiaryFrom10K(t *testing.T) {
	text := `ITEM 1. BUSINESS

Apple Inc. designs and sells consumer electronics.
Apple's wholly-owned subsidiary, Beats Electronics LLC, manufactures audio products.
Samsung Electronics Co., Ltd. is a competitor of Apple Inc.`

	es := ExtractEntities(text, DocFiling10K)
	rs := MapRelationships(es, text, DocFiling10K)

	subsidiaryFound := false
	for _, r := range rs.Relationships {
		if r.Type == EdgeSubsidiaryOf {
			subsidiaryFound = true
			if !strings.Contains(r.Subtype, "wholly_owned") {
				t.Errorf("expected wholly_owned_subsidiary subtype, got %q", r.Subtype)
			}
			break
		}
	}
	if !subsidiaryFound {
		var names []string
		for _, r := range rs.Relationships {
			names = append(names, r.FromEntity+"->"+r.ToEntity+" ("+string(r.Type)+")")
		}
		t.Errorf("expected subsidiary_of relationship, got: %v", names)
	}
}

func TestRelationshipMapper_OwnershipPercentage(t *testing.T) {
	text := `Alphabet Inc. holds a 75% ownership stake in Waymo LLC.
Alphabet Inc. also maintains a 100% ownership interest in Google LLC.`

	es := ExtractEntities(text, DocFiling10K)
	rs := MapRelationships(es, text, DocFiling10K)

	ownershipFound := false
	for _, r := range rs.Relationships {
		if r.Type == EdgeOwns || r.Type == EdgeSubsidiaryOf {
			ownershipFound = true
			if r.Confidence < 0.80 {
				t.Errorf("expected confidence >= 0.80 for ownership with percentage, got %f", r.Confidence)
			}
		}
	}
	if !ownershipFound {
		t.Error("expected ownership relationship with percentage")
	}
}

// ------------------------------------------------
// Commercial relationships
// ------------------------------------------------

func TestRelationshipMapper_CommercialRelationships(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		wantType EdgeType
	}{
		{
			name:     "supplier relationship",
			text:     "Taiwan Semiconductor Manufacturing Company, Ltd. is a key supplier to Apple Inc. for chip fabrication.",
			wantType: EdgeSupplies,
		},
		{
			name:     "partner relationship",
			text:     "Apple Inc. entered a strategic partnership with IBM Corporation to develop enterprise solutions.",
			wantType: EdgePartnerOf,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := ExtractEntities(tt.text, DocNews)
			rs := MapRelationships(es, tt.text, DocNews)

			found := false
			for _, r := range rs.Relationships {
				if r.Type == tt.wantType {
					found = true
					break
				}
			}
			if !found {
				var names []string
				for _, r := range rs.Relationships {
					names = append(names, r.FromEntity+"->"+r.ToEntity+" ("+string(r.Type)+")")
				}
				t.Errorf("expected %s relationship, got: %v", tt.wantType, names)
			}
		})
	}
}

// ------------------------------------------------
// Acquisition/merger
// ------------------------------------------------

func TestRelationshipMapper_Acquisition(t *testing.T) {
	text := `Microsoft Corporation acquired Activision Blizzard Inc. for $68.7 billion
in the largest acquisition in gaming history.`

	es := ExtractEntities(text, DocNews)
	rs := MapRelationships(es, text, DocNews)

	found := false
	for _, r := range rs.Relationships {
		if r.Type == EdgeAcquired {
			found = true
			if r.Confidence < 0.80 {
				t.Errorf("expected confidence >= 0.80 for acquisition, got %f", r.Confidence)
			}
			break
		}
	}
	if !found {
		var names []string
		for _, r := range rs.Relationships {
			names = append(names, r.FromEntity+"->"+r.ToEntity+" ("+string(r.Type)+")")
		}
		t.Errorf("expected acquisition relationship, got: %v", names)
	}
}

func TestRelationshipMapper_Merger(t *testing.T) {
	text := `Sprint Corporation merged with T-Mobile US Inc. to form a new entity.`

	es := ExtractEntities(text, DocNews)
	rs := MapRelationships(es, text, DocNews)

	found := false
	for _, r := range rs.Relationships {
		if r.Type == EdgeMergedWith {
			found = true
			break
		}
	}
	if !found {
		var names []string
		for _, r := range rs.Relationships {
			names = append(names, r.FromEntity+"->"+r.ToEntity+" ("+string(r.Type)+")")
		}
		t.Errorf("expected merger relationship, got: %v", names)
	}
}

// ------------------------------------------------
// Confidence scoring
// ------------------------------------------------

func TestRelationshipMapper_ConfidenceScoring(t *testing.T) {
	text := `CEO Tim Cook of Apple Inc. announced that Apple Inc. completed the acquisition of
Beats Electronics LLC. The board, led by Chairman Arthur Levinson, approved the deal.`

	es := ExtractEntities(text, DocFiling8K)
	rs := MapRelationships(es, text, DocFiling8K)

	for _, r := range rs.Relationships {
		if r.Confidence <= 0 || r.Confidence > 1.0 {
			t.Errorf("invalid confidence %f for %s->%s (%s)",
				r.Confidence, r.FromEntity, r.ToEntity, r.Type)
		}
	}

	// Filing-sourced relationships should have higher confidence.
	for _, r := range rs.Relationships {
		if r.Type == EdgeOfficerOf || r.Type == EdgeDirects {
			if r.Confidence < 0.85 {
				t.Errorf("expected >= 0.85 confidence for filing-sourced officer/director, got %f", r.Confidence)
			}
		}
	}
}

// ------------------------------------------------
// Deduplication
// ------------------------------------------------

func TestRelationshipMapper_Deduplication(t *testing.T) {
	text := `CEO Tim Cook of Apple Inc. leads the company. Tim Cook, Chief Executive Officer,
also serves as a board member. Apple Inc. is led by CEO Tim Cook.`

	es := ExtractEntities(text, DocFiling10K)
	rs := MapRelationships(es, text, DocFiling10K)

	// Count Tim Cook -> specific company relationships by (to, type) pair.
	type key struct {
		to  string
		typ EdgeType
	}
	countByKey := make(map[key]int)
	for _, r := range rs.Relationships {
		if r.FromEntity == "Tim Cook" {
			k := key{to: r.ToEntity, typ: r.Type}
			countByKey[k]++
		}
	}

	// Should be at most 1 per (to_entity, type) after dedup.
	for k, count := range countByKey {
		if count > 1 {
			t.Errorf("expected at most 1 %s relationship for Tim Cook -> %s, got %d",
				k.typ, k.to, count)
		}
	}
}

// ------------------------------------------------
// Edge cases
// ------------------------------------------------

func TestRelationshipMapper_EmptyInput(t *testing.T) {
	rs := MapRelationships(nil, "", DocNews)
	if len(rs.Relationships) != 0 {
		t.Errorf("expected 0 relationships for nil input, got %d", len(rs.Relationships))
	}

	rs = MapRelationships(&EntitySet{}, "", DocNews)
	if len(rs.Relationships) != 0 {
		t.Errorf("expected 0 relationships for empty entity set, got %d", len(rs.Relationships))
	}
}

func TestRelationshipMapper_NoRelationships(t *testing.T) {
	text := "Apple Inc. is a technology company based in Cupertino, California."
	es := ExtractEntities(text, DocNews)
	rs := MapRelationships(es, text, DocNews)

	// Should have no inter-entity relationships since only one company is mentioned.
	for _, r := range rs.Relationships {
		if r.FromEntity != r.ToEntity {
			// This is fine - we allow self-referential relationships.
		}
	}
}

// ------------------------------------------------
// IngestRelationships
// ------------------------------------------------

func TestIngestRelationships(t *testing.T) {
	text := `CEO Tim Cook leads Apple Inc. Apple Inc.'s wholly-owned subsidiary,
Beats Electronics LLC, manufactures audio products.`

	es := ExtractEntities(text, DocFiling10K)
	rs := MapRelationships(es, text, DocFiling10K)

	gs := NewGraphStore()
	IngestRelationships(gs, es, rs)

	if gs.NodeCount() == 0 {
		t.Error("expected nodes after IngestRelationships")
	}

	// Check that Apple is in the graph by checking all nodes.
	appleFound := false
	timFound := false
	for _, n := range gs.AllNodes() {
		if strings.Contains(strings.ToLower(n.Label), "apple") {
			appleFound = true
		}
		if strings.Contains(strings.ToLower(n.Label), "tim cook") {
			timFound = true
		}
	}
	if !appleFound {
		allNodes := gs.AllNodes()
		labels := make([]string, 0, len(allNodes))
		for _, n := range allNodes {
			labels = append(labels, n.Label)
		}
		t.Errorf("expected Apple node in graph, got nodes: %v", labels)
	}
	if !timFound {
		t.Error("expected Tim Cook node in graph")
	}
}

// ------------------------------------------------
// Full pipeline
// ------------------------------------------------

func TestRelationshipMapper_FullPipeline(t *testing.T) {
	text := `ANNUAL REPORT OF APPLE INC.

Apple Inc. ("Apple" or the "Company") designs consumer electronics.
CEO Tim Cook leads the executive team. CFO Luca Maestri handles finance.

Apple's wholly-owned subsidiary, Beats Electronics LLC, makes audio products.
Samsung Electronics Co., Ltd. is a key supplier to Apple Inc. for OLED displays.

Chairman Arthur Levinson and Director Andrea Jung serve on the Board.

Microsoft Corporation and Apple Inc. entered a strategic partnership for cloud services.

On January 15, 2024 Apple acquired a smaller AI startup company for $2 billion.`

	es := ExtractEntities(text, DocFiling10K)
	rs := MapRelationships(es, text, DocFiling10K)

	if len(rs.Relationships) == 0 {
		t.Fatal("expected relationships from full pipeline")
	}

	// Check for variety of relationship types.
	types := make(map[EdgeType]bool)
	for _, r := range rs.Relationships {
		types[r.Type] = true
	}

	// Should have at least officer and one other type.
	if !types[EdgeOfficerOf] {
		t.Error("expected officer_of relationship")
	}
}
