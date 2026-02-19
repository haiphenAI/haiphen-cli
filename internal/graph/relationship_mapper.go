package graph

import (
	"regexp"
	"strings"
)

// Relationship represents a typed, scored relationship between two entities.
type Relationship struct {
	FromEntity   string   `json:"from_entity"`
	ToEntity     string   `json:"to_entity"`
	Type         EdgeType `json:"type"`
	Subtype      string   `json:"subtype,omitempty"`
	Confidence   float64  `json:"confidence"`
	EvidenceSpan string   `json:"evidence_span,omitempty"`
}

// RelationshipSet holds extracted relationships.
type RelationshipSet struct {
	Relationships []Relationship `json:"relationships"`
}

// ---------- Regex patterns for relationship extraction ----------

var (
	// Ownership patterns: "wholly-owned subsidiary", "XX% ownership", "parent company".
	reSubsidiary = regexp.MustCompile(
		`(?i)\b(wholly[- ]owned\s+subsidiary|` +
			`(?:majority|minority)[- ]owned\s+subsidiary|` +
			`indirect(?:ly[- ]owned)?\s+subsidiary)\b`)

	reOwnershipPct = regexp.MustCompile(
		`(?i)(\d{1,3}(?:\.\d+)?)\s*%\s*(?:ownership|interest|stake|equity|owned|holding)`)

	reParentCompany = regexp.MustCompile(
		`(?i)\b(parent\s+company|holding\s+company|parent\s+entity)\b`)

	// Directorship patterns: "serves on the board", "independent director", "board member".
	reDirector = regexp.MustCompile(
		`(?i)\b((?:independent|executive|non[- ]executive|lead)\s+director|` +
			`board\s+(?:member|seat)|` +
			`(?:serves?|sat|sits?|serving)\s+(?:on\s+)?(?:the\s+)?board(?:\s+of\s+directors)?|` +
			`member\s+of\s+(?:the\s+)?board|` +
			`chairman\s+of\s+the\s+board|chairperson|chairwoman|chairman)\b`)

	// Officer patterns: CEO, CFO, President, etc.
	reOfficer = regexp.MustCompile(
		`(?i)\b((?:Chief\s+)?(?:Executive|Financial|Technology|Operating|Information|Marketing|Revenue|Strategy|Legal|Compliance|Risk|Data|Product|People)\s+Officer|` +
			`CEO|CFO|CTO|COO|CIO|CMO|CRO|CSO|CLO|CPO|CHRO|` +
			`President|Vice\s+President|Senior\s+Vice\s+President|` +
			`General\s+Counsel|Secretary|Treasurer|Controller|Comptroller)\b`)

	// Commercial relationships: supplier, customer, partner.
	reSupplier = regexp.MustCompile(
		`(?i)\b(supplier|vendor|provider|supplies?\s+(?:to|for)|` +
			`supply\s+(?:agreement|contract|chain\s+partner)|` +
			`key\s+supplier|major\s+supplier|sole\s+supplier|single[- ]source\s+supplier)\b`)

	reCustomer = regexp.MustCompile(
		`(?i)\b(customer|client|buyer|purchaser|` +
			`largest\s+customer|key\s+customer|major\s+customer|` +
			`purchase\s+agreement|supply\s+agreement\s+with)\b`)

	rePartner = regexp.MustCompile(
		`(?i)\b(strategic\s+partner(?:ship)?|joint\s+venture|alliance|` +
			`collaboration\s+agreement|licensing\s+agreement|technology\s+partner|` +
			`distribution\s+agreement|co[- ]development)\b`)

	// Financial relationships: creditor, investor.
	reInvestor = regexp.MustCompile(
		`(?i)\b(investor|invested\s+in|equity\s+stake|venture\s+capital|` +
			`private\s+equity|angel\s+invest(?:or|ment)|seed\s+(?:investor|round)|` +
			`series\s+[A-Z]\s+(?:investor|round|funding))\b`)

	reCreditor = regexp.MustCompile(
		`(?i)\b(creditor|lender|debt\s+holder|bondholder|note\s+holder|` +
			`credit\s+(?:facility|agreement|line)|loan\s+(?:agreement|facility)|` +
			`revolving\s+credit)\b`)

	// Acquisition/merger patterns.
	reAcquisition = regexp.MustCompile(
		`(?i)\b(acquired|acquisition\s+of|purchased|takeover\s+of|` +
			`completed\s+(?:the\s+)?acquisition|to\s+acquire|agreement\s+to\s+acquire)\b`)

	reMerger = regexp.MustCompile(
		`(?i)\b(merged\s+with|merger\s+(?:with|of|between)|` +
			`combination\s+(?:with|of)|amalgamation)\b`)
)

