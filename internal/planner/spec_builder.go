package planner

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// DiscoveryMode controls how coordinates are derived.
type DiscoveryMode int

const (
	ModeService DiscoveryMode = iota // 1 coord per service (backward compatible)
	ModeTucker                       // Tucker-derived latent coordinates
	ModeAuto                         // Tucker if available, else service
)

// PlanConfig controls ProblemSpec generation.
type PlanConfig struct {
	Name           string           // Problem name
	Description    string           // Problem description
	InitialDefault float64          // Default initial coordinate value (0.0 = greenfield)
	FinalDefault   float64          // Default target coordinate value
	NumSteps       int              // Solver discretization steps
	NumPhases      int              // Number of phases to extract
	T              float64          // Total time horizon
	GoalStrength   float64          // Solver goal strength
	WallStrength   float64          // Solver wall/boundary strength
	DiscoveryMode  DiscoveryMode    // Coordinate discovery mode
	RankOverride   *[3]int          // Optional Tucker rank override [s, a, o]
	Enrichment     EnrichmentConfig // TF-IDF + embedding enrichment (default: disabled)

	// Tunable parameters (defaults match prior hardcoded values → zero behavior change)
	ActionBonusMult           float64 // registry scoring: action loading bonus (default: 0.3)
	GraphRequiresCap          int     // max requires edges per parent (default: 3)
	GraphEnablesScoreFloor    float64 // min score for enables edges (default: 0.3)
	GraphMassDepthFactor      float64 // mass modulation from graph depth (default: 0.3)
	GraphDampingDensityFactor float64 // damping modulation from graph density (default: 0.4)
	MassSVMultiplier          float64 // mass from singular value spectrum (default: 2.0)
	DampingEntropyMultiplier  float64 // damping from service entropy (default: 3.0)
	MergeEmptyCoords          bool    // merge empty coordinates into neighbors (default: true)
	AllowSharedPrereqs        bool    // render cross-coord dependencies (default: false)

	// Structured use-case-first extraction (default: disabled)
	StructuredExtraction StructuredExtractionConfig

	// Data-driven verb/object basis discovery (default: disabled)
	BasisDiscovery BasisDiscoveryConfig

	// Post-construction tensor confidence spreading (default: enabled)
	TensorSpread SpreadConfig
}

// DefaultPlanConfig returns sensible defaults.
// Enrichment and BasisDiscovery are enabled by default for best fidelity.
// Use --no-enrichment / --no-basis-discovery CLI flags to disable.
func DefaultPlanConfig() PlanConfig {
	return PlanConfig{
		Name:                      "auto-generated",
		Description:               "Coordinates extracted from use case text",
		InitialDefault:            0.0,
		FinalDefault:              0.90,
		NumSteps:                  25,
		NumPhases:                 5,
		T:                         2.0,
		GoalStrength:              8.0,
		WallStrength:              50.0,
		DiscoveryMode:             ModeAuto,
		ActionBonusMult:           0.3,
		GraphRequiresCap:          3,
		GraphEnablesScoreFloor:    0.3,
		GraphMassDepthFactor:      0.3,
		GraphDampingDensityFactor: 0.4,
		MassSVMultiplier:          2.0,
		DampingEntropyMultiplier:  3.0,
		MergeEmptyCoords:          true,
		Enrichment: EnrichmentConfig{
			Enabled:          true,
			TFIDFAlpha:       0.3,
			VerbMinSim:       0.6,
			ObjectMinSim:     0.5,
			AggregationDecay: 0.7,
		},
		BasisDiscovery: BasisDiscoveryConfig{
			Enabled:         true,
			VarianceFloor:   0.85,
			MaxVerbClusters: 12,
			MaxObjClusters:  25,
			UseTFIDFObjects: true,
		},
		TensorSpread: DefaultSpreadConfig(),
	}
}

// CoordinateSpec describes one degree of freedom.
type CoordinateSpec struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Mass        float64  `json:"mass"`
	Damping     float64  `json:"damping"`
	Initial     float64  `json:"initial"`
	Final       float64  `json:"final"`
	Input       string   `json:"input,omitempty"`
	Output      string   `json:"output,omitempty"`
	Tags        []string `json:"tags,omitempty"`
}

// DependencySpec describes a dependency between coordinates.
type DependencySpec struct {
	From      string  `json:"from"`
	To        string  `json:"to"`
	Hard      bool    `json:"hard"`
	Strength  float64 `json:"strength"`
	Rationale string  `json:"rationale"`
}

// CouplingSpec describes an energy coupling between coordinates.
type CouplingSpec struct {
	Type          string   `json:"type"`
	Coordinates   []string `json:"coordinates,omitempty"`
	Blocked       string   `json:"blocked,omitempty"`
	Blocker       string   `json:"blocker,omitempty"`
	Strength      float64  `json:"strength"`
	Description   string   `json:"description"`
	SharedObjects []string `json:"shared_objects,omitempty"`
}

// ServiceMeta holds per-service metadata from the MissionLens.
type ServiceMeta struct {
	Eyebrow string // category label (e.g., "Security", "Analytics")
	Problem string // service-level problem statement
}

