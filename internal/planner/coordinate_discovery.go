package planner

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// SourceTriple is a simplified triple carried through the pipeline for report generation.
type SourceTriple struct {
	Service      string  `json:"service"`
	Action       string  `json:"action"`
	Input        string  `json:"input,omitempty"`
	Output       string  `json:"output,omitempty"`
	Weight       float64 `json:"weight"`                    // loading strength onto this coordinate
	UseCaseTitle string  `json:"usecase_title,omitempty"`   // from mission ingestion
}

// DiscoveredCoordinate is a coordinate derived from Tucker latent action modes.
type DiscoveredCoordinate struct {
	CoordinateSpec                        // embeds Name, Mass, Damping, etc.
	LatentIndex    int            `json:"latent_index"`
	ActionLoadings []float64      `json:"action_loadings"`
	ServiceWeights []float64      `json:"service_weights"`
	ObjectWeights  []float64      `json:"object_weights"`
	SourceTriples  []SourceTriple `json:"source_triples,omitempty"`
}

// DiscoverCoordinates creates one coordinate per latent action mode from Tucker
// decomposition. Each coordinate captures a natural degree of freedom discovered
// by the tensor structure rather than being 1:1 with services.
func DiscoverCoordinates(tucker *TuckerResult, triples *TripleSet, config PlanConfig) []DiscoveredCoordinate {
	if tucker == nil || len(tucker.UA) == 0 || len(tucker.G) == 0 {
		return nil
	}

	rankA := tucker.RankA
	if rankA <= 0 {
		return nil
	}

	svA := tucker.SingularValues["a"]
	svA0 := 1.0
	if len(svA) > 0 && svA[0] > 0 {
		svA0 = svA[0]
	}

	// Prefer Tucker-attached dimension names (from the compressed/normalized tensor)
	// over the raw triple names, since UA/UO matrix indices correspond to the tensor.
	actionNames := triples.Actions
	if len(tucker.ActionNames) == len(tucker.UA) {
		actionNames = tucker.ActionNames
	}

	var discovered []DiscoveredCoordinate

	for j := 0; j < rankA; j++ {
		// Action loadings: column j of U_a
		actionLoadings := extractColumn(tucker.UA, j)

		// Marginalize G for this action mode
		svcModeWeights, objModeWeights := marginalizeG(tucker.G, j)

		// Project latent-mode weights back to raw dimensions (signed for storage/solver)
		serviceWeights := projectToRawWeights(svcModeWeights, tucker.US)
		objectWeights := projectToRawWeights(objModeWeights, tucker.UO)

		// Abs-projected weights for naming/display (magnitude-based ranking)
		objectWeightsAbs := projectToRawWeightsAbs(objModeWeights, tucker.UO)

		// Name from coordinate labels or multi-verb signed naming
		name := ""
		if j < len(tucker.CoordinateLabels) {
			name = tucker.CoordinateLabels[j]
		}
		if name == "" {
			name = signedCoordName(actionLoadings, actionNames)
		}

		// Mass: importance from singular value spectrum
		svJ := 0.0
		if j < len(svA) {
			svJ = svA[j]
		}
		massMult := config.MassSVMultiplier
		if massMult == 0 {
			massMult = 2.0
		}
		mass := 1.0 + massMult*svJ/svA0
		mass = clamp(mass, 0.5, 3.0)

		// Damping: service spread — more services loading → more cross-cutting friction
		dampMult := config.DampingEntropyMultiplier
		if dampMult == 0 {
			dampMult = 3.0
		}
		damping := 2.0 + dampMult*entropyFromWeights(serviceWeights)
		damping = clamp(damping, 1.0, 5.0)

		// Tags: top 3 actions by loading (use tensor-aligned names)
		tags := topLoadings(actionLoadings, actionNames, 3)

		// Input/Output: classify top objects by role in triples (abs for display ranking)
		inputObjs, outputObjs := classifyObjects(objectWeightsAbs, triples, 3)

		coord := DiscoveredCoordinate{
			CoordinateSpec: CoordinateSpec{
				Name:        name,
				Description: "Latent action mode: " + strings.Join(tags, ", "),
				Mass:        round4(mass),
				Damping:     round4(damping),
				Initial:     config.InitialDefault,
				Final:       config.FinalDefault,
				Input:       strings.Join(inputObjs, ", "),
				Output:      strings.Join(outputObjs, ", "),
				Tags:        tags,
			},
			LatentIndex:    j,
			ActionLoadings: actionLoadings,
			ServiceWeights: serviceWeights,
			ObjectWeights:  objectWeights,
		}
		discovered = append(discovered, coord)
	}

	// Deduplicate coordinate names (append top object if collision)
	deduplicateCoordNames(discovered, triples)

	// Assign source triples to coordinates based on combined service+action loading
	assignSourceTriples(discovered, triples, tucker)

	return discovered
}