// MapRelationships extracts relationships from an entity set and the source text.
// It pairs entities with their contextual relationship indicators.
func MapRelationships(entities *EntitySet, text string, docType DocType) *RelationshipSet {
	if entities == nil || len(entities.Entities) == 0 {
		return &RelationshipSet{}
	}

	var rels []Relationship

	// Categorize entities by type.
	companies := filterEntities(entities, EntityCompany)
	persons := filterEntities(entities, EntityPerson)

	// 1. Extract ownership/subsidiary relationships between companies.
	rels = append(rels, extractOwnershipRelationships(companies, text)...)

	// 2. Extract directorship relationships (person -> company).
	rels = append(rels, extractDirectorships(persons, companies, text, docType)...)

	// 3. Extract officer relationships (person -> company).
	rels = append(rels, extractOfficerships(persons, companies, text, docType)...)

	// 4. Extract commercial relationships between companies.
	rels = append(rels, extractCommercialRelationships(companies, text)...)

	// 5. Extract financial relationships.
	rels = append(rels, extractFinancialRelationships(companies, text)...)

	// 6. Extract acquisition/merger relationships.
	rels = append(rels, extractAcquisitionRelationships(companies, text)...)

	// Deduplicate by (from, to, type).
	rels = deduplicateRelationships(rels)

	return &RelationshipSet{Relationships: rels}
}

// ---------- Ownership extraction ----------

func extractOwnershipRelationships(companies []Entity, text string) []Relationship {
	var rels []Relationship

	// Check for subsidiary patterns near company mentions.
	for i, company := range companies {
		for _, mention := range company.Mentions {
			ctx := contextWindow(text, mention.StartPos, mention.EndPos, 200)

			// Check for subsidiary indicators.
			if reSubsidiary.MatchString(ctx) {
				// Find the closest other company in the context.
				for j, other := range companies {
					if i == j {
						continue
					}
					if mentionedInWindow(ctx, other) {
						pct := extractOwnershipPercentage(ctx)
						subtype := "subsidiary"
						if pct > 0 && pct < 50 {
							subtype = "minority_stake"
						} else if pct >= 50 && pct < 100 {
							subtype = "majority_subsidiary"
						} else if pct == 100 || strings.Contains(strings.ToLower(ctx), "wholly-owned") || strings.Contains(strings.ToLower(ctx), "wholly owned") {
							subtype = "wholly_owned_subsidiary"
							pct = 100
						}

						confidence := 0.80
						if pct > 0 {
							confidence = 0.90
						}

						rels = append(rels, Relationship{
							FromEntity:   company.Name,
							ToEntity:     other.Name,
							Type:         EdgeSubsidiaryOf,
							Subtype:      subtype,
							Confidence:   confidence,
							EvidenceSpan: truncate(ctx, 200),
						})
						break
					}
				}
			}

			// Check for parent company indicators.
			if reParentCompany.MatchString(ctx) {
				for j, other := range companies {
					if i == j {
						continue
					}
					if mentionedInWindow(ctx, other) {
						rels = append(rels, Relationship{
							FromEntity:   company.Name,
							ToEntity:     other.Name,
							Type:         EdgeParentOf,
							Subtype:      "parent",
							Confidence:   0.85,
							EvidenceSpan: truncate(ctx, 200),
						})
						break
					}
				}
			}
		}
	}

	// Explicit ownership percentages in the text.
	for _, match := range reOwnershipPct.FindAllStringSubmatchIndex(text, -1) {
		if match[2] < 0 || match[3] < 0 {
			continue
		}
		ctx := contextWindow(text, match[0], match[1], 200)

		// Find the two companies closest to this mention.
		var nearby []Entity
		for _, c := range companies {
			if mentionedInWindow(ctx, c) {
				nearby = append(nearby, c)
			}
			if len(nearby) >= 2 {
				break
			}
		}
		if len(nearby) >= 2 {
			rels = append(rels, Relationship{
				FromEntity:   nearby[0].Name,
				ToEntity:     nearby[1].Name,
				Type:         EdgeOwns,
				Subtype:      "ownership_stake",
				Confidence:   0.85,
				EvidenceSpan: truncate(ctx, 200),
			})
		}
	}

	return rels
}

