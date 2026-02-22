package planner

import (
	"math"
	"sort"
	"strings"
)

// ============================================================================
// Congruence Evaluator — Q-Learning Feedback Loop for Pipeline Self-Correction
//
// Measures 7 metrics comparing pipeline output against an "ideal" spec,
// maps each gap to tunable parameters, and iteratively corrects the pipeline
// until convergence. State = parameter vector, action = corrections, reward = score.
// ============================================================================

// CongruenceConfig controls the correction loop behavior.
type CongruenceConfig struct {
	MaxIterations int     // maximum correction iterations (default: 5)
	CorrectionRate float64 // fraction toward suggested per iteration (default: 0.30)
	MinImprovement float64 // stagnation detector (default: 0.01)

	// Per-metric targets — score must reach these for convergence
	ScoreVarianceTarget          float64 // default: 0.05
	CoordinateCoverageTarget     float64 // default: 1.0
	DependencyCompletenessTarget float64 // default: 0.90
	MVPPathDiversityTarget       float64 // default: 0.30
	PhaseDifferentiationTarget   float64 // default: 0.01
	ItemSpecificityTarget        float64 // default: 0.50
	TensorPopulationTarget       float64 // default: 1.0
}

// DefaultCongruenceConfig returns sensible defaults.
func DefaultCongruenceConfig() CongruenceConfig {
	return CongruenceConfig{
		MaxIterations:                5,
		CorrectionRate:               0.30,
		MinImprovement:               0.01,
		ScoreVarianceTarget:          0.05,
		CoordinateCoverageTarget:     1.0,
		DependencyCompletenessTarget: 0.90,
		MVPPathDiversityTarget:       0.30,
		PhaseDifferentiationTarget:   0.01,
		ItemSpecificityTarget:        0.50,
		TensorPopulationTarget:       1.0,
	}
}

// ParameterCorrection is a suggested change to a pipeline parameter.
type ParameterCorrection struct {
	Parameter string  `json:"parameter"`  // dotted path: "enrichment.enabled", "graph.requires_cap"
	Stage     string  `json:"stage"`      // "extraction"|"tensor"|"tucker"|"registry"|"graph"|"requirements"
	Current   float64 `json:"current"`
	Suggested float64 `json:"suggested"`
	Rationale string  `json:"rationale"`
	Priority  int     `json:"priority"`   // 0=highest (applied first)
}

// CongruenceMetric is the score for one dimension of pipeline quality.
type CongruenceMetric struct {
	Name        string                `json:"name"`
	Score       float64               `json:"score"`       // [0,1]
	Target      float64               `json:"target"`
	Gap         float64               `json:"gap"`         // max(0, target-score)
	Weight      float64               `json:"weight"`
	Corrections []ParameterCorrection `json:"corrections,omitempty"`
}

// CongruenceReport is the full evaluation result.
type CongruenceReport struct {
	Metrics     []CongruenceMetric    `json:"metrics"`
	Overall     float64               `json:"overall"`
	Converged   bool                  `json:"converged"`
	Iteration   int                   `json:"iteration"`
	Corrections []ParameterCorrection `json:"corrections,omitempty"` // flattened, deduped, priority-sorted
	History     []float64             `json:"history"`               // overall score per iteration
}

// Metric weights (sum to 1.0)
const (
	wScoreVariance    = 0.20
	wCoordCoverage    = 0.15
	wDepCompleteness  = 0.15
	wMVPDiversity     = 0.10
	wPhaseDiff        = 0.10
	wItemSpecificity  = 0.20
	wTensorPopulation = 0.10
)

// EvaluateCongruence scores a RequirementsDoc against the 7 metrics.
func EvaluateCongruence(
	doc *RequirementsDoc,
	graphs map[string]*FeatureGraph,
	coordFeatures map[string]*CoordinateFeatures,
	config PlanConfig,
	schema AggregationSchema,
	cc CongruenceConfig,
) *CongruenceReport {
	if doc == nil {
		return &CongruenceReport{}
	}

	metrics := []CongruenceMetric{
		metricScoreVariance(doc, coordFeatures, config, cc),
		metricCoordinateCoverage(doc, config, schema, cc),
		metricDependencyCompleteness(doc, cc),
		metricMVPPathDiversity(doc, cc),
		metricPhaseDifferentiation(doc, cc),
		metricItemSpecificity(doc, config, cc),
		metricTensorPopulation(doc, cc),
	}

	// Weighted overall
	overall := 0.0
	for _, m := range metrics {
		overall += m.Score * m.Weight
	}

	// Flatten and deduplicate corrections
	corrections := flattenCorrections(metrics)

	// Converged if all gaps ≤ 0
	converged := true
	for _, m := range metrics {
		if m.Gap > 0 {
			converged = false
			break
		}
	}

	return &CongruenceReport{
		Metrics:     metrics,
		Overall:     round4(overall),
		Converged:   converged,
		Corrections: corrections,
	}
}