// PlanResult holds the complete output of the planning pipeline.
type PlanResult struct {
	ProblemSpec            map[string]any          `json:"problem_spec"`
	FlowDAG               *FlowDAG                `json:"flow_dag"`
	Tensor                 *Tensor3                `json:"tensor"`
	Scores                 []NodeScore             `json:"scores"`
	Coordinates            []CoordinateSpec        `json:"coordinates"`
	RankAnalysis           *RankAnalysis           `json:"rank_analysis,omitempty"`
	DiscoveredCoordinates  []DiscoveredCoordinate  `json:"discovered_coordinates,omitempty"`
	UseCaseMetadata        map[string]*UseCaseMeta `json:"use_case_metadata,omitempty"`
	Trajectory             *TrajectoryResult       `json:"trajectory,omitempty"`
	Couplings              []CouplingSpec          `json:"couplings,omitempty"`
	FeatureRegistry        *FeatureRegistry                      `json:"-"`
	CoordinateFeatures     map[string]*CoordinateFeatures        `json:"-"`
	FeatureGraphs          map[string]*FeatureGraph              `json:"-"`
	DiscoveredBasis        *DiscoveredBasis                      `json:"-"`
	QualityReport          *QualityReport                        `json:"-"`
	Triples                *TripleSet                            `json:"-"`
	ServiceMetadata        map[string]ServiceMeta                `json:"-"`
}

// buildServiceMetadata extracts Eyebrow and Problem from MissionLens for each service.
func buildServiceMetadata(services []MissionService, lens string) map[string]ServiceMeta {
	meta := make(map[string]ServiceMeta)
	for _, svc := range services {
		var l MissionLens
		if lens == "finance" {
			l = svc.Finance
		} else {
			l = svc.Tech
		}
		meta[svc.Key] = ServiceMeta{
			Eyebrow: l.Eyebrow,
			Problem: l.Problem,
		}
	}
	return meta
}

// BuildProblemSpec assembles a ProblemSpec from DAG analysis, scores, and optional Tucker decomposition.
// metadata is optional — non-nil when coming from mission pipeline.
func BuildProblemSpec(dag *FlowDAG, scores []NodeScore, tucker *TuckerResult, triples *TripleSet, config PlanConfig, metadata map[string]*UseCaseMeta) *PlanResult {
	// Build per-service scores
	svcRanks := RankServices(dag, scores)
	svcRankMap := make(map[string]ServiceRank)
	for _, r := range svcRanks {
		svcRankMap[r.Service] = r
	}

	// Choose coordinate discovery mode
	useTucker := config.DiscoveryMode == ModeTucker ||
		(config.DiscoveryMode == ModeAuto && tucker != nil && len(tucker.UA) > 0 && len(tucker.G) > 0)

	var coords []CoordinateSpec
	var deps []DependencySpec
	var couplings []CouplingSpec
	var discoveredCoords []DiscoveredCoordinate

	if useTucker {
		// Tucker-derived latent coordinates
		discoveredCoords = DiscoverCoordinates(tucker, triples, config)
		coords = discoveredToCoords(discoveredCoords)
		deps = projectDependencies(dag.CrossServiceEdges(triples.Triples...), tucker, triples, discoveredCoords)
		couplings = buildDiscoveredCouplings(discoveredCoords, tucker, triples.Objects)
	} else {
		// Service-based coordinates (backward compatible)
		coords = buildCoordinates(triples, dag, svcRankMap, tucker, config)
		deps = buildDependencies(dag, coords, triples)
		couplings = buildCouplings(dag, triples, tucker)
	}

	// Assemble ProblemSpec JSON
	spec := map[string]any{
		"name":        config.Name,
		"description": config.Description,
		"coordinates": coordsToMaps(coords),
		"solver_config": map[string]any{
			"num_steps":        config.NumSteps,
			"num_phases":       config.NumPhases,
			"T":                config.T,
			"goal_strength":    config.GoalStrength,
			"wall_strength":    config.WallStrength,
			"barrier_sharpness": 10.0,
		},
	}

	if len(deps) > 0 {
		spec["dependencies"] = depsToMaps(deps)
	}
	if len(couplings) > 0 {
		spec["couplings"] = couplingsToMaps(couplings)
	}
	if len(discoveredCoords) > 0 {
		spec["coordinate_context"] = discoveredCoordsToContext(discoveredCoords, metadata)
	}

	result := &PlanResult{
		ProblemSpec:            spec,
		FlowDAG:               dag,
		Scores:                scores,
		Coordinates:           coords,
		DiscoveredCoordinates: discoveredCoords,
		Couplings:             couplings,
	}

	// Run Go-native solver inline when Tucker-derived coordinates exist
	if useTucker && len(coords) > 0 {
		solverCfg := SolverConfig{
			NumSteps:         config.NumSteps,
			NumPhases:        config.NumPhases,
			T:                config.T,
			GoalStrength:     config.GoalStrength,
			WallStrength:     config.WallStrength,
			BarrierSharpness: 10.0,
			MaxNewtonIter:    100,
			NewtonTol:        1e-8,
		}
		result.Trajectory = SolveTrajectory(coords, deps, couplings, solverCfg)
	}

	return result
}