// ---------- Directorship extraction ----------

func extractDirectorships(persons, companies []Entity, text string, docType DocType) []Relationship {
	var rels []Relationship

	for _, person := range persons {
		for _, mention := range person.Mentions {
			// Use a tight window around the person mention.
			ctx := contextWindow(text, mention.StartPos, mention.EndPos, 100)
			ctxLower := strings.ToLower(ctx)

			// Check for director indicators.
			hasDirector := reDirector.MatchString(ctx)

			// Also check for "Chairman" title patterns near the person
			// (which may have been captured via the person extractor as a title).
			hasChair := strings.Contains(ctxLower, "chairman") ||
				strings.Contains(ctxLower, "chairperson") ||
				strings.Contains(ctxLower, "chairwoman")

			if !hasDirector && !hasChair {
				continue
			}

			// Skip if this person is better classified as an officer (CEO, CFO, etc.)
			// to avoid double-counting.
			if reOfficer.MatchString(ctx) && !hasChair &&
				!strings.Contains(ctxLower, "director") &&
				!strings.Contains(ctxLower, "board") {
				continue
			}

			// Determine director subtype.
			subtype := "director"
			if hasChair {
				subtype = "chair"
			} else if strings.Contains(ctxLower, "independent") {
				subtype = "independent_director"
			} else if strings.Contains(ctxLower, "executive director") {
				subtype = "executive_director"
			} else if strings.Contains(ctxLower, "lead director") {
				subtype = "lead_director"
			}

			confidence := 0.82
			if docType == DocFiling10K || docType == DocFiling10Q || docType == DocFiling8K {
				confidence = 0.90
			}

			// Find the company this person directs.
			target := findClosestCompany(companies, ctx, person.Name)
			if target != "" {
				rels = append(rels, Relationship{
					FromEntity:   person.Name,
					ToEntity:     target,
					Type:         EdgeDirects,
					Subtype:      subtype,
					Confidence:   confidence,
					EvidenceSpan: truncate(ctx, 200),
				})
			}
		}
	}

	return rels
}

// ---------- Officer extraction ----------

