package graph

import (
	"sort"
	"strings"
	"time"
)

// Interlock represents a shared director/officer across multiple companies.
type Interlock struct {
	Person           Node             `json:"person"`
	Companies        []InterlockEntry `json:"companies"`
	SignificanceScore float64         `json:"significance_score"`
	FirstDetected    time.Time        `json:"first_detected"`
}

// InterlockEntry records a single company role in an interlock.
type InterlockEntry struct {
	Company  Node     `json:"company"`
	Roles    []string `json:"roles"`
	EdgeType EdgeType `json:"edge_type"`
}

// InterlockDetector finds shared directors/officers across a portfolio of companies.
type InterlockDetector struct {
	store *GraphStore
}

// NewInterlockDetector creates a detector backed by the given graph store.
func NewInterlockDetector(store *GraphStore) *InterlockDetector {
	return &InterlockDetector{store: store}
}

// DetectInterlocks finds all persons who serve as director or officer at
// two or more companies in the given portfolio. Results are ranked by
// significance score.
func (id *InterlockDetector) DetectInterlocks(portfolioCompanyIDs []string) []Interlock {
	id.store.mu.RLock()
	defer id.store.mu.RUnlock()

	// Build a set of portfolio company IDs for fast lookup.
	portfolioSet := make(map[string]bool, len(portfolioCompanyIDs))
	for _, cid := range portfolioCompanyIDs {
		portfolioSet[cid] = true
	}

	// Map: person ID -> list of (company, roles, edgetype).
	personCompanies := make(map[string][]InterlockEntry)

	for _, companyID := range portfolioCompanyIDs {
		company := id.store.nodes[companyID]
		if company == nil {
			continue
		}

		// Find incoming edges to this company: person --directs--> company
		// and person --officer_of--> company.
		if inEdges, ok := id.store.in[companyID]; ok {
			for eid := range inEdges {
				e := id.store.edges[eid]
				if e == nil {
					continue
				}
				if e.EdgeType != EdgeDirects && e.EdgeType != EdgeOfficerOf {
					continue
				}

				person := id.store.nodes[e.SourceID]
				if person == nil || person.NodeType != NodePerson {
					continue
				}

				roles := extractRolesFromEdge(e)
				entry := InterlockEntry{
					Company:  *company,
					Roles:    roles,
					EdgeType: e.EdgeType,
				}
				personCompanies[person.ID] = append(personCompanies[person.ID], entry)
			}
		}

		// Also check outbound: company --has_officer--> person or
		// company --directed_by--> person.
		if outEdges, ok := id.store.out[companyID]; ok {
			for eid := range outEdges {
				e := id.store.edges[eid]
				if e == nil {
					continue
				}
				if e.EdgeType != EdgeDirectedBy && e.EdgeType != EdgeHasOfficer {
					continue
				}

				person := id.store.nodes[e.TargetID]
				if person == nil || person.NodeType != NodePerson {
					continue
				}

				roles := extractRolesFromEdge(e)
				entry := InterlockEntry{
					Company:  *company,
					Roles:    roles,
					EdgeType: e.EdgeType,
				}
				personCompanies[person.ID] = append(personCompanies[person.ID], entry)
			}
		}
	}

	// Filter to persons with 2+ companies.
	var interlocks []Interlock
	now := time.Now().UTC()

	for personID, entries := range personCompanies {
		// Deduplicate company entries per person.
		deduped := deduplicateCompanyEntries(entries)
		if len(deduped) < 2 {
			continue
		}

		person := id.store.nodes[personID]
		if person == nil {
			continue
		}

		sig := computeSignificance(deduped)

		interlocks = append(interlocks, Interlock{
			Person:           *person,
			Companies:        deduped,
			SignificanceScore: sig,
			FirstDetected:    now,
		})
	}

	// Sort by significance score (descending).
	sort.Slice(interlocks, func(i, j int) bool {
		return interlocks[i].SignificanceScore > interlocks[j].SignificanceScore
	})

	return interlocks
}

// DetectNewInterlocks compares a new set of person-company edges against
// the existing graph and returns only the newly detected interlocks.
func (id *InterlockDetector) DetectNewInterlocks(
	portfolioCompanyIDs []string,
	existingInterlocks []Interlock,
) []Interlock {
	all := id.DetectInterlocks(portfolioCompanyIDs)

	// Build a set of existing interlock keys.
	existingKeys := make(map[string]bool)
	for _, il := range existingInterlocks {
		existingKeys[interlockKey(il)] = true
	}

	var newOnes []Interlock
	for _, il := range all {
		if !existingKeys[interlockKey(il)] {
			newOnes = append(newOnes, il)
		}
	}
	return newOnes
}