// assignSourceTriples maps each original triple to the coordinate where it loads
// most heavily. The weight is the product of service weight and action loading
// for that coordinate, capturing both which service the triple belongs to and
// how strongly the triple's action aligns with the latent mode.
func assignSourceTriples(discovered []DiscoveredCoordinate, triples *TripleSet, tucker *TuckerResult) {
	if len(discovered) == 0 || triples == nil || len(triples.Triples) == 0 {
		return
	}

	svcIdx := indexMap(triples.Services)
	actIdx := indexMap(triples.Actions)

	for _, t := range triples.Triples {
		bestCoord := -1
		bestWeight := 0.0

		si, hasSvc := svcIdx[t.Service]
		ai, hasAct := actIdx[t.Action]

		for ci, dc := range discovered {
			w := 0.0
			// Service loading for this coordinate
			if hasSvc && si < len(dc.ServiceWeights) {
				w += dc.ServiceWeights[si]
			}
			// Action loading for this coordinate
			if hasAct && ai < len(dc.ActionLoadings) {
				w += math.Abs(dc.ActionLoadings[ai])
			}
			if w > bestWeight {
				bestWeight = w
				bestCoord = ci
			}
		}

		if bestCoord >= 0 {
			st := SourceTriple{
				Service: t.Service,
				Action:  t.Action,
				Input:   t.Input,
				Output:  t.Output,
				Weight:  round4(bestWeight),
			}
			// Propagate use case title from Evidence tag [UC:Title]
			if strings.HasPrefix(t.Evidence, useCaseTag) {
				if end := strings.Index(t.Evidence, "] "); end > 0 {
					st.UseCaseTitle = t.Evidence[len(useCaseTag):end]
				}
			}
			discovered[bestCoord].SourceTriples = append(discovered[bestCoord].SourceTriples, st)
		}
	}

	// Sort source triples within each coordinate by weight descending
	for i := range discovered {
		sort.Slice(discovered[i].SourceTriples, func(a, b int) bool {
			return discovered[i].SourceTriples[a].Weight > discovered[i].SourceTriples[b].Weight
		})
	}
}

// marginalizeG computes per-service-mode and per-object-mode weights for a fixed
// action mode index j. For the core tensor G[s][a][o]:
//
//	svcWeight[s] = sum_o |G[s][j][o]|
//	objWeight[o] = sum_s |G[s][j][o]|
func marginalizeG(G [][][]float64, actionIdx int) (svcWeights, objWeights []float64) {
	if len(G) == 0 {
		return nil, nil
	}
	rankS := len(G)
	rankA := 0
	rankO := 0
	if len(G[0]) > 0 {
		rankA = len(G[0])
		if len(G[0][0]) > 0 {
			rankO = len(G[0][0])
		}
	}
	if actionIdx < 0 || actionIdx >= rankA {
		return nil, nil
	}

	svcWeights = make([]float64, rankS)
	objWeights = make([]float64, rankO)

	for s := 0; s < rankS; s++ {
		for o := 0; o < rankO; o++ {
			v := math.Abs(G[s][actionIdx][o])
			svcWeights[s] += v
			objWeights[o] += v
		}
	}
	return svcWeights, objWeights
}

// projectToRawWeights multiplies latent-mode weights back through a factor matrix
// to get per-raw-dimension weights. U is (rawDim × latentDim), weights has length
// latentDim. Result has length rawDim.
//
// Uses signed projection to preserve orthogonality of Tucker factor matrices.
func projectToRawWeights(modeWeights []float64, U [][]float64) []float64 {
	if len(U) == 0 || len(modeWeights) == 0 {
		return nil
	}
	raw := make([]float64, len(U))
	for i, row := range U {
		for l := 0; l < len(row) && l < len(modeWeights); l++ {
			raw[i] += row[l] * modeWeights[l]
		}
	}
	return raw
}