func extractOfficerships(persons, companies []Entity, text string, docType DocType) []Relationship {
	var rels []Relationship

	for _, person := range persons {
		for _, mention := range person.Mentions {
			// Use a very tight window: just 5 chars before and after the person name.
			// Officer titles are typically immediately before or after the name.
			tightStart := mention.StartPos - 60
			if tightStart < 0 {
				tightStart = 0
			}
			tightEnd := mention.EndPos + 60
			if tightEnd > len(text) {
				tightEnd = len(text)
			}
			tightCtx := text[tightStart:tightEnd]

			allMatches := reOfficer.FindAllStringSubmatchIndex(tightCtx, -1)
			if len(allMatches) == 0 {
				continue
			}

			// The person's name position within the tight context.
			nameStartInCtx := mention.StartPos - tightStart
			nameEndInCtx := mention.EndPos - tightStart

			// Find the officer title closest to the person's name.
			// Prefer titles immediately before the name (e.g., "CEO Tim Cook")
			// or immediately after (e.g., "Tim Cook, CEO").
			bestTitle := ""
			bestDist := len(tightCtx) + 1
			for _, m := range allMatches {
				if m[2] >= 0 && m[3] >= 0 {
					titleText := tightCtx[m[2]:m[3]]
					titleEnd := m[3]
					titleStart := m[2]

					// Distance: gap between title end and name start, or name end and title start.
					var dist int
					if titleEnd <= nameStartInCtx {
						dist = nameStartInCtx - titleEnd
					} else if titleStart >= nameEndInCtx {
						dist = titleStart - nameEndInCtx
					} else {
						dist = 0 // overlapping
					}

					if dist < bestDist {
						bestDist = dist
						bestTitle = titleText
					}
				}
			}

			if bestTitle == "" || bestDist > 30 {
				continue
			}

			subtype := normalizeOfficerTitle(bestTitle)

			confidence := 0.85
			if docType == DocFiling10K || docType == DocFiling10Q || docType == DocFiling8K {
				confidence = 0.92
			}

			// Use wider context to find the company.
			wideCtx := contextWindow(text, mention.StartPos, mention.EndPos, 150)
			target := findClosestCompany(companies, wideCtx, person.Name)
			if target != "" {
				rels = append(rels, Relationship{
					FromEntity:   person.Name,
					ToEntity:     target,
					Type:         EdgeOfficerOf,
					Subtype:      subtype,
					Confidence:   confidence,
					EvidenceSpan: truncate(tightCtx, 200),
				})
			}
		}
	}

	return rels
}

// ---------- Commercial relationship extraction ----------

func extractCommercialRelationships(companies []Entity, text string) []Relationship {
	var rels []Relationship

	for i, company := range companies {
		for _, mention := range company.Mentions {
			ctx := contextWindow(text, mention.StartPos, mention.EndPos, 200)

			// Supplier.
			if reSupplier.MatchString(ctx) {
				for j, other := range companies {
					if i == j {
						continue
					}
					if mentionedInWindow(ctx, other) {
						rels = append(rels, Relationship{
							FromEntity:   company.Name,
							ToEntity:     other.Name,
							Type:         EdgeSupplies,
							Subtype:      "supplier",
							Confidence:   0.75,
							EvidenceSpan: truncate(ctx, 200),
						})
						break
					}
				}
			}

			// Customer.
			if reCustomer.MatchString(ctx) {
				for j, other := range companies {
					if i == j {
						continue
					}
					if mentionedInWindow(ctx, other) {
						rels = append(rels, Relationship{
							FromEntity:   company.Name,
							ToEntity:     other.Name,
							Type:         EdgeCustomerOf,
							Subtype:      "customer",
							Confidence:   0.75,
							EvidenceSpan: truncate(ctx, 200),
						})
						break
					}
				}
			}

			// Partner.
			if rePartner.MatchString(ctx) {
				for j, other := range companies {
					if i == j {
						continue
					}
					if mentionedInWindow(ctx, other) {
						rels = append(rels, Relationship{
							FromEntity:   company.Name,
							ToEntity:     other.Name,
							Type:         EdgePartnerOf,
							Subtype:      "strategic_partner",
							Confidence:   0.78,
							EvidenceSpan: truncate(ctx, 200),
						})
						break
					}
				}
			}
		}
	}

	return rels
}

// ---------- Financial relationship extraction ----------

