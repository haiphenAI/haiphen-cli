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
	Name           string        // Problem name
	Description    string        // Problem description
	InitialDefault float64       // Default initial coordinate value (0.0 = greenfield)
	FinalDefault   float64       // Default target coordinate value
	NumSteps       int           // Solver discretization steps
	NumPhases      int           // Number of phases to extract
	T              float64       // Total time horizon
	GoalStrength   float64       // Solver goal strength
	WallStrength   float64       // Solver wall/boundary strength
	DiscoveryMode  DiscoveryMode // Coordinate discovery mode
}

// DefaultPlanConfig returns sensible defaults.
func DefaultPlanConfig() PlanConfig {
	return PlanConfig{
		Name:           "auto-generated",
		Description:    "Coordinates extracted from use case text",
		InitialDefault: 0.0,
		FinalDefault:   0.90,
		NumSteps:       25,
		NumPhases:      5,
		T:              2.0,
		GoalStrength:   8.0,
		WallStrength:   50.0,
		DiscoveryMode:  ModeAuto,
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
	Type        string   `json:"type"`
	Coordinates []string `json:"coordinates,omitempty"`
	Blocked     string   `json:"blocked,omitempty"`
	Blocker     string   `json:"blocker,omitempty"`
	Strength    float64  `json:"strength"`
	Description string   `json:"description"`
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
}

// BuildProblemSpec assembles a ProblemSpec from DAG analysis, scores, and optional Tucker decomposition.
func BuildProblemSpec(dag *FlowDAG, scores []NodeScore, tucker *TuckerResult, triples *TripleSet, config PlanConfig) *PlanResult {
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
		couplings = buildDiscoveredCouplings(discoveredCoords, tucker)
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

	return &PlanResult{
		ProblemSpec:            spec,
		FlowDAG:               dag,
		Scores:                scores,
		Coordinates:           coords,
		DiscoveredCoordinates: discoveredCoords,
	}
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

// RunPipeline executes the full extraction pipeline: text → triples → DAG → tensor → scores → ProblemSpec.
func RunPipeline(text string, config PlanConfig) *PlanResult {
	// Step 1: Extract triples
	triples := ExtractTriplesMultiService(text)
	if len(triples.Triples) == 0 {
		// Try single-service extraction
		triples = ExtractTriples(text, config.Name)
	}

	// Step 2: Build flow DAG (uses raw triples — no compression)
	dag := BuildFlowDAG(triples)

	// Step 3: Compress triples for tensor (lexical canonicalization)
	compressed := CompressTriples(triples)

	// Step 4: Build weighted tensor from compressed triples
	tensor := BuildWeightedTensor(compressed)

	// Step 5: Rank selection + Tucker decomposition (optional — graceful degradation)
	var tucker *TuckerResult
	var rankAnalysis *RankAnalysis
	if ra := SelectRanksOrSkip(tensor); ra != nil {
		rankAnalysis = ra
		tucker, _ = tensor.DecomposeWithRanks(ra.Ranks)
	}
	if tucker == nil {
		tucker = tensor.DecomposeOrSkip()
	}

	// Step 6: Score nodes
	scores := ScoreNodes(dag)

	// Step 7: Build ProblemSpec
	result := BuildProblemSpec(dag, scores, tucker, triples, config)
	result.Tensor = tensor
	result.RankAnalysis = rankAnalysis
	return result
}