// buildCoordinates creates one coordinate per service.
// If Tucker decomposition is available, U_s loading concentration refines mass/damping.
func buildCoordinates(triples *TripleSet, dag *FlowDAG, ranks map[string]ServiceRank, tucker *TuckerResult, config PlanConfig) []CoordinateSpec {
	var coords []CoordinateSpec

	// Collect inputs/outputs per service
	svcInputs := make(map[string][]string)
	svcOutputs := make(map[string][]string)
	svcActions := make(map[string][]string)
	for _, t := range triples.Triples {
		if t.Input != "" {
			svcInputs[t.Service] = appendUnique(svcInputs[t.Service], t.Input)
		}
		if t.Output != "" {
			svcOutputs[t.Service] = appendUnique(svcOutputs[t.Service], t.Output)
		}
		if t.Action != "" {
			svcActions[t.Service] = appendUnique(svcActions[t.Service], t.Action)
		}
	}

	// Pre-compute Tucker loading concentration per service (if available)
	tuckerConc := tuckerConcentrations(tucker, len(triples.Services))

	for i, svc := range triples.Services {
		rank := ranks[svc]

		// Mass: proportional to total priority (heavier = harder to move, but more important)
		mass := 1.0 + rank.TotalPriority*0.5
		mass = clamp(mass, 0.5, 3.0)

		// Damping: proportional to blast radius (more downstream dependents = more friction)
		damping := 2.0 + rank.MaxBlastRadius*2.0
		damping = clamp(damping, 1.0, 5.0)

		// Tucker refinement: concentrated loadings → focused service → lower mass
		// Diffuse loadings → spread across latent dims → higher damping
		if tuckerConc != nil {
			conc := tuckerConc[i] // 0.0 (diffuse) to 1.0 (concentrated)
			// Concentrated services are more focused: reduce mass by up to 20%
			mass *= 1.0 - 0.2*conc
			mass = clamp(mass, 0.5, 3.0)
			// Diffuse services have more cross-cutting concerns: increase damping by up to 15%
			damping *= 1.0 + 0.15*(1.0-conc)
			damping = clamp(damping, 1.0, 5.0)
		}

		// Description from actions
		actions := svcActions[svc]
		desc := fmt.Sprintf("Service performing: %s", strings.Join(actions, ", "))

		// Tags from actions
		tags := actions

		coord := CoordinateSpec{
			Name:        svc,
			Description: desc,
			Mass:        round4(mass),
			Damping:     round4(damping),
			Initial:     config.InitialDefault,
			Final:       config.FinalDefault,
			Input:       strings.Join(svcInputs[svc], ", "),
			Output:      strings.Join(svcOutputs[svc], ", "),
			Tags:        tags,
		}
		coords = append(coords, coord)
	}

	sort.Slice(coords, func(i, j int) bool {
		return coords[i].Name < coords[j].Name
	})
	return coords
}

// tuckerConcentrations computes loading concentration for each service from U_s.
// Returns a slice of values in [0, 1] where 1 = all loading on one latent dim
// (focused service) and 0 = uniform spread (diffuse service). Returns nil if
// Tucker is unavailable or dimensions don't match.
func tuckerConcentrations(tucker *TuckerResult, nServices int) []float64 {
	if tucker == nil || len(tucker.US) != nServices || len(tucker.US) == 0 {
		return nil
	}
	conc := make([]float64, nServices)
	for i, row := range tucker.US {
		conc[i] = loadingConcentration(row)
	}
	return conc
}

// loadingConcentration measures how concentrated a loading vector is using
// normalized entropy. Returns 0 for uniform distribution (diffuse), 1 for
// all weight on a single component (concentrated).
func loadingConcentration(row []float64) float64 {
	n := len(row)
	if n <= 1 {
		return 1.0
	}

	// Compute squared loadings (proportion of variance per latent dim)
	total := 0.0
	for _, v := range row {
		total += v * v
	}
	if total == 0 {
		return 0
	}

	// Shannon entropy of the squared-loading distribution
	entropy := 0.0
	for _, v := range row {
		p := (v * v) / total
		if p > 0 {
			entropy -= p * math.Log(p)
		}
	}

	// Normalize by max entropy (uniform distribution)
	maxEntropy := math.Log(float64(n))
	if maxEntropy == 0 {
		return 1.0
	}

	// concentration = 1 - normalized_entropy
	return 1.0 - entropy/maxEntropy
}

// buildDependencies infers dependencies from cross-service edges.
func buildDependencies(dag *FlowDAG, coords []CoordinateSpec, triples *TripleSet) []DependencySpec {
	cross := dag.CrossServiceEdges(triples.Triples...)
	if len(cross) == 0 {
		return nil
	}

	coordSet := make(map[string]bool)
	for _, c := range coords {
		coordSet[c.Name] = true
	}

	// Aggregate cross-service edges into unique (from→to) dependencies
	type depKey struct{ from, to string }
	depEdges := make(map[depKey]int) // count of shared objects

	for _, e := range cross {
		if !coordSet[e.FromID] || !coordSet[e.ToID] {
			continue
		}
		depEdges[depKey{e.FromID, e.ToID}]++
	}

	var deps []DependencySpec
	for dk, count := range depEdges {
		// Hard dependency if there are many shared objects
		hard := count >= 3
		strength := 5.0 + float64(count)*2.0
		if hard {
			strength = 12.0 + float64(count)
		}

		deps = append(deps, DependencySpec{
			From:      dk.from,
			To:        dk.to,
			Hard:      hard,
			Strength:  round4(clamp(strength, 3.0, 20.0)),
			Rationale: fmt.Sprintf("%s produces %d object(s) consumed by %s", dk.from, count, dk.to),
		})
	}

	sort.Slice(deps, func(i, j int) bool {
		if deps[i].From != deps[j].From {
			return deps[i].From < deps[j].From
		}
		return deps[i].To < deps[j].To
	})
	return deps
}

