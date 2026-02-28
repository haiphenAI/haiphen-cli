package planner

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// ProspectContext bundles an investigation + lead for planner input.
type ProspectContext struct {
	LeadID          string             `json:"lead_id"`
	EntityName      string             `json:"entity_name"`
	VulnerabilityID string             `json:"vulnerability_id"`
	Summary         string             `json:"summary"`
	CrawledText     string             `json:"crawled_text,omitempty"`
	ServiceScores   map[string]float64 `json:"service_scores"`
	Requirements    []string           `json:"requirements"`
	Findings        map[string]string  `json:"findings"`
	Constraints     []string           `json:"constraints,omitempty"`
	EdgeCases       []string           `json:"edge_cases,omitempty"`
	Stakeholders    []string           `json:"stakeholders,omitempty"`
}

// ProspectToMissionText converts investigation context into mission-like prose
// suitable for RunPipeline. Synthesizes one paragraph per investigated service,
// weighted by investigation scores.
func ProspectToMissionText(ctx *ProspectContext) string {
	if ctx == nil {
		return ""
	}

	var b strings.Builder

	// Lead header
	b.WriteString(fmt.Sprintf("Investigation of %s (%s).\n", ctx.EntityName, ctx.VulnerabilityID))
	if ctx.Summary != "" {
		b.WriteString(ctx.Summary)
		b.WriteString("\n\n")
	}

	// Sort services by score descending for consistent output
	type svcScore struct {
		service string
		score   float64
	}
	var services []svcScore
	for svc, score := range ctx.ServiceScores {
		services = append(services, svcScore{svc, score})
	}
	sort.Slice(services, func(i, j int) bool {
		return services[i].score > services[j].score
	})

	// Per-service findings as pseudo-use-case text
	for _, ss := range services {
		findings := ctx.Findings[ss.service]
		if findings == "" {
			continue
		}
		// Frame findings as service actions — this helps the triple extractor
		// pick up (service, action, object) patterns naturally
		b.WriteString(fmt.Sprintf("The %s service analyzes %s. ", ss.service, ctx.EntityName))
		b.WriteString(fmt.Sprintf("Findings (score %.0f/100): %s\n", ss.score, findings))
		b.WriteString("\n")
	}

	// Requirements as action items
	if len(ctx.Requirements) > 0 {
		b.WriteString("Implementation requirements:\n")
		for _, r := range ctx.Requirements {
			b.WriteString(fmt.Sprintf("- %s\n", r))
		}
		b.WriteString("\n")
	}

	// Constraints (from interview or structured input)
	if len(ctx.Constraints) > 0 {
		b.WriteString("Constraints and sub-problems:\n")
		for _, c := range ctx.Constraints {
			b.WriteString(fmt.Sprintf("- %s\n", c))
		}
		b.WriteString("\n")
	}

	// Edge cases (from interview or structured input)
	if len(ctx.EdgeCases) > 0 {
		b.WriteString("Edge cases and failure scenarios:\n")
		for _, e := range ctx.EdgeCases {
			b.WriteString(fmt.Sprintf("- %s\n", e))
		}
		b.WriteString("\n")
	}

	// Stakeholders and integrations (from interview or structured input)
	if len(ctx.Stakeholders) > 0 {
		b.WriteString("Stakeholders and existing integrations:\n")
		for _, s := range ctx.Stakeholders {
			b.WriteString(fmt.Sprintf("- %s\n", s))
		}
		b.WriteString("\n")
	}

	return b.String()
}

// ProspectToPlanConfig builds a PlanConfig with parameters derived from
// investigation context. Higher investigation scores → higher confidence
// annotations in the description, which the triple extractor picks up.
func ProspectToPlanConfig(ctx *ProspectContext, schema string) PlanConfig {
	cfg := DefaultPlanConfig()
	cfg.Name = fmt.Sprintf("prospect_%s_%s", ctx.EntityName, ctx.VulnerabilityID)
	cfg.Description = fmt.Sprintf("Lagrangian plan for investigation of %s (%s)",
		ctx.EntityName, ctx.VulnerabilityID)

	// Use Tucker for coordinate discovery — investigation services become latent coordinates
	cfg.DiscoveryMode = ModeAuto

	// Scale solver parameters based on investigation complexity
	numServices := len(ctx.ServiceScores)
	if numServices > 0 {
		// More services → more coordinates, need wider time horizon
		cfg.T = math.Max(2.0, float64(numServices)*0.5)
		cfg.NumPhases = min(numServices, 8)
	}

	// Enable basis discovery for richer coordinate decomposition
	cfg.BasisDiscovery = DefaultBasisDiscoveryConfig()
	cfg.BasisDiscovery.Enabled = true

	return cfg
}

