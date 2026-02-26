package planner

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
)

// ---- Asset types ----

// AssetType classifies a concrete buildable asset in the feature registry.
type AssetType string

const (
	AssetCLICommand   AssetType = "cli_command"
	AssetAPIEndpoint  AssetType = "api_endpoint"
	AssetWebhookEvent AssetType = "webhook_event"
	AssetFeature      AssetType = "feature"
	AssetStep         AssetType = "step"
	AssetCloudDeploy  AssetType = "cloud_deploy"
	AssetUseCase      AssetType = "use_case"
)

// assetTypeOrder defines the rendering order for report sections.
var assetTypeOrder = []AssetType{
	AssetCLICommand,
	AssetAPIEndpoint,
	AssetWebhookEvent,
	AssetFeature,
	AssetStep,
	AssetCloudDeploy,
	AssetUseCase,
}

// assetTypeSectionName maps asset types to section headers in the report.
var assetTypeSectionName = map[AssetType]string{
	AssetCLICommand:   "CLI Commands",
	AssetAPIEndpoint:  "API Endpoints",
	AssetWebhookEvent: "Webhook Registrations",
	AssetFeature:      "Features to Build",
	AssetStep:         "Implementation Steps",
	AssetCloudDeploy:  "Deployment",
	AssetUseCase:      "Acceptance Criteria",
}

// ---- Types ----

// FeatureTuple is one entry in the feature registry — a concrete buildable asset.
type FeatureTuple struct {
	Service    string    `json:"service"`
	AssetType  AssetType `json:"asset_type"`
	Identifier string    `json:"identifier"`
	Detail     string    `json:"detail"`
	Verb       string    `json:"verb"`
}

// ScoredFeature is a tuple scored against a specific coordinate.
type ScoredFeature struct {
	FeatureTuple
	Score         float64 `json:"score"`
	ServiceWeight float64 `json:"service_weight"`
	ActionBonus   float64 `json:"action_bonus"`
}

// FeatureRegistry is the flat dictionary of all typed feature tuples.
type FeatureRegistry struct {
	Tuples    []FeatureTuple
	ByService map[string][]int    // service → indices into Tuples
	ByType    map[AssetType][]int // asset_type → indices into Tuples
}

// CoordinateFeatures holds scored+ranked features for one coordinate.
type CoordinateFeatures struct {
	CoordinateName string
	DisplayName    string                       // domain-specific name (replaces generic action verb)
	Scored         []ScoredFeature              // sorted by score desc
	ByType         map[AssetType][]ScoredFeature // grouped + sorted
	TopUseCases    []*UseCaseMeta               // for acceptance criteria section
}

// ---- Feature Extraction ----