// ApplyCongruenceCorrections adjusts config and schema toward suggested values.
func ApplyCongruenceCorrections(config *PlanConfig, schema *AggregationSchema, corrections []ParameterCorrection, rate float64) {
	if rate <= 0 {
		rate = 0.30
	}

	// Sort by priority (lowest first = highest priority)
	sorted := make([]ParameterCorrection, len(corrections))
	copy(sorted, corrections)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Priority < sorted[j].Priority
	})

	for _, c := range sorted {
		switch c.Parameter {
		// P0: binary flips
		case "enrichment.enabled":
			if c.Suggested == 1.0 {
				config.Enrichment.Enabled = true
				if config.Enrichment.TFIDFAlpha == 0 {
					config.Enrichment = DefaultEnrichmentConfig()
					config.Enrichment.Enabled = true
				}
				// Also enable structured extraction when enrichment is enabled
				if !config.StructuredExtraction.Enabled {
					config.StructuredExtraction = DefaultStructuredExtractionConfig()
					config.StructuredExtraction.Enabled = true
				}
			}
		case "merge_empty_coords":
			if c.Suggested == 1.0 {
				config.MergeEmptyCoords = true
			}

		// P1: tensor/registry
		case "enrichment.tfidf_alpha":
			config.Enrichment.TFIDFAlpha = graduated(config.Enrichment.TFIDFAlpha, c.Suggested, rate, 0.1, 0.6)
		case "schema.graph.prune_threshold":
			if schema != nil {
				lc := schema.Levels[LevelGraph]
				lc.PruneThreshold = graduated(lc.PruneThreshold, c.Suggested, rate, 0.1, 1.0)
				schema.Levels[LevelGraph] = lc
			}
		case "schema.graph.weight_floor":
			if schema != nil {
				lc := schema.Levels[LevelGraph]
				lc.WeightFloor = graduated(lc.WeightFloor, c.Suggested, rate, 0.0, 1.0)
				schema.Levels[LevelGraph] = lc
			}
		case "graph.requires_cap":
			config.GraphRequiresCap = int(graduated(float64(config.GraphRequiresCap), c.Suggested, rate, 1, 20))

		// P2: scoring/edges
		case "registry.action_bonus_mult":
			config.ActionBonusMult = graduated(config.ActionBonusMult, c.Suggested, rate, 0.0, 1.0)
		case "graph.enables_score_floor":
			config.GraphEnablesScoreFloor = graduated(config.GraphEnablesScoreFloor, c.Suggested, rate, 0.0, 1.0)
		case "tucker.mass_sv_multiplier":
			config.MassSVMultiplier = graduated(config.MassSVMultiplier, c.Suggested, rate, 0.5, 10.0)
		case "tucker.damping_entropy_multiplier":
			config.DampingEntropyMultiplier = graduated(config.DampingEntropyMultiplier, c.Suggested, rate, 0.5, 10.0)

		// P3: mass/damping modulation
		case "graph.mass_depth_factor":
			config.GraphMassDepthFactor = graduated(config.GraphMassDepthFactor, c.Suggested, rate, 0.0, 2.0)
		case "graph.damping_density_factor":
			config.GraphDampingDensityFactor = graduated(config.GraphDampingDensityFactor, c.Suggested, rate, 0.0, 2.0)
		}
	}
}