// FilterRequirementsByInvestigation re-scores and filters a RequirementsDoc
// based on investigation service scores. Items whose provenance traces through
// high-scoring services are boosted; items from low/zero-scoring services are
// demoted or removed. This produces investigation-specific output from the
// same mission.js tensor decomposition.
func FilterRequirementsByInvestigation(doc *RequirementsDoc, ctx *ProspectContext) *RequirementsDoc {
	if doc == nil || ctx == nil || len(ctx.ServiceScores) == 0 {
		return doc
	}

	// Normalize service scores to [0,1]
	maxScore := 0.0
	for _, s := range ctx.ServiceScores {
		if s > maxScore {
			maxScore = s
		}
	}
	if maxScore == 0 {
		return doc
	}
	normScores := make(map[string]float64, len(ctx.ServiceScores))
	for svc, s := range ctx.ServiceScores {
		normScores[strings.ToLower(svc)] = s / maxScore
	}

	// Build a service relevance lookup for matching against provenance chains
	serviceRelevance := func(text string) float64 {
		lower := strings.ToLower(text)
		best := 0.0
		for svc, score := range normScores {
			if strings.Contains(lower, svc) && score > best {
				best = score
			}
		}
		return best
	}

	// Findings keywords: extract distinctive words from investigation findings
	findingsKeywords := make(map[string]float64)
	for svc, findings := range ctx.Findings {
		if findings == "" {
			continue
		}
		score := normScores[strings.ToLower(svc)]
		for _, word := range tokenize(findings) {
			if len(word) > 3 { // skip short words
				if score > findingsKeywords[word] {
					findingsKeywords[word] = score
				}
			}
		}
	}

	// Re-score each coordinate's items
	var filteredCoords []CoordinateRequirement
	totalItems := 0

	for _, coord := range doc.Coordinates {
		var scoredItems []RequirementItem
		for _, item := range coord.Items {
			// Base relevance: check provenance chain for service mentions
			relevance := 0.0
			if item.Provenance.TripleRef != nil {
				relevance = math.Max(relevance, serviceRelevance(item.Provenance.TripleRef.Service))
				relevance = math.Max(relevance, serviceRelevance(item.Provenance.TripleRef.Object))
			}
			if item.Provenance.CoordinateRef != nil {
				relevance = math.Max(relevance, serviceRelevance(item.Provenance.CoordinateRef.Name))
			}
			relevance = math.Max(relevance, serviceRelevance(item.Title))
			relevance = math.Max(relevance, serviceRelevance(item.Description))

			// Boost from findings keyword overlap
			titleLower := strings.ToLower(item.Title + " " + item.Description)
			keywordBoost := 0.0
			matchCount := 0
			for kw, kwScore := range findingsKeywords {
				if strings.Contains(titleLower, kw) {
					keywordBoost += kwScore
					matchCount++
				}
			}
			if matchCount > 0 {
				keywordBoost = keywordBoost / float64(matchCount) // average match score
				relevance = math.Max(relevance, keywordBoost*0.5) // blend in keyword signal
			}

			// Keep items with relevance > 0.1, or all tier-0 primitives (always needed)
			if relevance > 0.1 || item.Tier <= 0 {
				// Adjust score: blend original score with investigation relevance
				item.Score = item.Score * (0.5 + 0.5*relevance)
				scoredItems = append(scoredItems, item)
			}
		}

		// Re-sort items by adjusted score
		sort.Slice(scoredItems, func(i, j int) bool {
			if scoredItems[i].Tier != scoredItems[j].Tier {
				return scoredItems[i].Tier < scoredItems[j].Tier
			}
			return scoredItems[i].Score > scoredItems[j].Score
		})

		if len(scoredItems) > 0 {
			coord.Items = scoredItems
			coord.Tools = filterToolsByItems(coord.Tools, scoredItems)
			filteredCoords = append(filteredCoords, coord)
			totalItems += len(scoredItems)
		}
	}

	result := *doc
	result.Coordinates = filteredCoords
	result.Provenance.RequirementCount = totalItems
	result.Provenance.CoordinateCount = len(filteredCoords)
	return &result
}