// BuildFeatureRegistry walks each MissionService and extracts typed feature
// tuples for the given lens. Returns a flat registry with service and type indices.
func BuildFeatureRegistry(services []MissionService, lens string) *FeatureRegistry {
	reg := &FeatureRegistry{
		ByService: make(map[string][]int),
		ByType:    make(map[AssetType][]int),
	}

	seen := make(map[string]bool) // dedup key: "asset_type|identifier"

	addTuple := func(t FeatureTuple) {
		dedupKey := string(t.AssetType) + "|" + t.Identifier
		if seen[dedupKey] {
			return
		}
		seen[dedupKey] = true

		idx := len(reg.Tuples)
		reg.Tuples = append(reg.Tuples, t)
		reg.ByService[t.Service] = append(reg.ByService[t.Service], idx)
		reg.ByType[t.AssetType] = append(reg.ByType[t.AssetType], idx)
	}

	for _, svc := range services {
		svcKey := svc.Key

		// Select lens-specific data
		var install MissionInstallPersona
		var integration MissionIntegration
		var lensData MissionLens
		var usecases []MissionUseCase

		switch lens {
		case "finance":
			install = svc.Installation.Finance
			integration = svc.Integration.Finance
			lensData = svc.Finance
			usecases = svc.UseCases.Finance
		default:
			install = svc.Installation.Tech
			integration = svc.Integration.Tech
			lensData = svc.Tech
			usecases = svc.UseCases.Tech
		}

		// Local CLI snippets → cli_command tuples
		if install.Local.Snippet != "" {
			for _, line := range splitSnippetLines(install.Local.Snippet) {
				verb, _ := parseCLISnippet(line)
				addTuple(FeatureTuple{
					Service:    svcKey,
					AssetType:  AssetCLICommand,
					Identifier: line,
					Detail:     line,
					Verb:       verb,
				})
			}
		}

		// Local features → feature tuples
		for _, f := range install.Local.Features {
			addTuple(FeatureTuple{
				Service:    svcKey,
				AssetType:  AssetFeature,
				Identifier: f,
				Detail:     f,
				Verb:       firstWord(f),
			})
		}

		// Cloud snippet → cloud_deploy tuples
		if install.Cloud.Snippet != "" {
			for _, line := range splitSnippetLines(install.Cloud.Snippet) {
				addTuple(FeatureTuple{
					Service:    svcKey,
					AssetType:  AssetCloudDeploy,
					Identifier: line,
					Detail:     line,
					Verb:       "deploy",
				})
			}
		}

		// Cloud features → feature tuples
		for _, f := range install.Cloud.Features {
			addTuple(FeatureTuple{
				Service:    svcKey,
				AssetType:  AssetFeature,
				Identifier: f,
				Detail:     f,
				Verb:       firstWord(f),
			})
		}

		// API snippet → api_endpoint tuples
		if integration.API != "" {
			verb, ident, _ := parseAPISnippetFull(integration.API)
			if ident != "" {
				addTuple(FeatureTuple{
					Service:    svcKey,
					AssetType:  AssetAPIEndpoint,
					Identifier: ident,
					Detail:     integration.API, // full curl cmd preserved for parseAPIParams
					Verb:       verb,
				})
			}
		}

		// Webhook events → webhook_event tuples
		for _, ev := range integration.WebhookEvents {
			prefix := ev
			if dotIdx := strings.IndexByte(ev, '.'); dotIdx >= 0 {
				prefix = ev[:dotIdx]
			}
			addTuple(FeatureTuple{
				Service:    svcKey,
				AssetType:  AssetWebhookEvent,
				Identifier: ev,
				Detail:     ev,
				Verb:       prefix,
			})
		}

		// Lens steps → step tuples
		for _, step := range lensData.Steps {
			addTuple(FeatureTuple{
				Service:    svcKey,
				AssetType:  AssetStep,
				Identifier: step.Title,
				Detail:     step.Desc,
				Verb:       strings.ToLower(firstWord(step.Title)),
			})
		}

		// Use cases → use_case tuples
		for _, uc := range usecases {
			verb := inferAction(uc.Solution)
			addTuple(FeatureTuple{
				Service:    svcKey,
				AssetType:  AssetUseCase,
				Identifier: uc.Title,
				Detail:     uc.Solution,
				Verb:       verb,
			})
		}
	}

	return reg
}

// ---- Scoring ----

// ScoreFeaturesForCoordinate scores every tuple in the registry against a
// discovered coordinate using service weights (primary) and action loadings (bonus).
func ScoreFeaturesForCoordinate(
	registry *FeatureRegistry,
	coord DiscoveredCoordinate,
	svcIndex map[string]int,
	actIndex map[string]int,
	config PlanConfig,
) *CoordinateFeatures {
	cf := &CoordinateFeatures{
		CoordinateName: coord.CoordinateSpec.Name,
		ByType:         make(map[AssetType][]ScoredFeature),
	}

	for _, tuple := range registry.Tuples {
		// Service alignment (primary signal)
		var svcWeight float64
		if si, ok := svcIndex[tuple.Service]; ok && si < len(coord.ServiceWeights) {
			svcWeight = coord.ServiceWeights[si]
		}

		// Action alignment (bonus)
		bonusMult := config.ActionBonusMult
		if bonusMult == 0 {
			bonusMult = 0.3
		}
		var actionBonus float64
		if ai, ok := actIndex[tuple.Verb]; ok && ai < len(coord.ActionLoadings) {
			actionBonus = math.Abs(coord.ActionLoadings[ai]) * bonusMult
		}

		score := svcWeight + actionBonus
		if score <= 0 {
			continue
		}

		sf := ScoredFeature{
			FeatureTuple:  tuple,
			Score:         round4(score),
			ServiceWeight: round4(svcWeight),
			ActionBonus:   round4(actionBonus),
		}
		cf.Scored = append(cf.Scored, sf)
	}

	// Sort by score descending
	sort.Slice(cf.Scored, func(i, j int) bool {
		return cf.Scored[i].Score > cf.Scored[j].Score
	})

	// Apply rank gradient: items at same raw score get differentiated
	// by a small rank-dependent bonus (max 10% of top score).
	if n := len(cf.Scored); n > 1 {
		maxScore := cf.Scored[0].Score
		gradient := maxScore * 0.10
		for i := range cf.Scored {
			rankBonus := gradient * (1.0 - float64(i)/float64(n))
			cf.Scored[i].Score = round4(cf.Scored[i].Score + rankBonus)
		}
	}

	// Group by type
	for _, sf := range cf.Scored {
		cf.ByType[sf.AssetType] = append(cf.ByType[sf.AssetType], sf)
	}

	return cf
}