// projectToRawWeightsAbs is the absolute-value variant of projectToRawWeights.
// Use ONLY for display/naming/ranking contexts where we need magnitude-based
// ordering rather than signed orthogonal projection.
func projectToRawWeightsAbs(modeWeights []float64, U [][]float64) []float64 {
	if len(U) == 0 || len(modeWeights) == 0 {
		return nil
	}
	raw := make([]float64, len(U))
	for i, row := range U {
		for l := 0; l < len(row) && l < len(modeWeights); l++ {
			raw[i] += math.Abs(row[l]) * modeWeights[l]
		}
	}
	return raw
}

// topLoadings returns the top n names by absolute value of the corresponding
// weight in vec. Names and vec must be aligned by index.
func topLoadings(vec []float64, names []string, n int) []string {
	if len(vec) == 0 || len(names) == 0 || n <= 0 {
		return nil
	}

	type entry struct {
		name string
		val  float64
	}
	entries := make([]entry, 0, len(vec))
	for i := 0; i < len(vec) && i < len(names); i++ {
		entries = append(entries, entry{names[i], math.Abs(vec[i])})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].val > entries[j].val
	})

	if n > len(entries) {
		n = len(entries)
	}
	result := make([]string, n)
	for i := 0; i < n; i++ {
		result[i] = entries[i].name
	}
	return result
}

// entropyFromWeights computes normalized Shannon entropy of a weight vector.
// Returns 0.0 for a concentrated (single-element) distribution and 1.0 for
// uniform. Empty or all-zero vectors return 0.0.
func entropyFromWeights(weights []float64) float64 {
	n := len(weights)
	if n <= 1 {
		return 0.0
	}

	total := 0.0
	for _, w := range weights {
		total += math.Abs(w)
	}
	if total == 0 {
		return 0.0
	}

	entropy := 0.0
	for _, w := range weights {
		p := math.Abs(w) / total
		if p > 0 {
			entropy -= p * math.Log(p)
		}
	}

	maxEntropy := math.Log(float64(n))
	if maxEntropy == 0 {
		return 0.0
	}
	return entropy / maxEntropy
}

// classifyObjects picks the top n objects by weight and classifies them as
// input or output based on their roles in the triple set.
func classifyObjects(objectWeights []float64, triples *TripleSet, n int) (inputs, outputs []string) {
	if len(objectWeights) == 0 || triples == nil {
		return nil, nil
	}

	topObjs := topLoadings(objectWeights, triples.Objects, n)

	// Build role sets from triples
	isInput := make(map[string]bool)
	isOutput := make(map[string]bool)
	for _, t := range triples.Triples {
		if t.Input != "" {
			isInput[t.Input] = true
		}
		if t.Output != "" {
			isOutput[t.Output] = true
		}
	}

	for _, obj := range topObjs {
		if isInput[obj] && !isOutput[obj] {
			inputs = append(inputs, obj)
		} else if isOutput[obj] {
			outputs = append(outputs, obj)
		} else {
			// Ambiguous — default to input
			inputs = append(inputs, obj)
		}
	}
	return inputs, outputs
}

// extractColumn extracts column j from a row-major 2D matrix.
func extractColumn(matrix [][]float64, j int) []float64 {
	col := make([]float64, len(matrix))
	for i, row := range matrix {
		if j < len(row) {
			col[i] = row[j]
		}
	}
	return col
}