// buildCouplings infers synergy and back-pressure couplings.
func buildCouplings(dag *FlowDAG, triples *TripleSet, tucker *TuckerResult) []CouplingSpec {
	var couplings []CouplingSpec

	// Synergy: services sharing many objects (high Jaccard)
	svcObjects := make(map[string]map[string]bool)
	for _, t := range triples.Triples {
		if svcObjects[t.Service] == nil {
			svcObjects[t.Service] = make(map[string]bool)
		}
		if t.Input != "" {
			svcObjects[t.Service][t.Input] = true
		}
		if t.Output != "" {
			svcObjects[t.Service][t.Output] = true
		}
	}

	svcs := triples.Services
	for i := 0; i < len(svcs); i++ {
		for j := i + 1; j < len(svcs); j++ {
			a, b := svcs[i], svcs[j]
			jaccard := jaccardSimilarity(svcObjects[a], svcObjects[b])
			if jaccard > 0.2 {
				couplings = append(couplings, CouplingSpec{
					Type:        "synergy",
					Coordinates: []string{a, b},
					Strength:    round4(jaccard * 5.0),
					Description: fmt.Sprintf("Services %s and %s share %.0f%% of data objects", a, b, jaccard*100),
				})
			}
		}
	}

	// Back pressure: high-concentration objects create pairwise pressure
	// between the producer (source) and each consumer (target).
	// Solver expects back_pressure with "source" and "target" fields.
	objProducers := make(map[string]string)   // object → producing service
	objConsumers := make(map[string][]string)  // object → consuming services
	for _, t := range triples.Triples {
		if t.Output != "" {
			objProducers[t.Output] = t.Service
		}
		if t.Input != "" {
			objConsumers[t.Input] = appendUnique(objConsumers[t.Input], t.Service)
		}
	}
	seen := make(map[string]bool) // dedup source|target pairs
	for obj, producer := range objProducers {
		consumers := objConsumers[obj]
		for _, consumer := range consumers {
			if consumer == producer {
				continue
			}
			key := producer + "|" + consumer
			if seen[key] {
				continue
			}
			seen[key] = true
			couplings = append(couplings, CouplingSpec{
				Type:        "synergy",
				Coordinates: []string{producer, consumer},
				Strength:    3.0,
				Description: fmt.Sprintf("Shared object %q couples %s and %s", obj, producer, consumer),
			})
		}
	}

	// Tucker-informed couplings: cosine similarity in latent service space
	if tucker != nil && len(tucker.US) > 0 {
		tuckerCouplings := tuckerServiceCouplings(tucker, triples.Services)
		couplings = append(couplings, tuckerCouplings...)
	}

	sort.Slice(couplings, func(i, j int) bool {
		return couplings[i].Description < couplings[j].Description
	})
	return couplings
}

// tuckerServiceCouplings computes pairwise cosine similarity between service
// row vectors in U_s. High similarity means services load on the same latent
// dimensions — structural coupling beyond surface-level object sharing.
func tuckerServiceCouplings(tucker *TuckerResult, services []string) []CouplingSpec {
	us := tucker.US
	n := len(us)
	if n < 2 || n != len(services) {
		return nil
	}

	var couplings []CouplingSpec
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			sim := cosineSimilarity(us[i], us[j])
			if sim <= 0.3 {
				continue
			}
			// Scale strength by similarity and explained variance
			strength := sim * tucker.ExplainedVariance * 5.0
			strength = clamp(strength, 1.0, 8.0)
			couplings = append(couplings, CouplingSpec{
				Type:        "synergy",
				Coordinates: []string{services[i], services[j]},
				Strength:    round4(strength),
				Description: fmt.Sprintf("Tucker latent coupling: %s and %s (cosine=%.2f)", services[i], services[j], sim),
			})
		}
	}
	return couplings
}

// cosineSimilarity computes the cosine similarity between two vectors.
func cosineSimilarity(a, b []float64) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	denom := math.Sqrt(normA) * math.Sqrt(normB)
	if denom == 0 {
		return 0
	}
	return dot / denom
}

// ---- Serialization helpers ----

func coordsToMaps(coords []CoordinateSpec) []map[string]any {
	out := make([]map[string]any, len(coords))
	for i, c := range coords {
		m := map[string]any{
			"name":        c.Name,
			"description": c.Description,
			"mass":        c.Mass,
			"damping":     c.Damping,
			"initial":     c.Initial,
			"final":       c.Final,
		}
		if c.Input != "" {
			m["input"] = c.Input
		}
		if c.Output != "" {
			m["output"] = c.Output
		}
		if len(c.Tags) > 0 {
			m["tags"] = c.Tags
		}
		out[i] = m
	}
	return out
}

func depsToMaps(deps []DependencySpec) []map[string]any {
	out := make([]map[string]any, len(deps))
	for i, d := range deps {
		out[i] = map[string]any{
			"from":      d.From,
			"to":        d.To,
			"hard":      d.Hard,
			"strength":  d.Strength,
			"rationale": d.Rationale,
		}
	}
	return out
}

func couplingsToMaps(couplings []CouplingSpec) []map[string]any {
	out := make([]map[string]any, len(couplings))
	for i, c := range couplings {
		m := map[string]any{
			"type":        c.Type,
			"strength":    c.Strength,
			"description": c.Description,
		}
		if len(c.Coordinates) > 0 {
			m["coordinates"] = c.Coordinates
		}
		if c.Blocked != "" {
			m["blocked"] = c.Blocked
		}
		if c.Blocker != "" {
			m["blocker"] = c.Blocker
		}
		if len(c.SharedObjects) > 0 {
			m["shared_objects"] = c.SharedObjects
		}
		out[i] = m
	}
	return out
}

func discoveredCoordsToContext(dcs []DiscoveredCoordinate, metadata map[string]*UseCaseMeta) []map[string]any {
	out := make([]map[string]any, len(dcs))
	for i, dc := range dcs {
		m := map[string]any{
			"name":         dc.CoordinateSpec.Name,
			"latent_index": dc.LatentIndex,
			"tags":         dc.Tags,
		}
		if dc.Input != "" {
			m["input"] = dc.Input
		}
		if dc.Output != "" {
			m["output"] = dc.Output
		}
		if len(dc.SourceTriples) > 0 {
			triples := make([]map[string]any, len(dc.SourceTriples))
			for j, st := range dc.SourceTriples {
				t := map[string]any{
					"service": st.Service,
					"action":  st.Action,
					"weight":  st.Weight,
				}
				if st.Input != "" {
					t["input"] = st.Input
				}
				if st.Output != "" {
					t["output"] = st.Output
				}
				if st.UseCaseTitle != "" {
					t["usecase_title"] = st.UseCaseTitle
				}
				// Attach full use case metadata if available
				if metadata != nil {
					key := MetadataKeyFromSource(st)
					if ucm, ok := metadata[key]; ok {
						uc := map[string]any{
							"title":   ucm.Title,
							"problem": ucm.Problem,
							"solution": ucm.Solution,
						}
						if ucm.CLISnippet != "" {
							uc["cli"] = ucm.CLISnippet
						}
						if ucm.APISnippet != "" {
							uc["api"] = ucm.APISnippet
						}
						if len(ucm.WebhookEvents) > 0 {
							uc["webhooks"] = ucm.WebhookEvents
						}
						t["use_case"] = uc
					}
				}
				triples[j] = t
			}
			m["source_triples"] = triples
		}
		out[i] = m
	}
	return out
}