func extractFinancialRelationships(companies []Entity, text string) []Relationship {
	var rels []Relationship

	for i, company := range companies {
		for _, mention := range company.Mentions {
			ctx := contextWindow(text, mention.StartPos, mention.EndPos, 200)

			if reInvestor.MatchString(ctx) {
				for j, other := range companies {
					if i == j {
						continue
					}
					if mentionedInWindow(ctx, other) {
						rels = append(rels, Relationship{
							FromEntity:   company.Name,
							ToEntity:     other.Name,
							Type:         EdgeInvestsIn,
							Subtype:      "investor",
							Confidence:   0.72,
							EvidenceSpan: truncate(ctx, 200),
						})
						break
					}
				}
			}

			if reCreditor.MatchString(ctx) {
				for j, other := range companies {
					if i == j {
						continue
					}
					if mentionedInWindow(ctx, other) {
						rels = append(rels, Relationship{
							FromEntity:   company.Name,
							ToEntity:     other.Name,
							Type:         EdgeCreditorOf,
							Subtype:      "creditor",
							Confidence:   0.70,
							EvidenceSpan: truncate(ctx, 200),
						})
						break
					}
				}
			}
		}
	}

	return rels
}

// ---------- Acquisition/merger extraction ----------

func extractAcquisitionRelationships(companies []Entity, text string) []Relationship {
	var rels []Relationship

	for _, match := range reAcquisition.FindAllStringIndex(text, -1) {
		ctx := contextWindow(text, match[0], match[1], 250)

		var nearby []Entity
		for _, c := range companies {
			if mentionedInWindow(ctx, c) {
				nearby = append(nearby, c)
			}
			if len(nearby) >= 2 {
				break
			}
		}
		if len(nearby) >= 2 {
			rels = append(rels, Relationship{
				FromEntity:   nearby[0].Name,
				ToEntity:     nearby[1].Name,
				Type:         EdgeAcquired,
				Subtype:      "acquisition",
				Confidence:   0.85,
				EvidenceSpan: truncate(ctx, 200),
			})
		}
	}

	for _, match := range reMerger.FindAllStringIndex(text, -1) {
		ctx := contextWindow(text, match[0], match[1], 250)

		var nearby []Entity
		for _, c := range companies {
			if mentionedInWindow(ctx, c) {
				nearby = append(nearby, c)
			}
			if len(nearby) >= 2 {
				break
			}
		}
		if len(nearby) >= 2 {
			rels = append(rels, Relationship{
				FromEntity:   nearby[0].Name,
				ToEntity:     nearby[1].Name,
				Type:         EdgeMergedWith,
				Subtype:      "merger",
				Confidence:   0.83,
				EvidenceSpan: truncate(ctx, 200),
			})
		}
	}

	return rels
}

// ---------- Helpers ----------

func filterEntities(es *EntitySet, t EntityType) []Entity {
	var result []Entity
	for _, e := range es.Entities {
		if e.Type == t {
			result = append(result, e)
		}
	}
	return result
}

func contextWindow(text string, start, end, window int) string {
	ctxStart := start - window
	if ctxStart < 0 {
		ctxStart = 0
	}
	ctxEnd := end + window
	if ctxEnd > len(text) {
		ctxEnd = len(text)
	}
	return text[ctxStart:ctxEnd]
}

func mentionedInWindow(window string, entity Entity) bool {
	lower := strings.ToLower(window)
	if strings.Contains(lower, strings.ToLower(entity.Name)) {
		return true
	}
	for _, alias := range entity.Aliases {
		if len(alias) >= 2 && strings.Contains(lower, strings.ToLower(alias)) {
			return true
		}
	}
	return false
}

func findClosestCompany(companies []Entity, ctx string, excludeName string) string {
	lower := strings.ToLower(ctx)
	for _, c := range companies {
		if strings.EqualFold(c.Name, excludeName) {
			continue
		}
		if strings.Contains(lower, strings.ToLower(c.Name)) {
			return c.Name
		}
		for _, alias := range c.Aliases {
			if len(alias) >= 2 && strings.Contains(lower, strings.ToLower(alias)) {
				return c.Name
			}
		}
	}
	// If no other company found, return the first company (the one the filing is about).
	if len(companies) > 0 && !strings.EqualFold(companies[0].Name, excludeName) {
		return companies[0].Name
	}
	if len(companies) > 1 {
		return companies[1].Name
	}
	return ""
}