// projectDependencies maps cross-service edges into latent coordinate
// dependencies. For each edge, it finds the dominant latent action mode for
// the source and target service and creates a dependency between them.
func projectDependencies(crossEdges []FlowEdge, tucker *TuckerResult, triples *TripleSet, discovered []DiscoveredCoordinate) []DependencySpec {
	if len(crossEdges) == 0 || len(discovered) == 0 {
		return nil
	}

	// Map each raw service to its dominant latent coordinate (highest serviceWeight)
	svcIdx := indexMap(triples.Services)
	svcToCoord := make(map[string]string) // service name → discovered coord name
	for _, dc := range discovered {
		for si, w := range dc.ServiceWeights {
			svc := ""
			if si < len(triples.Services) {
				svc = triples.Services[si]
			}
			if svc == "" {
				continue
			}
			// Check if this coordinate has the highest weight for this service
			bestWeight := 0.0
			if existing, ok := svcToCoord[svc]; ok {
				// Find the weight of the existing best
				for _, d2 := range discovered {
					if d2.CoordinateSpec.Name == existing {
						idx := svcIdx[svc]
						if idx < len(d2.ServiceWeights) {
							bestWeight = d2.ServiceWeights[idx]
						}
						break
					}
				}
			}
			if w > bestWeight {
				svcToCoord[svc] = dc.CoordinateSpec.Name
			}
		}
	}

	// Aggregate cross-service edges into latent coordinate dependencies
	type depKey struct{ from, to string }
	depStrength := make(map[depKey]float64)

	for _, e := range crossEdges {
		fromCoord := svcToCoord[e.FromID]
		toCoord := svcToCoord[e.ToID]
		if fromCoord == "" || toCoord == "" || fromCoord == toCoord {
			continue
		}
		depStrength[depKey{fromCoord, toCoord}] += e.Confidence
	}

	var deps []DependencySpec
	for dk, strength := range depStrength {
		deps = append(deps, DependencySpec{
			From:      dk.from,
			To:        dk.to,
			Hard:      strength >= 3.0,
			Strength:  round4(clamp(strength*3.0, 3.0, 20.0)),
			Rationale: "Projected from cross-service data flow through Tucker latent space",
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

// buildDiscoveredCouplings computes synergy couplings between discovered
// coordinates by measuring shared structure in the core tensor G.
// coupling(j1,j2) = sum_{s,o} |G[s][j1][o] * G[s][j2][o]|
// objectNames maps raw object indices to names (from triples.Objects).
func buildDiscoveredCouplings(discovered []DiscoveredCoordinate, tucker *TuckerResult, objectNames ...[]string) []CouplingSpec {
	if tucker == nil || len(tucker.G) == 0 || len(discovered) < 2 {
		return nil
	}

	G := tucker.G
	rankS := len(G)

	// Prefer Tucker-attached object names (from the normalized/compressed tensor)
	// over the variadic parameter (which may be raw unnormalized triple names).
	var objNames []string
	if len(tucker.ObjectNames) > 0 {
		objNames = tucker.ObjectNames
	} else if len(objectNames) > 0 {
		objNames = objectNames[0]
	}

	var couplings []CouplingSpec

	for i := 0; i < len(discovered); i++ {
		j1 := discovered[i].LatentIndex
		for k := i + 1; k < len(discovered); k++ {
			j2 := discovered[k].LatentIndex

			// Check bounds
			if j1 >= len(G[0]) || j2 >= len(G[0]) {
				continue
			}

			// Compute coupling strength
			strength := 0.0
			for s := 0; s < rankS; s++ {
				for o := 0; o < len(G[s][j1]) && o < len(G[s][j2]); o++ {
					strength += math.Abs(G[s][j1][o] * G[s][j2][o])
				}
			}

			if strength > 0.1 {
				// Collect shared objects: latent object indices where both modes have significant mass
				var sharedObjs []string
				if tucker.UO != nil {
					objContrib := make(map[int]float64) // latent object index → product magnitude
					for s := 0; s < rankS; s++ {
						for o := 0; o < len(G[s][j1]) && o < len(G[s][j2]); o++ {
							prod := math.Abs(G[s][j1][o] * G[s][j2][o])
							if prod > 0.05 {
								objContrib[o] += prod
							}
						}
					}
					// Map latent object indices back to raw object names via max |U_O[raw_o][o']|
					seen := make(map[string]bool)
					for latentO := range objContrib {
						bestRawIdx := -1
						bestVal := 0.0
						for rawO, row := range tucker.UO {
							if latentO < len(row) && math.Abs(row[latentO]) > bestVal {
								bestVal = math.Abs(row[latentO])
								bestRawIdx = rawO
							}
						}
						if bestRawIdx >= 0 && bestVal > 0.1 {
							name := fmt.Sprintf("obj_%d", bestRawIdx)
							if bestRawIdx < len(objNames) {
								name = objNames[bestRawIdx]
							}
							// Filter out low-quality object names (fragments, single stopwords)
							if len(name) < 4 || isSharedObjectNoise(name) {
								continue
							}
							if !seen[name] {
								seen[name] = true
								sharedObjs = append(sharedObjs, name)
							}
						}
					}
					sort.Strings(sharedObjs)
				}

				couplings = append(couplings, CouplingSpec{
					Type:          "synergy",
					Coordinates:   []string{discovered[i].CoordinateSpec.Name, discovered[k].CoordinateSpec.Name},
					Strength:      round4(clamp(strength*5.0, 1.0, 8.0)),
					Description:   "Tucker core tensor shared structure between latent modes",
					SharedObjects: sharedObjs,
				})
			}
		}
	}

	sort.Slice(couplings, func(i, j int) bool {
		return couplings[i].Description < couplings[j].Description
	})
	return couplings
}

// isSharedObjectNoise returns true for object names that are too generic or
// fragmentary to serve as meaningful interface contract identifiers.
func isSharedObjectNoise(name string) bool {
	// Single-token stopwords and very generic terms
	noise := map[string]bool{
		"third": true, "feeds": true, "controls": true,
		"relationship": true, "data": true, "system": true,
		"service": true, "output": true, "input": true,
	}
	if noise[name] {
		return true
	}
	// Objects containing verb conjugation fragments (decisions_are_ad, generates_audit)
	parts := strings.Split(name, "_")
	verbFragments := map[string]bool{
		"are": true, "is": true, "was": true, "were": true,
		"has": true, "have": true, "had": true, "does": true,
		"generates": true, "produces": true, "creates": true,
	}
	if len(parts) >= 2 {
		// Check if first token is a verb form (verb_noun pattern from sentence)
		if verbFragments[parts[0]] {
			return true
		}
		// Check if any middle token is a copula/auxiliary
		for _, p := range parts[1 : len(parts)-1] {
			if verbFragments[p] {
				return true
			}
		}
	}
	return false
}

// signedCoordName generates a coordinate name from the top-2 action loadings.
// Same-sign loadings → "detect_evaluate" (co-occurring actions).
// Opposite-sign loadings → "detect_vs_evaluate" (trading-off actions).
// Single action fallback → "detect".
func signedCoordName(loadings []float64, names []string) string {
	if len(loadings) == 0 || len(names) == 0 {
		return "coord"
	}

	type entry struct {
		name string
		val  float64
	}
	entries := make([]entry, 0, len(loadings))
	for i := 0; i < len(loadings) && i < len(names); i++ {
		entries = append(entries, entry{names[i], loadings[i]})
	}
	sort.Slice(entries, func(i, j int) bool {
		return math.Abs(entries[i].val) > math.Abs(entries[j].val)
	})

	if len(entries) == 1 || math.Abs(entries[1].val) < 0.05 {
		return entries[0].name
	}

	// Top-2: check sign relationship
	if (entries[0].val > 0) != (entries[1].val > 0) {
		// Opposite signs: trading off
		return entries[0].name + "_vs_" + entries[1].name
	}
	// Same signs: co-occurring
	return entries[0].name + "_" + entries[1].name
}

// deduplicateCoordNames ensures no two coordinates share the same name.
// If duplicates exist, appends top object name from abs-projected weights.
func deduplicateCoordNames(discovered []DiscoveredCoordinate, triples *TripleSet) {
	nameCount := make(map[string]int)
	for _, dc := range discovered {
		nameCount[dc.Name]++
	}

	for i := range discovered {
		if nameCount[discovered[i].Name] <= 1 {
			continue
		}
		// Disambiguation: append top object
		topObj := topLoadings(discovered[i].ObjectWeights, triples.Objects, 1)
		if len(topObj) > 0 {
			discovered[i].Name = discovered[i].Name + "_" + topObj[0]
			discovered[i].CoordinateSpec.Name = discovered[i].Name
		}
	}
}

// discoveredToCoords extracts the embedded CoordinateSpec from each DiscoveredCoordinate.
func discoveredToCoords(d []DiscoveredCoordinate) []CoordinateSpec {
	coords := make([]CoordinateSpec, len(d))
	for i, dc := range d {
		coords[i] = dc.CoordinateSpec
	}
	return coords
}