// ---- Cross-Coordinate Exclusive Assignment ----

// AssignFeaturesExclusively assigns each tuple to the single coordinate where
// it scores highest. Tuples that tie go to the coordinate with the fewest
// assignments (load balance). After assignment, each CoordinateFeatures.Scored
// only contains its exclusive tuples.
func AssignFeaturesExclusively(coordFeatures map[string]*CoordinateFeatures) {
	if len(coordFeatures) <= 1 {
		return
	}

	// Build tupleKey → []{ coordKey, ScoredFeature } map
	type candidate struct {
		coordKey string
		sf       ScoredFeature
	}
	tupleMap := make(map[string][]candidate)
	for coordKey, cf := range coordFeatures {
		for _, sf := range cf.Scored {
			key := string(sf.AssetType) + "|" + sf.Identifier
			tupleMap[key] = append(tupleMap[key], candidate{coordKey, sf})
		}
	}

	// For each tuple appearing in >1 coord, pick the best coord
	assigned := make(map[string]string) // tupleKey → coordKey
	coordCounts := make(map[string]int) // coordKey → number of assigned tuples

	// First pass: count initial assignments (unique tuples)
	for tupleKey, candidates := range tupleMap {
		if len(candidates) == 1 {
			assigned[tupleKey] = candidates[0].coordKey
			coordCounts[candidates[0].coordKey]++
		}
	}

	// Second pass: resolve shared tuples
	for tupleKey, candidates := range tupleMap {
		if len(candidates) <= 1 {
			continue
		}

		// Find the candidate with the highest score
		bestIdx := 0
		for i := 1; i < len(candidates); i++ {
			if candidates[i].sf.Score > candidates[bestIdx].sf.Score {
				bestIdx = i
			} else if candidates[i].sf.Score == candidates[bestIdx].sf.Score {
				// Tie: pick the coord with fewer total assigned tuples
				if coordCounts[candidates[i].coordKey] < coordCounts[candidates[bestIdx].coordKey] {
					bestIdx = i
				}
			}
		}
		assigned[tupleKey] = candidates[bestIdx].coordKey
		coordCounts[candidates[bestIdx].coordKey]++
	}

	// Rebalancing pass: if any coord has more than maxRatio× the mean,
	// redistribute its lowest-scoring excess items to their second-best coord.
	totalAssigned := 0
	for _, c := range coordCounts {
		totalAssigned += c
	}
	meanCount := float64(totalAssigned) / float64(len(coordFeatures))
	maxRatio := 1.5
	cap := int(math.Ceil(meanCount * maxRatio))
	if cap < 3 {
		cap = 3
	}

	// Build second-best lookup for redistribution
	secondBest := make(map[string]string) // tupleKey → second-best coordKey
	for tupleKey, candidates := range tupleMap {
		if len(candidates) <= 1 {
			continue
		}
		bestKey := assigned[tupleKey]
		bestScore := -1.0
		for _, c := range candidates {
			if c.coordKey != bestKey {
				if c.sf.Score > bestScore {
					bestScore = c.sf.Score
					secondBest[tupleKey] = c.coordKey
				}
			}
		}
	}

	// Iteratively move lowest-scoring items from oversaturated coords
	for pass := 0; pass < 3; pass++ {
		moved := false
		for coordKey := range coordFeatures {
			if coordCounts[coordKey] <= cap {
				continue
			}
			// Collect tuples assigned to this coord, sorted by score ascending
			type tupleScore struct {
				key   string
				score float64
			}
			var items []tupleScore
			for tk, ck := range assigned {
				if ck == coordKey {
					// Find the score
					for _, cands := range tupleMap[tk] {
						if cands.coordKey == coordKey {
							items = append(items, tupleScore{tk, cands.sf.Score})
							break
						}
					}
				}
			}
			sort.Slice(items, func(i, j int) bool {
				return items[i].score < items[j].score
			})
			// Move lowest-scoring items until at cap
			for _, item := range items {
				if coordCounts[coordKey] <= cap {
					break
				}
				alt, ok := secondBest[item.key]
				if !ok || coordCounts[alt] >= cap {
					continue
				}
				assigned[item.key] = alt
				coordCounts[coordKey]--
				coordCounts[alt]++
				moved = true
			}
		}
		if !moved {
			break
		}
	}

	// Rebuild Scored and ByType for each coord
	for coordKey, cf := range coordFeatures {
		var kept []ScoredFeature
		for _, sf := range cf.Scored {
			key := string(sf.AssetType) + "|" + sf.Identifier
			if assigned[key] == coordKey {
				kept = append(kept, sf)
			}
		}
		cf.Scored = kept

		// Rebuild ByType
		cf.ByType = make(map[AssetType][]ScoredFeature)
		for _, sf := range cf.Scored {
			cf.ByType[sf.AssetType] = append(cf.ByType[sf.AssetType], sf)
		}
	}
}