// PersonInterlocks returns interlocks for a specific person across the
// entire graph (not limited to a portfolio).
func (id *InterlockDetector) PersonInterlocks(personID string) *Interlock {
	id.store.mu.RLock()
	defer id.store.mu.RUnlock()

	person := id.store.nodes[personID]
	if person == nil || person.NodeType != NodePerson {
		return nil
	}

	var entries []InterlockEntry

	// Find outbound directs/officer_of edges from this person.
	if outEdges, ok := id.store.out[personID]; ok {
		for eid := range outEdges {
			e := id.store.edges[eid]
			if e == nil {
				continue
			}
			if e.EdgeType != EdgeDirects && e.EdgeType != EdgeOfficerOf {
				continue
			}
			company := id.store.nodes[e.TargetID]
			if company == nil {
				continue
			}
			roles := extractRolesFromEdge(e)
			entries = append(entries, InterlockEntry{
				Company:  *company,
				Roles:    roles,
				EdgeType: e.EdgeType,
			})
		}
	}

	deduped := deduplicateCompanyEntries(entries)
	if len(deduped) < 2 {
		return nil
	}

	return &Interlock{
		Person:           *person,
		Companies:        deduped,
		SignificanceScore: computeSignificance(deduped),
		FirstDetected:    time.Now().UTC(),
	}
}

// ---------- Helpers ----------

// extractRolesFromEdge gets the role(s) from an edge's subtype and properties.
func extractRolesFromEdge(e *Edge) []string {
	var roles []string
	if e.Subtype != "" {
		roles = append(roles, e.Subtype)
	}
	if e.Properties != nil {
		if r, ok := e.Properties["role"]; ok && r != "" {
			roles = append(roles, r)
		}
		if r, ok := e.Properties["title"]; ok && r != "" {
			roles = append(roles, r)
		}
	}
	if len(roles) == 0 {
		switch e.EdgeType {
		case EdgeDirects, EdgeDirectedBy:
			roles = []string{"director"}
		case EdgeOfficerOf, EdgeHasOfficer:
			roles = []string{"officer"}
		}
	}
	return roles
}

// deduplicateCompanyEntries merges entries for the same company, combining roles.
func deduplicateCompanyEntries(entries []InterlockEntry) []InterlockEntry {
	byCompany := make(map[string]*InterlockEntry)
	var order []string

	for _, e := range entries {
		key := e.Company.ID
		if existing, ok := byCompany[key]; ok {
			// Merge roles.
			for _, r := range e.Roles {
				found := false
				for _, er := range existing.Roles {
					if strings.EqualFold(er, r) {
						found = true
						break
					}
				}
				if !found {
					existing.Roles = append(existing.Roles, r)
				}
			}
		} else {
			cp := e
			byCompany[key] = &cp
			order = append(order, key)
		}
	}

	result := make([]InterlockEntry, 0, len(byCompany))
	for _, key := range order {
		result = append(result, *byCompany[key])
	}
	return result
}

// computeSignificance scores an interlock based on:
//   - Number of companies (more = higher significance)
//   - Role weight: chair=1.0 > executive_director=0.9 > CEO=0.85 > director=0.7 > officer=0.6 > advisory=0.3
//   - Company count bonus
func computeSignificance(entries []InterlockEntry) float64 {
	if len(entries) < 2 {
		return 0
	}

	// Base score from number of companies.
	companyScore := float64(len(entries)) / 10.0 // 2 companies = 0.2, 5 = 0.5
	if companyScore > 1.0 {
		companyScore = 1.0
	}

	// Max role weight across all entries.
	maxRoleWeight := 0.0
	for _, e := range entries {
		for _, role := range e.Roles {
			w := roleWeight(role)
			if w > maxRoleWeight {
				maxRoleWeight = w
			}
		}
	}

	// Combine: 60% role weight + 40% company count.
	score := 0.6*maxRoleWeight + 0.4*companyScore

	// Bonus for having both director and officer roles.
	hasDirector := false
	hasOfficer := false
	for _, e := range entries {
		if e.EdgeType == EdgeDirects || e.EdgeType == EdgeDirectedBy {
			hasDirector = true
		}
		if e.EdgeType == EdgeOfficerOf || e.EdgeType == EdgeHasOfficer {
			hasOfficer = true
		}
	}
	if hasDirector && hasOfficer {
		score += 0.1
	}

	if score > 1.0 {
		score = 1.0
	}

	return score
}

// roleWeight assigns a significance weight to a role.
func roleWeight(role string) float64 {
	lower := strings.ToLower(strings.TrimSpace(role))
	switch {
	case lower == "chair" || lower == "chairman" || lower == "chairwoman" || lower == "chairperson":
		return 1.0
	case lower == "executive_director" || lower == "executive director":
		return 0.9
	case lower == "ceo" || lower == "chief executive officer":
		return 0.85
	case lower == "president":
		return 0.80
	case lower == "cfo" || lower == "chief financial officer":
		return 0.80
	case lower == "cto" || lower == "chief technology officer":
		return 0.75
	case strings.Contains(lower, "independent") && strings.Contains(lower, "director"):
		return 0.70
	case lower == "lead_director" || lower == "lead director":
		return 0.70
	case lower == "director":
		return 0.65
	case strings.Contains(lower, "officer"):
		return 0.60
	case lower == "advisory" || strings.Contains(lower, "advisory"):
		return 0.30
	default:
		return 0.50
	}
}

// interlockKey creates a unique key for an interlock for dedup purposes.
func interlockKey(il Interlock) string {
	companyIDs := make([]string, 0, len(il.Companies))
	for _, c := range il.Companies {
		companyIDs = append(companyIDs, c.Company.ID)
	}
	sort.Strings(companyIDs)
	return il.Person.ID + ":" + strings.Join(companyIDs, ",")
}