// filterToolsByItems keeps only tools that are referenced by the surviving items.
func filterToolsByItems(tools []ToolSpec, items []RequirementItem) []ToolSpec {
	// Collect all tool names referenced by items (via DependsOn and Title)
	referenced := make(map[string]bool)
	for _, item := range items {
		referenced[strings.ToLower(item.Title)] = true
		for _, dep := range item.DependsOn {
			referenced[strings.ToLower(dep)] = true
		}
	}

	var kept []ToolSpec
	for _, t := range tools {
		if referenced[strings.ToLower(t.Name)] {
			kept = append(kept, t)
		}
	}
	// If nothing matched (name format mismatch), keep all tools
	if len(kept) == 0 {
		return tools
	}
	return kept
}

// ProspectPlanQuality captures quality metrics for a generated plan.
type ProspectPlanQuality struct {
	CongruenceScore        float64 `json:"congruence_score"`
	CoordinateCoverage     float64 `json:"coordinate_coverage"`
	RequirementSpecificity float64 `json:"requirement_specificity"`
	MatchQuality           float64 `json:"match_quality"`
}

// ComputePlanQuality evaluates plan quality from a generated RequirementsDoc.
func ComputePlanQuality(doc *RequirementsDoc, ctx *ProspectContext, matchScore float64) ProspectPlanQuality {
	q := ProspectPlanQuality{
		MatchQuality: matchScore,
	}

	if doc == nil {
		return q
	}

	// Coordinate coverage: what fraction of investigated services map to coordinates
	if len(ctx.ServiceScores) > 0 && len(doc.Coordinates) > 0 {
		mapped := 0
		for _, coord := range doc.Coordinates {
			coordName := strings.ToLower(coord.Name)
			for svc := range ctx.ServiceScores {
				if strings.Contains(coordName, strings.ToLower(svc)) {
					mapped++
					break
				}
			}
		}
		q.CoordinateCoverage = float64(mapped) / float64(len(ctx.ServiceScores))
	}

	// Requirement specificity: avg description length (proxy for detail)
	totalLen := 0
	totalItems := 0
	for _, coord := range doc.Coordinates {
		for _, item := range coord.Items {
			totalLen += len(item.Description)
			totalItems++
		}
	}
	if totalItems > 0 {
		avgLen := float64(totalLen) / float64(totalItems)
		// Normalize: 0 chars = 0.0, 200+ chars = 1.0
		q.RequirementSpecificity = math.Min(avgLen/200.0, 1.0)
	}

	// Congruence from provenance signal fidelity
	q.CongruenceScore = doc.Provenance.SignalFidelity

	return q
}

// ProspectContextFromText synthesizes a ProspectContext from freeform problem/solution
// text by TF-IDF matching against mission.js use cases. This enables the planner
// pipeline to run without an API-backed investigation (e.g. during live client meetings).
func ProspectContextFromText(entity, problem, solution string, services []MissionService, lens string) *ProspectContext {
	ctx := &ProspectContext{
		EntityName:    entity,
		Summary:       problem + " " + solution,
		ServiceScores: make(map[string]float64),
		Findings:      make(map[string]string),
	}

	// Score text against mission.js use cases via TF-IDF
	corpus := BuildCorpus(services, lens)
	combinedText := problem + " " + solution
	matches := MatchTextToUseCases(combinedText, corpus, 10, 0.05)
	ctx.ServiceScores = MatchLeadToServices(matches)

	// Map matched use case text as findings per service
	for _, m := range matches {
		existing := ctx.Findings[m.Service]
		if existing != "" {
			existing += "; "
		}
		ctx.Findings[m.Service] = existing + m.UseCaseTitle + " (" + strings.Join(m.MatchedTerms, ", ") + ")"
	}

	// Problem and solution become requirements
	ctx.Requirements = []string{
		"[Problem] " + problem,
		"[Solution] " + solution,
	}

	return ctx
}