// ---- Pruning ----

// PruneByThreshold keeps the top keepPct (0.0–1.0) of cumulative score mass.
// Always keeps at least 1 item per asset type that had any entries.
func PruneByThreshold(cf *CoordinateFeatures, keepPct float64) {
	if len(cf.Scored) == 0 || keepPct >= 1.0 {
		return
	}

	// Compute total score mass
	totalScore := 0.0
	for _, sf := range cf.Scored {
		totalScore += sf.Score
	}
	if totalScore == 0 {
		return
	}

	// Walk sorted list, accumulating until we hit the threshold
	cutoff := totalScore * keepPct
	cumulative := 0.0
	cutIdx := len(cf.Scored) // default: keep all
	for i, sf := range cf.Scored {
		cumulative += sf.Score
		if cumulative >= cutoff {
			cutIdx = i + 1
			break
		}
	}

	// Ensure at least 1 per type that was present
	typeNeeded := make(map[AssetType]bool)
	for at := range cf.ByType {
		typeNeeded[at] = true
	}
	typeSeen := make(map[AssetType]bool)
	for i := 0; i < cutIdx && i < len(cf.Scored); i++ {
		typeSeen[cf.Scored[i].AssetType] = true
	}

	// Extend cutoff to include at least 1 of each missing type
	for i := cutIdx; i < len(cf.Scored); i++ {
		at := cf.Scored[i].AssetType
		if typeNeeded[at] && !typeSeen[at] {
			// Swap this item into the cutoff region
			if i != cutIdx {
				cf.Scored[cutIdx], cf.Scored[i] = cf.Scored[i], cf.Scored[cutIdx]
			}
			cutIdx++
			typeSeen[at] = true
		}
	}

	// Trim
	cf.Scored = cf.Scored[:cutIdx]

	// Rebuild ByType
	cf.ByType = make(map[AssetType][]ScoredFeature)
	for _, sf := range cf.Scored {
		cf.ByType[sf.AssetType] = append(cf.ByType[sf.AssetType], sf)
	}
}

// ---- Coordinate Naming ----

// NameCoordinateFromFeatures replaces generic action names with domain names
// derived from top-scoring use cases.
func NameCoordinateFromFeatures(cf *CoordinateFeatures, fallback string) string {
	// Look for use_case tuples
	useCases := cf.ByType[AssetUseCase]
	if len(useCases) == 0 {
		return fallback
	}

	// Take the top-scoring use case's title
	title := useCases[0].Identifier
	words := strings.Fields(title)

	if len(words) <= 4 {
		// Short title — snake_case it directly
		return toSnakeCase(title)
	}

	// Longer title — use top_service + "_" + top_verb
	if len(cf.Scored) > 0 {
		topService := cf.Scored[0].Service
		topVerb := cf.Scored[0].Verb
		if topVerb != "" {
			return topService + "_" + topVerb
		}
		return topService
	}

	return fallback
}