func extractOwnershipPercentage(text string) float64 {
	matches := reOwnershipPct.FindAllStringSubmatch(text, 1)
	if len(matches) == 0 {
		return 0
	}
	pctStr := matches[0][1]
	return parseSimpleFloat(pctStr)
}

func parseSimpleFloat(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	var result float64
	decimalSeen := false
	divisor := 1.0
	for _, ch := range s {
		if ch >= '0' && ch <= '9' {
			if decimalSeen {
				divisor *= 10
				result += float64(ch-'0') / divisor
			} else {
				result = result*10 + float64(ch-'0')
			}
		} else if ch == '.' && !decimalSeen {
			decimalSeen = true
		}
	}
	return result
}

func normalizeOfficerTitle(title string) string {
	lower := strings.ToLower(strings.TrimSpace(title))
	switch {
	case lower == "ceo" || strings.Contains(lower, "executive officer"):
		return "CEO"
	case lower == "cfo" || strings.Contains(lower, "financial officer"):
		return "CFO"
	case lower == "cto" || strings.Contains(lower, "technology officer"):
		return "CTO"
	case lower == "coo" || strings.Contains(lower, "operating officer"):
		return "COO"
	case lower == "cio" || strings.Contains(lower, "information officer"):
		return "CIO"
	case strings.Contains(lower, "president"):
		return "President"
	case strings.Contains(lower, "general counsel"):
		return "General Counsel"
	case strings.Contains(lower, "secretary"):
		return "Secretary"
	case strings.Contains(lower, "treasurer"):
		return "Treasurer"
	default:
		return title
	}
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func deduplicateRelationships(rels []Relationship) []Relationship {
	type key struct {
		from, to string
		typ      EdgeType
	}
	seen := make(map[key]int)
	var result []Relationship

	for _, r := range rels {
		k := key{from: r.FromEntity, to: r.ToEntity, typ: r.Type}
		if idx, ok := seen[k]; ok {
			// Keep the higher confidence one.
			if r.Confidence > result[idx].Confidence {
				result[idx] = r
			}
		} else {
			seen[k] = len(result)
			result = append(result, r)
		}
	}

	return result
}

// IngestRelationships takes a RelationshipSet and populates a GraphStore with
// nodes and edges. It resolves entity names to existing nodes or creates new ones.
func IngestRelationships(gs *GraphStore, entities *EntitySet, rels *RelationshipSet) {
	if gs == nil || entities == nil || rels == nil {
		return
	}

	// Create nodes for all entities.
	nodeMap := make(map[string]string) // entity name (lower) -> node ID
	for _, e := range entities.Entities {
		var nt NodeType
		switch e.Type {
		case EntityCompany:
			nt = NodeCompany
		case EntityPerson:
			nt = NodePerson
		default:
			continue
		}

		id := sanitizeID(e.Name)
		node := Node{
			ID:       id,
			Label:    e.Name,
			NodeType: nt,
		}
		gs.AddNode(node)
		nodeMap[strings.ToLower(e.Name)] = id
	}

	// Create edges for all relationships.
	for _, r := range rels.Relationships {
		fromID, ok1 := nodeMap[strings.ToLower(r.FromEntity)]
		toID, ok2 := nodeMap[strings.ToLower(r.ToEntity)]
		if !ok1 || !ok2 {
			continue
		}

		edge := Edge{
			SourceID:   fromID,
			TargetID:   toID,
			EdgeType:   r.Type,
			Subtype:    r.Subtype,
			Confidence: r.Confidence,
			Evidence:   r.EvidenceSpan,
			Weight:     r.Confidence, // Weight equals confidence for ranking.
		}
		gs.AddEdge(edge)
	}
}

// sanitizeID creates a URL-safe ID from a label.
func sanitizeID(label string) string {
	lower := strings.ToLower(strings.TrimSpace(label))
	var b strings.Builder
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == ' ' || r == '-' || r == '_' {
			b.WriteByte('-')
		}
	}
	return b.String()
}