// ---- Utility ----

func jaccardSimilarity(a, b map[string]bool) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func clamp(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

func appendUnique(slice []string, val string) []string {
	for _, s := range slice {
		if s == val {
			return slice
		}
	}
	return append(slice, val)
}

// runPipelineFromTriples executes steps 2-7 of the pipeline from pre-extracted triples.
// metadata is optional — non-nil when coming from mission pipeline.
func runPipelineFromTriples(triples *TripleSet, config PlanConfig, metadata map[string]*UseCaseMeta) *PlanResult {
	// Step 1.5: Normalize objects (strip articles, truncate long names)
	normalizeObjects(triples)

	// Step 2: Build flow DAG (uses raw triples — no compression)
	dag := BuildFlowDAG(triples)

	// Step 3: Compress triples for tensor (lexical canonicalization)
	compressed := CompressTriples(triples)

	// Step 4: Build weighted tensor from compressed triples
	tensor := BuildWeightedTensor(compressed)

	// Step 5: Rank selection + Tucker decomposition (optional — graceful degradation)
	var tucker *TuckerResult
	var rankAnalysis *RankAnalysis
	if config.RankOverride != nil {
		// Use explicit rank override (from regression loop)
		rankAnalysis = &RankAnalysis{Ranks: *config.RankOverride}
		tucker, _ = tensor.DecomposeWithRanks(*config.RankOverride)
		// Backfill spectra for rank adjustment suggestions
		if spectrum := SelectRanksOrSkip(tensor); spectrum != nil {
			rankAnalysis.Spectra = spectrum.Spectra
			rankAnalysis.Methods = spectrum.Methods
		}
	} else if ra := SelectRanksOrSkip(tensor); ra != nil {
		rankAnalysis = ra
		tucker, _ = tensor.DecomposeWithRanks(ra.Ranks)
	}
	if tucker == nil {
		tucker = tensor.DecomposeOrSkip()
	}

	// Step 6: Score nodes
	scores := ScoreNodes(dag)

	// Step 7: Build ProblemSpec
	result := BuildProblemSpec(dag, scores, tucker, triples, config, metadata)
	result.Tensor = tensor
	result.Triples = triples
	result.RankAnalysis = rankAnalysis
	if metadata != nil {
		result.UseCaseMetadata = metadata
	}
	return result
}

// runEnrichedPipelineFromTriples executes the enriched pipeline variant:
// TF-IDF confidence modulation → soft compress → enriched tensor → Tucker.
// Falls back to standard pipeline if enrichment produces no triples.
func runEnrichedPipelineFromTriples(triples *TripleSet, services []MissionService, lens string, config PlanConfig, metadata map[string]*UseCaseMeta) *PlanResult {
	cfg := config.Enrichment
	if !cfg.Enabled {
		return runPipelineFromTriples(triples, config, metadata)
	}

	// Set defaults for zero values
	if cfg.TFIDFAlpha == 0 {
		cfg.TFIDFAlpha = 0.3
	}
	if cfg.VerbMinSim == 0 {
		cfg.VerbMinSim = 0.6
	}
	if cfg.ObjectMinSim == 0 {
		cfg.ObjectMinSim = 0.5
	}
	if cfg.AggregationDecay == 0 {
		cfg.AggregationDecay = 0.7
	}

	// Step 1: Build TF-IDF corpus from mission services
	corpus := BuildCorpus(services, lens)

	// Step 2: Modulate triple confidences with TF-IDF
	modulated := &TripleSet{
		Triples: make([]Triple, len(triples.Triples)),
	}
	copy(modulated.Triples, triples.Triples)
	for i := range modulated.Triples {
		modulated.Triples[i].Confidence = corpus.ModulateConfidence(&modulated.Triples[i], cfg.TFIDFAlpha)
	}
	modulated.computeDimensions()

	// Step 2.5: Normalize objects (strip articles, truncate long names)
	normalizeObjects(modulated)

	// Step 3: Build flow DAG (uses raw/modulated triples — no compression)
	dag := BuildFlowDAG(modulated)

	// Step 4: Soft compress triples using embeddings
	verbs := NewPrecomputedVerbEmbeddings()
	var objects ObjectSimilarity
	if config.BasisDiscovery.UseTFIDFObjects {
		objects = NewTFIDFObjectSimilarity(corpus, modulated.Objects)
	} else {
		objects = NewNgramObjectSimilarity(3, corpus)
	}

	// Step 4b: Spread triples before compression
	spreadInput := modulated
	if config.TensorSpread.Enabled {
		spreadObjects := ObjectSimilarity(objects)
		if config.TensorSpread.ClusterBoost > 0 {
			spreadObjects = NewClusterBoostedObjectSimilarity(objects, config.TensorSpread.ClusterBoost)
		}
		spreadInput = SpreadTriples(modulated, verbs, spreadObjects, config.TensorSpread)
	}

	compressed := CompressTriplesSoft(spreadInput, verbs, objects)

	if len(compressed.Triples) == 0 {
		// Fallback to standard pipeline
		return runPipelineFromTriples(triples, config, metadata)
	}

	// Step 5: Build enriched tensor (sum-with-decay instead of max)
	tensor := BuildEnrichedTensor(compressed, cfg)

	// Step 5b: Post-compression spreading (catches cross-group verb pairs
	// like detect↔enrich that pre-compression spreading can't reach).
	if config.TensorSpread.Enabled {
		postObjects := NewClusterBoostedObjectSimilarity(
			NewTFIDFObjectSimilarity(corpus, tensor.Objects),
			config.TensorSpread.ClusterBoost,
		)
		tensor = SpreadTensorConfidence(tensor, verbs, postObjects, config.TensorSpread)
	}

	// Step 6: Rank selection + Tucker decomposition
	var tucker *TuckerResult
	var rankAnalysis *RankAnalysis
	if config.RankOverride != nil {
		rankAnalysis = &RankAnalysis{Ranks: *config.RankOverride}
		tucker, _ = tensor.DecomposeWithRanks(*config.RankOverride)
		if spectrum := SelectRanksOrSkip(tensor); spectrum != nil {
			rankAnalysis.Spectra = spectrum.Spectra
			rankAnalysis.Methods = spectrum.Methods
		}
	} else if ra := SelectRanksOrSkip(tensor); ra != nil {
		rankAnalysis = ra
		tucker, _ = tensor.DecomposeWithRanks(ra.Ranks)
	}
	if tucker == nil {
		tucker = tensor.DecomposeOrSkip()
	}

	// Step 7: Score nodes
	scores := ScoreNodes(dag)

	// Step 8: Build ProblemSpec
	result := BuildProblemSpec(dag, scores, tucker, triples, config, metadata)
	result.Tensor = tensor
	result.Triples = triples
	result.RankAnalysis = rankAnalysis
	if metadata != nil {
		result.UseCaseMetadata = metadata
	}
	return result
}

// runDiscoveryPipelineFromTriples uses data-driven verb/object basis discovery
// instead of hardcoded canonicalization. Spectral clustering on the similarity
// matrices determines natural verb/object clusters, yielding more action dimensions
// for Tucker HOSVD and better coordinate coverage.
func runDiscoveryPipelineFromTriples(triples *TripleSet, services []MissionService, lens string, config PlanConfig, metadata map[string]*UseCaseMeta) *PlanResult {
	cfg := config.BasisDiscovery
	if !cfg.Enabled {
		return runEnrichedPipelineFromTriples(triples, services, lens, config, metadata)
	}

	// Set enrichment defaults
	eCfg := config.Enrichment
	if eCfg.TFIDFAlpha == 0 {
		eCfg.TFIDFAlpha = 0.3
	}
	if eCfg.VerbMinSim == 0 {
		eCfg.VerbMinSim = 0.6
	}
	if eCfg.ObjectMinSim == 0 {
		eCfg.ObjectMinSim = 0.5
	}
	if eCfg.AggregationDecay == 0 {
		eCfg.AggregationDecay = 0.7
	}

	// Step 1: Build TF-IDF corpus from mission services
	corpus := BuildCorpus(services, lens)

	// Step 2: Modulate triple confidences with TF-IDF
	modulated := &TripleSet{
		Triples: make([]Triple, len(triples.Triples)),
	}
	copy(modulated.Triples, triples.Triples)
	for i := range modulated.Triples {
		modulated.Triples[i].Confidence = corpus.ModulateConfidence(&modulated.Triples[i], eCfg.TFIDFAlpha)
	}
	modulated.computeDimensions()

	// Step 2.5: Normalize objects (strip articles, truncate long names)
	normalizeObjects(modulated)

	// Step 3: Build flow DAG
	dag := BuildFlowDAG(modulated)

	// Step 4: Discover natural verb basis via spectral clustering.
	// Verbs always use semantic embeddings (PrecomputedVerbEmbeddings).
	// Objects use TF-IDF cosine when UseTFIDFObjects is enabled (produces
	// natural eigenvalue gaps), otherwise n-gram Jaccard as fallback.
	verbs := NewPrecomputedVerbEmbeddings()
	var objects ObjectSimilarity
	if cfg.UseTFIDFObjects {
		objects = NewTFIDFObjectSimilarity(corpus, modulated.Objects)
	} else {
		objects = NewNgramObjectSimilarity(3, corpus)
	}

	verbBasis := DiscoverVerbBasis(modulated.Actions, verbs, cfg)
	objBasis := DiscoverObjectBasis(modulated.Objects, objects, cfg)

	// Merge into a single DiscoveredBasis — include object spectrum
	// for diagnostics but only apply verb clusters to compression
	// when object spectrum is sufficiently structured.
	basis := &DiscoveredBasis{
		VerbClusters:       verbBasis.VerbClusters,
		VerbRank:           verbBasis.VerbRank,
		VerbMethod:         verbBasis.VerbMethod,
		VerbSpectrum:       verbBasis.VerbSpectrum,
		VerbExplainedVar:   verbBasis.VerbExplainedVar,
		ObjectSpectrum:     objBasis.ObjectSpectrum,
		ObjectRank:         objBasis.ObjectRank,
		ObjectMethod:       objBasis.ObjectMethod,
		ObjectExplainedVar: objBasis.ObjectExplainedVar,
	}

	// Only apply object clustering when spectrum shows clear structure
	// (first eigenvalue > 1.5× second = dominant cluster exists).
	if len(objBasis.ObjectSpectrum) >= 2 && objBasis.ObjectSpectrum[0] > 1.5*objBasis.ObjectSpectrum[1] {
		basis.ObjectClusters = objBasis.ObjectClusters
	}

	// Step 5: Spread triples BEFORE compression (pre-compression actions
	// have high within-group similarity for effective spreading; post-compression
	// cluster centroids are intentionally orthogonal).
	spreadInput := modulated
	if config.TensorSpread.Enabled {
		spreadObjects := ObjectSimilarity(objects)
		if config.TensorSpread.ClusterBoost > 0 {
			spreadObjects = NewClusterBoostedObjectSimilarity(objects, config.TensorSpread.ClusterBoost)
		}
		spreadInput = SpreadTriples(modulated, verbs, spreadObjects, config.TensorSpread)
	}

	// Step 6: Compress triples using discovered clusters
	compressed := CompressTriplesByDiscovery(spreadInput, basis)

	if len(compressed.Triples) == 0 {
		return runEnrichedPipelineFromTriples(triples, services, lens, config, metadata)
	}

	// Step 7: Build enriched tensor
	tensor := BuildEnrichedTensor(compressed, eCfg)

	// Step 7b: Post-compression spreading (catches cross-group verb pairs
	// like detect↔enrich that pre-compression spreading can't reach).
	if config.TensorSpread.Enabled {
		postObjects := NewClusterBoostedObjectSimilarity(
			NewTFIDFObjectSimilarity(corpus, tensor.Objects),
			config.TensorSpread.ClusterBoost,
		)
		tensor = SpreadTensorConfidence(tensor, verbs, postObjects, config.TensorSpread)
	}

	// Step 7: Rank selection + Tucker decomposition
	var tucker *TuckerResult
	var rankAnalysis *RankAnalysis
	if config.RankOverride != nil {
		rankAnalysis = &RankAnalysis{Ranks: *config.RankOverride}
		tucker, _ = tensor.DecomposeWithRanks(*config.RankOverride)
		if spectrum := SelectRanksOrSkip(tensor); spectrum != nil {
			rankAnalysis.Spectra = spectrum.Spectra
			rankAnalysis.Methods = spectrum.Methods
		}
	} else if ra := SelectRanksOrSkip(tensor); ra != nil {
		rankAnalysis = ra
		tucker, _ = tensor.DecomposeWithRanks(ra.Ranks)
	}
	if tucker == nil {
		tucker = tensor.DecomposeOrSkip()
	}

	// Attach tensor dimension names so downstream code (DiscoverCoordinates,
	// buildDiscoveredCouplings) maps matrix indices to the correct
	// (normalized, compressed) names rather than the raw input triple names.
	if tucker != nil {
		tucker.ServiceNames = tensor.Services
		tucker.ActionNames = tensor.Actions
		tucker.ObjectNames = tensor.Objects
	}

	// Step 8: Score nodes
	scores := ScoreNodes(dag)

	// Step 9: Build ProblemSpec
	result := BuildProblemSpec(dag, scores, tucker, triples, config, metadata)
	result.Tensor = tensor
	result.Triples = triples
	result.RankAnalysis = rankAnalysis
	result.DiscoveredBasis = basis
	if metadata != nil {
		result.UseCaseMetadata = metadata
	}
	return result
}

// RunPipeline executes the full extraction pipeline: text → triples → DAG → tensor → scores → ProblemSpec.
// When enrichment/basis discovery are enabled (default), routes through the discovery pipeline
// with nil-safe corpus handling (free text has no MissionService structs).
func RunPipeline(text string, config PlanConfig) *PlanResult {
	// Step 1: Extract triples
	triples := ExtractTriplesMultiService(text)
	if len(triples.Triples) == 0 {
		// Try single-service extraction
		triples = ExtractTriples(text, config.Name)
	}

	if config.BasisDiscovery.Enabled {
		// Build synthetic services from extracted triples for corpus
		var services []MissionService
		for _, svc := range triples.Services {
			services = append(services, MissionService{Key: svc})
		}
		return runDiscoveryPipelineFromTriples(triples, services, "tech", config, nil)
	}
	if config.Enrichment.Enabled {
		var services []MissionService
		for _, svc := range triples.Services {
			services = append(services, MissionService{Key: svc})
		}
		return runEnrichedPipelineFromTriples(triples, services, "tech", config, nil)
	}
	return runPipelineFromTriples(triples, config, nil)
}

// RunMissionPipeline runs the extraction pipeline from structured mission data.
// When Tucker-derived coordinates are discovered, it also builds a feature registry
// and scores features against each coordinate for transactable report output.
// When config.Enrichment.Enabled is true, uses TF-IDF + embedding enrichment.
func RunMissionPipeline(services []MissionService, lens string, config PlanConfig) *PlanResult {
	// Regex triples provide baseline extraction from prose.
	// When structured extraction is enabled, typed triples from
	// mission.js fields (CLI, API, webhooks, features, use cases)
	// are merged in via MergeTripleSets — giving Tucker cross-service
	// action overlap for richer coordinate decomposition.
	regexTriples, metadata := MissionToTriples(services, lens)
	triples := regexTriples

	// Hoist structTriples so it's accessible in both the merge block and
	// the BasisDiscovery branch (for selective filtering).
	var structTriples *TripleSet
	if config.StructuredExtraction.Enabled {
		var structMeta map[string]*UseCaseMeta
		structTriples, structMeta = ExtractStructuredTriples(services, lens, config.StructuredExtraction)
		if structMeta != nil {
			for k, v := range structMeta {
				metadata[k] = v
			}
		}
		if structTriples != nil && len(structTriples.Triples) > 0 {
			// Use selective merge to avoid homogenizing service action profiles.
			// Only structured triples with novel (canon_verb, service) pairs are merged.
			triples = MergeSelectiveStructured(regexTriples, structTriples)
		}
	}

	var result *PlanResult
	if config.BasisDiscovery.Enabled {
		// Basis discovery uses regex-only triples for the tensor pipeline.
		// Structured triples homogenize service action profiles (every service
		// gets cli/api/webhook triples with identical verb distributions),
		// which collapses Tucker HOSVD to 1-2 coordinates. Regex triples
		// preserve differentiated verb profiles per service.
		//
		// However, structured triples with genuinely differentiated verbs
		// (e.g. "scan", "validate") are safe to include — they add density
		// without homogenizing. FilterDifferentiatedStructured blocks generic
		// verbs (deploy/emit/run/call/implement) and passes the rest.
		tensorTriples := regexTriples
		if structTriples != nil {
			diffTriples := FilterDifferentiatedStructured(structTriples)
			if diffTriples != nil && len(diffTriples.Triples) > 0 {
				tensorTriples = MergeTripleSets(regexTriples, diffTriples)
			}
		}
		result = runDiscoveryPipelineFromTriples(tensorTriples, services, lens, config, metadata)
	} else if config.Enrichment.Enabled {
		result = runEnrichedPipelineFromTriples(triples, services, lens, config, metadata)
	} else {
		result = runPipelineFromTriples(triples, config, metadata)
	}

	// Populate service metadata from mission lens
	result.ServiceMetadata = buildServiceMetadata(services, lens)

	// Build feature registry + score against discovered coordinates
	if len(result.DiscoveredCoordinates) > 0 {
		registry := BuildFeatureRegistry(services, lens)
		svcIdx := indexMap(triples.Services)
		actIdx := indexMap(triples.Actions)

		// Pass 1: Score all tuples against all coordinates
		coordFeatures := make(map[string]*CoordinateFeatures)
		for _, dc := range result.DiscoveredCoordinates {
			cf := ScoreFeaturesForCoordinate(registry, dc, svcIdx, actIdx, config)
			coordFeatures[dc.Name] = cf
		}

		// Pass 2: Exclusive assignment (each tuple → best coord only)
		AssignFeaturesExclusively(coordFeatures)

		// Pass 3: Prune + name
		for _, dc := range result.DiscoveredCoordinates {
			cf := coordFeatures[dc.Name]
			PruneByThreshold(cf, 0.80)
			cf.DisplayName = NameCoordinateFromFeatures(cf, dc.Name)
		}

		// Pass 4: Deduplicate names
		DeduplicateCoordinateNames(coordFeatures)

		// Pass 4.5: Merge empty coordinates into nearest neighbor
		if config.MergeEmptyCoords {
			result.DiscoveredCoordinates = mergeEmptyCoordinates(result.DiscoveredCoordinates, coordFeatures)
			// Update Coordinates and ProblemSpec to match
			newCoords := make([]CoordinateSpec, 0, len(result.DiscoveredCoordinates))
			for _, dc := range result.DiscoveredCoordinates {
				newCoords = append(newCoords, dc.CoordinateSpec)
			}
			result.Coordinates = newCoords
			result.ProblemSpec["coordinates"] = coordsToMaps(result.Coordinates)
		}

		// Pass 5: Build feature graphs and modulate mass/damping
		featureGraphs := make(map[string]*FeatureGraph)
		for _, dc := range result.DiscoveredCoordinates {
			cf := coordFeatures[dc.Name]
			if cf == nil || len(cf.Scored) == 0 {
				continue
			}
			fg := BuildFeatureGraph(cf, config)
			featureGraphs[dc.Name] = fg
			metrics := fg.ComputeMetrics()
			for i := range result.Coordinates {
				if result.Coordinates[i].Name == dc.Name {
					ModulateMassDamping(&result.Coordinates[i], metrics, config)
					break
				}
			}
		}
		if len(featureGraphs) > 0 {
			result.ProblemSpec["coordinates"] = coordsToMaps(result.Coordinates)
		}

		result.FeatureRegistry = registry
		result.CoordinateFeatures = coordFeatures
		result.FeatureGraphs = featureGraphs
	}

	return result
}

// mergeEmptyCoordinates redistributes empty coordinates' mass budget to the
// neighbor with highest cross-loading similarity (cosine of service weight vectors).
func mergeEmptyCoordinates(coords []DiscoveredCoordinate, coordFeatures map[string]*CoordinateFeatures) []DiscoveredCoordinate {
	if len(coords) < 2 {
		return coords
	}

	var keep []DiscoveredCoordinate
	var empty []DiscoveredCoordinate

	for _, dc := range coords {
		cf := coordFeatures[dc.Name]
		if cf == nil || len(cf.Scored) == 0 {
			empty = append(empty, dc)
		} else {
			keep = append(keep, dc)
		}
	}

	if len(empty) == 0 || len(keep) == 0 {
		return coords
	}

	// Merge each empty coord into the most similar kept coord
	for _, ec := range empty {
		bestIdx := 0
		bestSim := -1.0
		for i, kc := range keep {
			sim := cosineServiceWeights(ec.ServiceWeights, kc.ServiceWeights)
			if sim > bestSim {
				bestSim = sim
				bestIdx = i
			}
		}
		// Transfer mass budget: weighted average favoring the absorbing coord
		target := &keep[bestIdx]
		target.Mass = round4((target.Mass*0.8 + ec.Mass*0.2))
		target.Mass = clamp(target.Mass, 0.5, 3.0)

		// Move any scored features (there shouldn't be any, but be safe)
		if ecf := coordFeatures[ec.Name]; ecf != nil && len(ecf.Scored) > 0 {
			tcf := coordFeatures[target.Name]
			if tcf != nil {
				tcf.Scored = append(tcf.Scored, ecf.Scored...)
			}
		}
		delete(coordFeatures, ec.Name)
	}

	return keep
}

func cosineServiceWeights(a, b []float64) float64 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n == 0 {
		return 0
	}
	dot := 0.0
	normA := 0.0
	normB := 0.0
	for i := 0; i < n; i++ {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	denom := math.Sqrt(normA) * math.Sqrt(normB)
	if denom == 0 {
		return 0
	}
	return dot / denom
}