// DeduplicateCoordinateNames ensures no two coordinates share the same
// DisplayName. On collision: append the coordinate's top service as suffix
// (e.g., "platform_tap_risk"). If still colliding: append _N (1-indexed).
func DeduplicateCoordinateNames(coordFeatures map[string]*CoordinateFeatures) {
	// Build displayName → []coordKey map
	nameToCoords := make(map[string][]string)
	for coordKey, cf := range coordFeatures {
		nameToCoords[cf.DisplayName] = append(nameToCoords[cf.DisplayName], coordKey)
	}

	for displayName, coordKeys := range nameToCoords {
		if len(coordKeys) <= 1 {
			continue
		}

		// Disambiguate: append top service
		for _, ck := range coordKeys {
			cf := coordFeatures[ck]
			topService := ""
			if len(cf.Scored) > 0 {
				topService = cf.Scored[0].Service
			}
			if topService != "" {
				cf.DisplayName = displayName + "_" + topService
			}
		}

		// Check if still colliding after service suffix
		nameToCoords2 := make(map[string][]string)
		for _, ck := range coordKeys {
			cf := coordFeatures[ck]
			nameToCoords2[cf.DisplayName] = append(nameToCoords2[cf.DisplayName], ck)
		}
		for _, cks := range nameToCoords2 {
			if len(cks) <= 1 {
				continue
			}
			// Still colliding — append _N
			for i, ck := range cks {
				cf := coordFeatures[ck]
				cf.DisplayName = fmt.Sprintf("%s_%d", cf.DisplayName, i+1)
			}
		}
	}
}

// ---- Parsing helpers ----

// parseCLISnippet extracts the verb and identifier from a CLI command string.
// "haiphen risk simulate --scenarios crash" → verb="simulate", identifier="haiphen risk simulate --scenarios crash"
func parseCLISnippet(s string) (verb, identifier string) {
	s = strings.TrimSpace(s)
	identifier = s

	parts := strings.Fields(s)
	// Look for pattern: haiphen <service> <verb> ...
	if len(parts) >= 3 && parts[0] == "haiphen" {
		verb = parts[2]
		return
	}
	// Fallback: second word
	if len(parts) >= 2 {
		verb = parts[1]
		return
	}
	if len(parts) >= 1 {
		verb = parts[0]
	}
	return
}

// apiMethodRe matches HTTP method + path from a curl command or plain endpoint.
var apiMethodRe = regexp.MustCompile(`(?i)(GET|POST|PUT|PATCH|DELETE)\s+(?:https?://[^/]*)?(/v\d+/\S+)`)

// parseAPISnippet extracts the verb and identifier from an API snippet.
// "curl -X POST https://api.haiphen.io/v1/risk/simulate ..." → verb="simulate", identifier="POST /v1/risk/simulate"
func parseAPISnippet(s string) (verb, identifier string) {
	m := apiMethodRe.FindStringSubmatch(s)
	if len(m) >= 3 {
		method := strings.ToUpper(m[1])
		path := m[2]
		// Remove query parameters
		if qIdx := strings.IndexByte(path, '?'); qIdx >= 0 {
			path = path[:qIdx]
		}
		identifier = method + " " + path

		// Verb: last path segment
		segments := strings.Split(strings.TrimRight(path, "/"), "/")
		if len(segments) > 0 {
			verb = segments[len(segments)-1]
		}
		return
	}
	return "", ""
}

// parseAPISnippetFull extracts verb, identifier, and curl body from an API snippet.
// The curl body is preserved so it flows through to FeatureToToolSpec → parseAPIParams.
func parseAPISnippetFull(s string) (verb, identifier, curlBody string) {
	verb, identifier = parseAPISnippet(s)
	curlBody = ParseCurlBody(s)
	return
}