// RunCongruenceLoop runs the pipeline iteratively, correcting parameters until
// the congruence score converges or max iterations are reached.
func RunCongruenceLoop(
	services []MissionService,
	lens string,
	config PlanConfig,
	schema AggregationSchema,
	cc CongruenceConfig,
) (*RequirementsDoc, *CongruenceReport, PlanConfig, error) {
	var lastReport *CongruenceReport
	var lastDoc *RequirementsDoc
	history := make([]float64, 0, cc.MaxIterations+1)
	stagnationCount := 0

	for i := 0; i <= cc.MaxIterations; i++ {
		result := RunMissionPipeline(services, lens, config)
		doc := BuildRequirementsDoc(result, schema)

		report := EvaluateCongruence(doc, result.FeatureGraphs, result.CoordinateFeatures, config, schema, cc)
		report.Iteration = i
		history = append(history, report.Overall)
		report.History = history

		lastReport = report
		lastDoc = doc

		if report.Converged {
			return lastDoc, lastReport, config, nil
		}

		// Stagnation detection
		if i > 0 && len(history) >= 2 {
			delta := history[len(history)-1] - history[len(history)-2]
			if delta < cc.MinImprovement {
				stagnationCount++
			} else {
				stagnationCount = 0
			}
			if stagnationCount >= 2 {
				return lastDoc, lastReport, config, nil
			}
		}

		// Apply corrections for next iteration
		if len(report.Corrections) > 0 {
			ApplyCongruenceCorrections(&config, &schema, report.Corrections, cc.CorrectionRate)
		}
	}

	return lastDoc, lastReport, config, nil
}

// ---- Internal metric functions ----

func metricScoreVariance(doc *RequirementsDoc, coordFeatures map[string]*CoordinateFeatures, config PlanConfig, cc CongruenceConfig) CongruenceMetric {
	target := cc.ScoreVarianceTarget
	m := CongruenceMetric{
		Name:   "score_variance",
		Target: target,
		Weight: wScoreVariance,
	}

	if len(doc.Coordinates) == 0 {
		m.Gap = target
		return m
	}

	// Compute mean variance of scores across coordinates
	variances := make([]float64, 0, len(doc.Coordinates))
	for _, cr := range doc.Coordinates {
		if len(cr.Items) < 2 {
			variances = append(variances, 0)
			continue
		}
		scores := make([]float64, len(cr.Items))
		for i, item := range cr.Items {
			scores[i] = item.Score
		}
		variances = append(variances, variance(scores))
	}

	avgVar := mean(variances)
	// Normalize: map avgVar to [0,1] — 0.05 variance is considered "good"
	m.Score = clamp(avgVar/target, 0.0, 1.0)
	m.Gap = math.Max(0, target-avgVar)

	if m.Score < 1.0 {
		if !config.Enrichment.Enabled {
			m.Corrections = append(m.Corrections, ParameterCorrection{
				Parameter: "enrichment.enabled",
				Stage:     "tensor",
				Current:   0,
				Suggested: 1.0,
				Rationale: "Enrichment increases tensor density → non-zero service weights → score variance",
				Priority:  0,
			})
		}
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "registry.action_bonus_mult",
			Stage:     "registry",
			Current:   config.ActionBonusMult,
			Suggested: 0.5,
			Rationale: "Higher action bonus multiplier differentiates scores by action loading",
			Priority:  2,
		})
	}

	return m
}

func metricCoordinateCoverage(doc *RequirementsDoc, config PlanConfig, schema AggregationSchema, cc CongruenceConfig) CongruenceMetric {
	target := cc.CoordinateCoverageTarget
	m := CongruenceMetric{
		Name:   "coordinate_coverage",
		Target: target,
		Weight: wCoordCoverage,
	}

	if len(doc.Coordinates) == 0 {
		m.Gap = target
		return m
	}

	// Coverage = fraction of coordinates with at least 1 item
	covered := 0
	for _, cr := range doc.Coordinates {
		if len(cr.Items) > 0 {
			covered++
		}
	}
	m.Score = float64(covered) / float64(len(doc.Coordinates))
	m.Gap = math.Max(0, target-m.Score)

	if m.Score < 1.0 {
		if !config.MergeEmptyCoords {
			m.Corrections = append(m.Corrections, ParameterCorrection{
				Parameter: "merge_empty_coords",
				Stage:     "coordinate",
				Current:   0,
				Suggested: 1.0,
				Rationale: "Merge empty coordinates into neighbors with highest cross-loading",
				Priority:  0,
			})
		}
		graphCfg := schema.Levels[LevelGraph]
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "schema.graph.prune_threshold",
			Stage:     "graph",
			Current:   graphCfg.PruneThreshold,
			Suggested: math.Min(graphCfg.PruneThreshold+0.05, 1.0),
			Rationale: "Loosen graph pruning to retain more features per coordinate",
			Priority:  1,
		})
	}

	return m
}