// splitSnippetLines splits a multiline snippet into individual non-empty lines.
func splitSnippetLines(s string) []string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// firstWord returns the first whitespace-delimited word, lowercased.
func firstWord(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

// toSnakeCase converts a title to snake_case.
func toSnakeCase(s string) string {
	words := strings.Fields(strings.ToLower(s))
	// Remove common noise words
	var filtered []string
	for _, w := range words {
		w = strings.Trim(w, "()[]{}.,;:!?\"'")
		if w != "" {
			filtered = append(filtered, w)
		}
	}
	if len(filtered) == 0 {
		return ""
	}
	return strings.Join(filtered, "_")
}

// ---- Report formatting ----

// FormatFeatureReport renders a coordinate's scored features as transactable markdown.
func FormatFeatureReport(cf *CoordinateFeatures) string {
	var buf strings.Builder

	for _, at := range assetTypeOrder {
		items := cf.ByType[at]
		if len(items) == 0 {
			continue
		}

		sectionName := assetTypeSectionName[at]
		fmt.Fprintf(&buf, "#### %s\n\n", sectionName)

		if at == AssetUseCase {
			// Acceptance criteria: render as bold title + description text
			rendered := make(map[string]bool)
			for _, sf := range items {
				if rendered[sf.Identifier] {
					continue
				}
				rendered[sf.Identifier] = true
				fmt.Fprintf(&buf, "- **%s**: %s\n", sf.Identifier, sf.Detail)
			}
		} else {
			for _, sf := range items {
				fmt.Fprintf(&buf, "- [ ] `%s` (%s, score=%.2f)\n", sf.Identifier, sf.Service, sf.Score)
			}
		}
		fmt.Fprintf(&buf, "\n")
	}

	return buf.String()
}

// tierSectionName maps tier levels to section headers in hierarchical report.
var tierSectionName = map[int]string{
	0: "Primitives (CLI, Deploy)",
	1: "Components (API, Webhooks)",
	2: "Services (Features, Steps)",
	3: "Products (Use Cases)",
}

// tierSectionOrder defines the rendering order for hierarchical tiers.
var tierSectionOrder = []int{0, 1, 2, 3}

// FormatHierarchicalReport renders features grouped by hierarchy tier with MVP paths.
// Falls back to FormatFeatureReport if fg is nil.
func FormatHierarchicalReport(cf *CoordinateFeatures, fg *FeatureGraph) string {
	if fg == nil || fg.Store.NodeCount() == 0 {
		return FormatFeatureReport(cf)
	}

	var buf strings.Builder

	// Group scored features by tier
	byTier := make(map[int][]ScoredFeature)
	for _, sf := range cf.Scored {
		tier := tierOrder[sf.AssetType]
		byTier[tier] = append(byTier[tier], sf)
	}

	// Render per-tier sections
	for _, tier := range tierSectionOrder {
		items := byTier[tier]
		if len(items) == 0 {
			continue
		}

		sectionName := tierSectionName[tier]
		fmt.Fprintf(&buf, "#### %s\n\n", sectionName)

		if tier == 3 {
			// Products: show MVP path for each use case
			rendered := make(map[string]bool)
			for _, sf := range items {
				if rendered[sf.Identifier] {
					continue
				}
				rendered[sf.Identifier] = true
				fmt.Fprintf(&buf, "- **%s**: %s\n", sf.Identifier, sf.Detail)

				// Show MVP path if available
				key := tupleKey(&sf)
				if nodeID, ok := fg.nodeByTuple[key]; ok {
					path := fg.MVPPath(nodeID)
					if len(path) > 0 {
						fmt.Fprintf(&buf, "  - MVP path: ")
						for i, n := range path {
							if i > 0 {
								fmt.Fprintf(&buf, " → ")
							}
							fmt.Fprintf(&buf, "`%s`", n.Label)
						}
						fmt.Fprintf(&buf, "\n")
					}
				}
			}
		} else {
			for _, sf := range items {
				fmt.Fprintf(&buf, "- [ ] `%s` (%s, score=%.2f)\n", sf.Identifier, sf.Service, sf.Score)
			}
		}
		fmt.Fprintf(&buf, "\n")
	}

	// Graph summary
	metrics := fg.ComputeMetrics()
	fmt.Fprintf(&buf, "> Graph: %d nodes, %d edges, depth=%d, density=%.2f\n\n",
		metrics.NodeCount, metrics.EdgeCount, metrics.MaxDepth, metrics.Density)

	return buf.String()
}