func metricDependencyCompleteness(doc *RequirementsDoc, cc CongruenceConfig) CongruenceMetric {
	target := cc.DependencyCompletenessTarget
	m := CongruenceMetric{
		Name:   "dependency_completeness",
		Target: target,
		Weight: wDepCompleteness,
	}

	// Build index of all item IDs across all coordinates
	allIDs := make(map[string]bool)
	totalDeps := 0
	resolvedDeps := 0
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			allIDs[item.ID] = true
		}
	}

	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			for _, dep := range item.DependsOn {
				totalDeps++
				if allIDs[dep] {
					resolvedDeps++
				}
			}
		}
	}

	if totalDeps == 0 {
		m.Score = 1.0
	} else {
		m.Score = float64(resolvedDeps) / float64(totalDeps)
	}
	m.Gap = math.Max(0, target-m.Score)

	if m.Score < target {
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "graph.requires_cap",
			Stage:     "graph",
			Current:   3,
			Suggested: 7,
			Rationale: "More requires edges capture more dependency chains within coordinate",
			Priority:  1,
		})
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "allow_shared_prereqs",
			Stage:     "requirements",
			Current:   0,
			Suggested: 1.0,
			Rationale: "Allow cross-coordinate dependency references to resolve dangling deps",
			Priority:  2,
		})
	}

	return m
}

func metricMVPPathDiversity(doc *RequirementsDoc, cc CongruenceConfig) CongruenceMetric {
	target := cc.MVPPathDiversityTarget
	m := CongruenceMetric{
		Name:   "mvp_path_diversity",
		Target: target,
		Weight: wMVPDiversity,
	}

	// Collect all MVP paths
	var paths [][]string
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			if len(item.MVPPath) > 0 {
				paths = append(paths, item.MVPPath)
			}
		}
	}

	if len(paths) < 2 {
		m.Score = 1.0 // Not enough paths to compare — vacuously diverse
		return m
	}

	// Average pairwise Jaccard distance
	totalDist := 0.0
	pairs := 0
	for i := 0; i < len(paths); i++ {
		for j := i + 1; j < len(paths); j++ {
			totalDist += jaccardDistance(paths[i], paths[j])
			pairs++
		}
	}

	if pairs == 0 {
		m.Score = 1.0
		return m
	}

	avgDist := totalDist / float64(pairs)
	m.Score = clamp(avgDist/target, 0.0, 1.0)
	m.Gap = math.Max(0, target-avgDist)

	if m.Score < 1.0 {
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "graph.requires_cap",
			Stage:     "graph",
			Current:   3,
			Suggested: 7,
			Rationale: "More requires edges per parent diversify the subgraph topology",
			Priority:  1,
		})
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "graph.enables_score_floor",
			Stage:     "graph",
			Current:   0.3,
			Suggested: 0.15,
			Rationale: "Lower enables threshold adds more cross-service edges",
			Priority:  2,
		})
	}

	return m
}

func metricPhaseDifferentiation(doc *RequirementsDoc, cc CongruenceConfig) CongruenceMetric {
	target := cc.PhaseDifferentiationTarget
	m := CongruenceMetric{
		Name:   "phase_differentiation",
		Target: target,
		Weight: wPhaseDiff,
	}

	if len(doc.Phases) < 2 {
		m.Score = 1.0 // No phases to differentiate
		return m
	}

	// Collect per-coordinate deltas across phases
	coordDeltas := make(map[string][]float64)
	for _, phase := range doc.Phases {
		for _, pc := range phase.Coordinates {
			coordDeltas[pc.Name] = append(coordDeltas[pc.Name], pc.Delta)
		}
	}

	if len(coordDeltas) == 0 {
		m.Score = 1.0
		return m
	}

	// Measure variance of deltas within each coordinate
	variances := make([]float64, 0, len(coordDeltas))
	for _, deltas := range coordDeltas {
		if len(deltas) < 2 {
			continue
		}
		variances = append(variances, variance(deltas))
	}

	if len(variances) == 0 {
		m.Score = 1.0
		return m
	}

	avgVar := mean(variances)
	m.Score = clamp(avgVar/target, 0.0, 1.0)
	m.Gap = math.Max(0, target-avgVar)

	if m.Score < 1.0 {
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "tucker.mass_sv_multiplier",
			Stage:     "tucker",
			Current:   2.0,
			Suggested: 3.5,
			Rationale: "Wider mass spread differentiates coordinate dynamics",
			Priority:  2,
		})
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "tucker.damping_entropy_multiplier",
			Stage:     "tucker",
			Current:   3.0,
			Suggested: 5.0,
			Rationale: "Wider damping spread differentiates phase trajectories",
			Priority:  2,
		})
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "graph.mass_depth_factor",
			Stage:     "graph",
			Current:   0.3,
			Suggested: 0.6,
			Rationale: "Stronger depth→mass coupling differentiates deep vs shallow coordinates",
			Priority:  3,
		})
	}

	return m
}

func metricItemSpecificity(doc *RequirementsDoc, config PlanConfig, cc CongruenceConfig) CongruenceMetric {
	target := cc.ItemSpecificityTarget
	m := CongruenceMetric{
		Name:   "item_specificity",
		Target: target,
		Weight: wItemSpecificity,
	}

	totalItems := 0
	concreteItems := 0

	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			totalItems++
			if isConcreteItem(item) {
				concreteItems++
			}
		}
	}

	if totalItems == 0 {
		m.Gap = target
		return m
	}

	m.Score = float64(concreteItems) / float64(totalItems)
	m.Gap = math.Max(0, target-m.Score)

	if m.Score < target && !config.Enrichment.Enabled {
		m.Corrections = append(m.Corrections, ParameterCorrection{
			Parameter: "enrichment.enabled",
			Stage:     "tensor",
			Current:   0,
			Suggested: 1.0,
			Rationale: "Enrichment produces richer triples → more specific feature descriptions",
			Priority:  0,
		})
	}

	return m
}

func metricTensorPopulation(doc *RequirementsDoc, cc CongruenceConfig) CongruenceMetric {
	target := cc.TensorPopulationTarget
	m := CongruenceMetric{
		Name:   "tensor_population",
		Target: target,
		Weight: wTensorPopulation,
	}

	dims := doc.Metadata.TensorDimensions
	if dims[0] > 0 && dims[1] > 0 && dims[2] > 0 && doc.Provenance.TensorNonzeros > 0 {
		m.Score = 1.0
	} else {
		m.Score = 0.0
		m.Gap = target
	}

	return m
}

// ---- Helpers ----

// isConcreteItem checks if a requirement item has specific/actionable content
// (not hollow "object" params or generic descriptions).
func isConcreteItem(item RequirementItem) bool {
	title := strings.ToLower(item.Title)

	// CLI items with --flags are concrete
	if item.AssetType == string(AssetCLICommand) && strings.Contains(title, "--") {
		return true
	}

	// API items with specific path params are concrete
	if item.AssetType == string(AssetAPIEndpoint) {
		// Check if description has more than generic "request_body (object)"
		desc := strings.ToLower(item.Description)
		if strings.Contains(desc, "request_body") && !strings.Contains(desc, "field") {
			return false // hollow
		}
		if strings.Contains(title, "/") { // has path segments
			return true
		}
	}

	// Items with dependencies are at least structurally concrete
	if len(item.DependsOn) > 0 {
		return true
	}

	// Items with MVP paths are concrete
	if len(item.MVPPath) > 0 {
		return true
	}

	// Items with non-empty description beyond the title
	if len(item.Description) > len(item.Title)+10 {
		return true
	}

	return false
}

func jaccardDistance(a, b []string) float64 {
	setA := make(map[string]bool, len(a))
	for _, s := range a {
		setA[s] = true
	}
	setB := make(map[string]bool, len(b))
	for _, s := range b {
		setB[s] = true
	}

	intersection := 0
	for k := range setA {
		if setB[k] {
			intersection++
		}
	}

	union := len(setA) + len(setB) - intersection
	if union == 0 {
		return 0
	}
	return 1.0 - float64(intersection)/float64(union)
}

func variance(xs []float64) float64 {
	if len(xs) < 2 {
		return 0
	}
	m := mean(xs)
	sum := 0.0
	for _, x := range xs {
		d := x - m
		sum += d * d
	}
	return sum / float64(len(xs))
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func graduated(current, target, rate, lo, hi float64) float64 {
	next := current + rate*(target-current)
	return round4(clamp(next, lo, hi))
}

func flattenCorrections(metrics []CongruenceMetric) []ParameterCorrection {
	seen := make(map[string]bool)
	var result []ParameterCorrection
	for _, m := range metrics {
		for _, c := range m.Corrections {
			if !seen[c.Parameter] {
				seen[c.Parameter] = true
				result = append(result, c)
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Priority != result[j].Priority {
			return result[i].Priority < result[j].Priority
		}
		return result[i].Parameter < result[j].Parameter
	})
	return result
}
