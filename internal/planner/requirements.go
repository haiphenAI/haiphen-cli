package planner

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// ============================================================================
// Effective Field Theory: Aggregation Levels
//
// The pipeline maps raw text through 6 levels of coarse-graining, each
// preserving structure from the level below while discarding irrelevant
// degrees of freedom. Category-theoretically, each level is a category
// (objects = items, morphisms = dependency edges) and each transition is
// a functor that preserves composition:
//
//   Level 0 (Triple)     — raw (Service, Action, Object) triples
//   Level 1 (Tensor)     — S×A×O tensor occupancy with confidence weights
//   Level 2 (Coordinate) — Tucker HOSVD latent coordinates (mass, damping)
//   Level 3 (Graph)      — Feature knowledge graph (4-tier hierarchy, typed edges)
//   Level 4 (Tool)       — Executable tool specifications with I/O schemas
//   Level 5 (Requirement)— Phased, auditable requirements document
//
// The functor chain F: Triple → Tensor → Coordinate → Graph → Tool → Requirement
// composes to give end-to-end provenance: every requirement traces back to the
// specific triples, tensor entries, Tucker weights, graph nodes, and tool specs
// that generated it.
// ============================================================================

// AggregationLevel represents a tier in the effective field theory.
type AggregationLevel int

const (
	LevelTriple      AggregationLevel = 0 // Raw (S, A, O) triples
	LevelTensor      AggregationLevel = 1 // Tensor occupancy + weights
	LevelCoordinate  AggregationLevel = 2 // Tucker latent coordinates
	LevelGraph       AggregationLevel = 3 // Feature knowledge graph
	LevelTool        AggregationLevel = 4 // Tool schema specs
	LevelRequirement AggregationLevel = 5 // Requirements doc items
)

// String returns the human-readable name for an aggregation level.
func (al AggregationLevel) String() string {
	switch al {
	case LevelTriple:
		return "triple"
	case LevelTensor:
		return "tensor"
	case LevelCoordinate:
		return "coordinate"
	case LevelGraph:
		return "graph"
	case LevelTool:
		return "tool"
	case LevelRequirement:
		return "requirement"
	default:
		return fmt.Sprintf("level_%d", int(al))
	}
}

// ---- Aggregation Schema (tunable per use case) ----

// AggregationSchema configures the coarse-graining at each level transition.
// Different schemas produce different requirement docs from the same input.
type AggregationSchema struct {
	Name        string                         `json:"name"`
	Description string                         `json:"description"`
	Version     string                         `json:"version"`
	Levels      map[AggregationLevel]LevelConfig `json:"levels"`
}

// LevelConfig controls the functor behavior at one level transition.
type LevelConfig struct {
	PruneThreshold float64 `json:"prune_threshold"` // cumulative score mass to keep (0-1)
	MergeThreshold float64 `json:"merge_threshold"` // similarity threshold for collapsing items
	WeightFloor    float64 `json:"weight_floor"`    // minimum weight to include
	MaxItems       int     `json:"max_items"`       // 0 = unlimited
}

// DefaultAggregationSchema returns the standard schema for software requirements.
func DefaultAggregationSchema() AggregationSchema {
	return AggregationSchema{
		Name:        "default",
		Description: "Standard software requirements aggregation",
		Version:     "1.0",
		Levels: map[AggregationLevel]LevelConfig{
			LevelTriple:      {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelTensor:      {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelCoordinate:  {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelGraph:       {PruneThreshold: 0.80, WeightFloor: 0.1},
			LevelTool:        {PruneThreshold: 0.80, WeightFloor: 0.1},
			LevelRequirement: {PruneThreshold: 0.80, WeightFloor: 0.0, MaxItems: 0},
		},
	}
}

// FinanceAggregationSchema returns a schema tuned for finance/compliance use cases.
// Tighter pruning, higher weight floors (only high-confidence items survive).
func FinanceAggregationSchema() AggregationSchema {
	return AggregationSchema{
		Name:        "finance",
		Description: "Finance/compliance requirements — higher confidence thresholds",
		Version:     "1.0",
		Levels: map[AggregationLevel]LevelConfig{
			LevelTriple:      {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelTensor:      {PruneThreshold: 0.95, WeightFloor: 0.0},
			LevelCoordinate:  {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelGraph:       {PruneThreshold: 0.70, WeightFloor: 0.2},
			LevelTool:        {PruneThreshold: 0.70, WeightFloor: 0.2},
			LevelRequirement: {PruneThreshold: 0.70, WeightFloor: 0.1, MaxItems: 50},
		},
	}
}

// MinimalAggregationSchema returns an aggressive schema — MVP only.
func MinimalAggregationSchema() AggregationSchema {
	return AggregationSchema{
		Name:        "minimal",
		Description: "Minimal viable requirements — aggressive pruning",
		Version:     "1.0",
		Levels: map[AggregationLevel]LevelConfig{
			LevelTriple:      {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelTensor:      {PruneThreshold: 0.90, WeightFloor: 0.0},
			LevelCoordinate:  {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelGraph:       {PruneThreshold: 0.50, WeightFloor: 0.3},
			LevelTool:        {PruneThreshold: 0.50, WeightFloor: 0.3},
			LevelRequirement: {PruneThreshold: 0.50, WeightFloor: 0.2, MaxItems: 25},
		},
	}
}

// DelegationAggregationSchema returns a schema tuned for agent delegation briefs.
// Tighter pruning and smaller item caps for context-window-friendly output.
func DelegationAggregationSchema() AggregationSchema {
	return AggregationSchema{
		Name:        "delegation",
		Description: "Delegation briefs — tight pruning for agent consumption",
		Version:     "1.0",
		Levels: map[AggregationLevel]LevelConfig{
			LevelTriple:      {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelTensor:      {PruneThreshold: 0.95, WeightFloor: 0.0},
			LevelCoordinate:  {PruneThreshold: 1.0, WeightFloor: 0.0},
			LevelGraph:       {PruneThreshold: 0.60, WeightFloor: 0.25},
			LevelTool:        {PruneThreshold: 0.60, WeightFloor: 0.25},
			LevelRequirement: {PruneThreshold: 0.60, WeightFloor: 0.15, MaxItems: 30},
		},
	}
}

// LookupSchema returns the schema by name, defaulting to "default".
func LookupSchema(name string) AggregationSchema {
	switch strings.ToLower(name) {
	case "finance":
		return FinanceAggregationSchema()
	case "minimal", "mvp":
		return MinimalAggregationSchema()
	case "delegation":
		return DelegationAggregationSchema()
	default:
		return DefaultAggregationSchema()
	}
}

// ---- Tool Specifications (Level 4) ----

// ToolType classifies the execution primitive.
type ToolType string

const (
	ToolCLI       ToolType = "cli"       // Shell command
	ToolAPI       ToolType = "api"       // HTTP API endpoint
	ToolWebhook   ToolType = "webhook"   // Event handler registration
	ToolDeploy    ToolType = "deploy"    // Cloud deployment
	ToolComposite ToolType = "composite" // Aggregate of multiple tools
)

// assetToToolType maps feature asset types to tool types.
var assetToToolType = map[AssetType]ToolType{
	AssetCLICommand:   ToolCLI,
	AssetAPIEndpoint:  ToolAPI,
	AssetWebhookEvent: ToolWebhook,
	AssetCloudDeploy:  ToolDeploy,
	AssetFeature:      ToolComposite,
	AssetStep:         ToolComposite,
	AssetUseCase:      ToolComposite,
}

// ToolParam describes an input or output parameter of a tool.
type ToolParam struct {
	Name     string `json:"name"`
	Type     string `json:"type"` // string, number, boolean, object, array
	Required bool   `json:"required"`
}

// ToolSpec maps a feature to an executable tool invocation.
// This is the Level 4 object in the functor chain.
type ToolSpec struct {
	Name        string    `json:"name"`
	Description string    `json:"description"`
	ToolType    ToolType  `json:"tool_type"`
	Invocation  string    `json:"invocation,omitempty"`  // CLI command, HTTP method+path, event name
	Tier        int       `json:"tier"`                  // Graph hierarchy tier (0-3)
	Score       float64   `json:"score"`
	Inputs      []ToolParam `json:"inputs,omitempty"`
	Outputs     []ToolParam `json:"outputs,omitempty"`
	DependsOn   []string  `json:"depends_on,omitempty"`  // Tool names this depends on
}

// qualifyGenericName prefixes a generic single-word identifier with the service
// name to avoid ambiguous names like "Analyze" or "Build" in multi-service outputs.
func qualifyGenericName(identifier, service string) string {
	if service == "" || strings.Contains(identifier, " ") || strings.Contains(identifier, "_") || strings.Contains(identifier, "-") || strings.Contains(identifier, "/") {
		return identifier
	}
	// Only qualify short single-word identifiers (likely generic step names)
	if len(identifier) <= 20 {
		return service + ": " + identifier
	}
	return identifier
}

// FeatureToToolSpec converts a scored feature into a tool specification.
// If fg is non-nil, dependency edges from the graph populate DependsOn.
func FeatureToToolSpec(sf *ScoredFeature, fg *FeatureGraph) ToolSpec {
	tt := assetToToolType[sf.AssetType]

	name := sf.Identifier
	if sf.AssetType == AssetStep || sf.AssetType == AssetFeature {
		name = qualifyGenericName(name, sf.Service)
	}

	ts := ToolSpec{
		Name:        name,
		Description: sf.Detail,
		ToolType:    tt,
		Tier:        tierOrder[sf.AssetType],
		Score:       sf.Score,
	}

	// Derive invocation from asset type
	switch sf.AssetType {
	case AssetCLICommand:
		ts.Invocation = sf.Identifier
		ts.Inputs = parseCLIParams(sf.Identifier)
	case AssetAPIEndpoint:
		ts.Invocation = sf.Identifier
		ts.Inputs, ts.Outputs = parseAPIParams(sf.Detail)
	case AssetWebhookEvent:
		ts.Invocation = sf.Identifier
		ts.Outputs = []ToolParam{{Name: "event_payload", Type: "object", Required: true}}
	case AssetCloudDeploy:
		ts.Invocation = sf.Identifier
	}

	// Populate dependencies from graph edges
	if fg != nil {
		key := tupleKey(sf)
		if nodeID, ok := fg.nodeByTuple[key]; ok {
			edges := fg.Store.EdgesFrom(nodeID)
			for _, e := range edges {
				if e.EdgeType == EdgeRequires {
					if dep := fg.tupleByNode[e.TargetID]; dep != nil {
						ts.DependsOn = append(ts.DependsOn, dep.Identifier)
					}
				}
			}
		}
	}

	return ts
}

// parseCLIParams extracts parameters from a CLI command string.
func parseCLIParams(cmd string) []ToolParam {
	var params []ToolParam
	parts := strings.Fields(cmd)
	for _, p := range parts {
		if strings.HasPrefix(p, "--") {
			name := strings.TrimPrefix(p, "--")
			if eqIdx := strings.IndexByte(name, '='); eqIdx > 0 {
				name = name[:eqIdx]
			}
			params = append(params, ToolParam{Name: name, Type: "string", Required: false})
		}
	}
	return params
}

// parseAPIParams extracts input/output parameters from an API snippet.
// Tries structured curl body parsing first; falls back to generic heuristics.
func parseAPIParams(detail string) (inputs, outputs []ToolParam) {
	// Try structured curl parsing first
	if body := ParseCurlBody(detail); body != "" {
		inputs = InferJSONFieldTypes(body)
		if inputs != nil {
			for i := range inputs {
				inputs[i].Required = true
			}
			outputs = append(outputs, ToolParam{Name: "response", Type: "object"})
			return
		}
	}
	// Fallback: existing behavior for non-curl detail strings
	lower := strings.ToLower(detail)
	if strings.Contains(lower, "post") || strings.Contains(lower, "put") {
		inputs = append(inputs, ToolParam{Name: "request_body", Type: "object", Required: true})
	}
	outputs = append(outputs, ToolParam{Name: "response", Type: "object", Required: true})
	return
}

// ---- Provenance Chain (traces items through all levels) ----

// ProvenanceChain traces an item back through all aggregation levels.
// Each non-nil reference is a waypoint in the functor chain.
type ProvenanceChain struct {
	Level         AggregationLevel `json:"level"`
	TripleRef     *TripleRef       `json:"triple,omitempty"`
	TensorRef     *TensorRef       `json:"tensor,omitempty"`
	CoordinateRef *CoordinateRef   `json:"coordinate,omitempty"`
	GraphRef      *GraphRef        `json:"graph,omitempty"`
	ToolRef       *ToolRef         `json:"tool,omitempty"`
}

// TripleRef references a specific (service, action, object) triple.
type TripleRef struct {
	Service string  `json:"service"`
	Action  string  `json:"action"`
	Object  string  `json:"object"`
	Weight  float64 `json:"weight"`
}

// TensorRef references a cell in the S×A×O tensor.
type TensorRef struct {
	ServiceIdx int     `json:"service_idx"`
	ActionIdx  int     `json:"action_idx"`
	ObjectIdx  int     `json:"object_idx"`
	Value      float64 `json:"value"`
}

// CoordinateRef references a Tucker-derived latent coordinate.
type CoordinateRef struct {
	Name          string  `json:"name"`
	LatentIndex   int     `json:"latent_index"`
	ServiceWeight float64 `json:"service_weight"`
	ActionLoading float64 `json:"action_loading"`
	Mass          float64 `json:"mass"`
	Damping       float64 `json:"damping"`
}

// GraphRef references a node in the feature knowledge graph.
type GraphRef struct {
	NodeID   string  `json:"node_id"`
	NodeType string  `json:"node_type"`
	Tier     int     `json:"tier"`
	Score    float64 `json:"score"`
}

// ToolRef references a tool specification.
type ToolRef struct {
	ToolName string   `json:"tool_name"`
	ToolType ToolType `json:"tool_type"`
}

// BuildProvenanceChain traces a scored feature back through all aggregation levels.
func BuildProvenanceChain(
	sf *ScoredFeature,
	coordName string,
	dc *DiscoveredCoordinate,
	tensor *Tensor3,
	fg *FeatureGraph,
	ts *ToolSpec,
) ProvenanceChain {
	pc := ProvenanceChain{Level: LevelRequirement}

	// Level 0: Triple ref — find best matching triple via service+verb
	if dc != nil {
		for _, st := range dc.SourceTriples {
			if st.Service == sf.Service && st.Action == sf.Verb {
				obj := st.Input
				if st.Output != "" {
					obj = st.Output
				}
				pc.TripleRef = &TripleRef{
					Service: st.Service,
					Action:  st.Action,
					Object:  obj,
					Weight:  st.Weight,
				}
				break
			}
		}
		// Fallback: use service match alone
		if pc.TripleRef == nil {
			for _, st := range dc.SourceTriples {
				if st.Service == sf.Service {
					obj := st.Input
					if st.Output != "" {
						obj = st.Output
					}
					pc.TripleRef = &TripleRef{
						Service: st.Service,
						Action:  st.Action,
						Object:  obj,
						Weight:  st.Weight,
					}
					break
				}
			}
		}
	}

	// Level 1: Tensor ref — find the tensor cell
	if tensor != nil && pc.TripleRef != nil {
		svcIdx := indexMap(tensor.Services)
		actIdx := indexMap(tensor.Actions)
		objIdx := indexMap(tensor.Objects)

		si, hasSvc := svcIdx[pc.TripleRef.Service]
		ai, hasAct := actIdx[pc.TripleRef.Action]
		oi, hasObj := objIdx[pc.TripleRef.Object]

		if hasSvc && hasAct && hasObj {
			idx := si*tensor.DimA*tensor.DimO + ai*tensor.DimO + oi
			val := 0.0
			if idx >= 0 && idx < len(tensor.Data) {
				val = tensor.Data[idx]
			}
			pc.TensorRef = &TensorRef{
				ServiceIdx: si,
				ActionIdx:  ai,
				ObjectIdx:  oi,
				Value:      val,
			}
		}
	}

	// Level 2: Coordinate ref
	if dc != nil {
		svcIdx := 0
		svcWeight := 0.0
		actIdx := 0
		actLoading := 0.0

		if tensor != nil {
			sidx := indexMap(tensor.Services)
			aidx := indexMap(tensor.Actions)
			if si, ok := sidx[sf.Service]; ok && si < len(dc.ServiceWeights) {
				svcIdx = si
				svcWeight = dc.ServiceWeights[si]
			}
			if ai, ok := aidx[sf.Verb]; ok && ai < len(dc.ActionLoadings) {
				actIdx = ai
				actLoading = dc.ActionLoadings[ai]
			}
		}
		_ = svcIdx
		_ = actIdx

		pc.CoordinateRef = &CoordinateRef{
			Name:          coordName,
			LatentIndex:   dc.LatentIndex,
			ServiceWeight: round4(svcWeight),
			ActionLoading: round4(actLoading),
			Mass:          dc.Mass,
			Damping:       dc.Damping,
		}
	}

	// Level 3: Graph ref
	if fg != nil {
		key := tupleKey(sf)
		if nodeID, ok := fg.nodeByTuple[key]; ok {
			node := fg.Store.GetNode(nodeID)
			if node != nil {
				pc.GraphRef = &GraphRef{
					NodeID:   nodeID,
					NodeType: string(node.NodeType),
					Tier:     tierOrder[sf.AssetType],
					Score:    sf.Score,
				}
			}
		}
	}

	// Level 4: Tool ref
	if ts != nil {
		pc.ToolRef = &ToolRef{
			ToolName: ts.Name,
			ToolType: ts.ToolType,
		}
	}

	return pc
}

// ---- Requirements Document (Level 5) ----

// RequirementsDoc is the complete output with full provenance at every level.
// This is the terminal object in the functor chain.
type RequirementsDoc struct {
	Schema      AggregationSchema         `json:"schema"`
	Metadata    RequirementsMetadata       `json:"metadata"`
	Coordinates []CoordinateRequirement    `json:"coordinates"`
	Phases      []PhaseRequirement         `json:"phases,omitempty"`
	Couplings   []CouplingSpec             `json:"couplings,omitempty"`
	Provenance  ProvenanceSummary          `json:"provenance"`
}

// RequirementsMetadata captures pipeline-level statistics.
type RequirementsMetadata struct {
	Name              string  `json:"name"`
	GeneratedAt       string  `json:"generated_at"`
	SchemaVersion     string  `json:"schema_version"`
	TensorDimensions  [3]int  `json:"tensor_dimensions"`
	TensorDensity     float64 `json:"tensor_density"`
	ExplainedVariance float64 `json:"explained_variance,omitempty"`
	TotalAction       float64 `json:"total_action,omitempty"`
}

// CoordinateRequirement groups all requirements for one latent coordinate.
type CoordinateRequirement struct {
	Name         string           `json:"name"`
	DisplayName  string           `json:"display_name"`
	Mass         float64          `json:"mass"`
	Damping      float64          `json:"damping"`
	GraphMetrics *GraphMetrics    `json:"graph_metrics,omitempty"`
	Tools        []ToolSpec       `json:"tools"`
	Items        []RequirementItem `json:"items"`
}

// EffortSignal captures coordinate mass and peak solver force for sizing.
type EffortSignal struct {
	Mass  float64 `json:"mass"`
	Force float64 `json:"force"`
}

// RequirementItem is a single actionable requirement with full provenance.
type RequirementItem struct {
	ID                 string          `json:"id"`
	Title              string          `json:"title"`
	Description        string          `json:"description"`
	Tier               int             `json:"tier"`       // 0-3 from graph hierarchy
	AssetType          string          `json:"asset_type"`
	Score              float64         `json:"score"`
	Provenance         ProvenanceChain `json:"provenance"`
	DependsOn          []string        `json:"depends_on,omitempty"`
	MVPPath            []string        `json:"mvp_path,omitempty"`            // for products: backward requires chain
	AcceptanceCriteria     string          `json:"acceptance_criteria,omitempty"`      // from UseCaseMeta.Problem or derived from graph
	VerificationCriteria   string          `json:"verification_criteria,omitempty"`    // Given/When/Then derived from asset type + I/O
	Inputs             []ToolParam     `json:"inputs,omitempty"`              // I/O from ToolSpec (CLI parsing, API parsing, or tensor derivation)
	Outputs            []ToolParam     `json:"outputs,omitempty"`
	Invocation         string          `json:"invocation,omitempty"`          // execution hint (CLI command, API path, or derived pattern)
	Category           string          `json:"category,omitempty"`            // from MissionLens.Eyebrow
	Solution           string          `json:"solution,omitempty"`            // from UseCaseMeta.Solution
	MVPComposition     map[string]int  `json:"mvp_composition,omitempty"`    // tier label → count
	IntegrationObjects []string        `json:"integration_objects,omitempty"` // shared objects from couplings
	EffortSignal       *EffortSignal   `json:"effort_signal,omitempty"`      // mass + peak force
}

// PhaseRequirement maps solver phases to coordinate progress.
type PhaseRequirement struct {
	Phase       int                `json:"phase"`
	TimeRange   [2]float64         `json:"time_range"`
	PhaseType   string             `json:"phase_type,omitempty"`  // explore, plan, implement, verify
	Guidance    string             `json:"guidance,omitempty"`
	Coordinates []PhaseCoordinate  `json:"coordinates"`
}

// PhaseCoordinate tracks one coordinate's progress in a phase.
type PhaseCoordinate struct {
	Name      string  `json:"name"`
	Start     float64 `json:"start"`
	End       float64 `json:"end"`
	Delta     float64 `json:"delta"`
	Force     float64 `json:"force"`
	ItemCount int     `json:"item_count"` // requirements active in this phase
}

// ProvenanceSummary is the audit trail summary — counts at each level.
type ProvenanceSummary struct {
	TripleCount         int     `json:"triple_count"`
	TensorNonzeros      int     `json:"tensor_nonzeros"`
	CoordinateCount     int     `json:"coordinate_count"`
	GraphNodeCount      int     `json:"graph_node_count"`
	GraphEdgeCount      int     `json:"graph_edge_count"`
	ToolCount           int     `json:"tool_count"`
	RequirementCount    int     `json:"requirement_count"`
	SignalFidelity      float64 `json:"signal_fidelity"`       // estimated % of signal preserved
	ReconstructionError float64 `json:"reconstruction_error"`  // ||T - T̂||_F / ||T||_F (0 if not computed)
}

// ---- Builder: the composed functor ----

// BuildRequirementsDoc constructs a full requirements doc by composing
// the functor chain: PlanResult → ToolSpecs → RequirementItems → Doc.
//
// This is F = F_req ∘ F_tool ∘ F_graph ∘ F_coord ∘ F_tensor ∘ F_triple
// applied to the PlanResult.
func BuildRequirementsDoc(result *PlanResult, schema AggregationSchema) *RequirementsDoc {
	if result == nil {
		return &RequirementsDoc{Schema: schema}
	}

	doc := &RequirementsDoc{
		Schema: schema,
		Metadata: RequirementsMetadata{
			Name:          result.ProblemSpec["name"].(string),
			GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
			SchemaVersion: schema.Version,
		},
	}

	// Populate tensor metadata
	if result.Tensor != nil {
		doc.Metadata.TensorDimensions = [3]int{
			result.Tensor.DimS,
			result.Tensor.DimA,
			result.Tensor.DimO,
		}
		doc.Metadata.TensorDensity = round4(result.Tensor.Density())
	}

	// Propagate couplings with SharedObjects
	doc.Couplings = result.Couplings

	// Look up coordinate-level discovered data
	dcByName := make(map[string]*DiscoveredCoordinate)
	for i := range result.DiscoveredCoordinates {
		dcByName[result.DiscoveredCoordinates[i].Name] = &result.DiscoveredCoordinates[i]
	}

	// Graph-level config
	graphCfg := schema.Levels[LevelGraph]
	toolCfg := schema.Levels[LevelTool]
	reqCfg := schema.Levels[LevelRequirement]

	totalGraphNodes := 0
	totalGraphEdges := 0
	totalTools := 0
	totalReqs := 0

	// Build per-coordinate requirements
	for _, coord := range result.Coordinates {
		cr := CoordinateRequirement{
			Name:        coord.Name,
			DisplayName: coord.Name,
			Mass:        coord.Mass,
			Damping:     coord.Damping,
		}

		// Use display name from feature registry
		var cf *CoordinateFeatures
		if result.CoordinateFeatures != nil {
			cf = result.CoordinateFeatures[coord.Name]
			if cf != nil && cf.DisplayName != "" {
				cr.DisplayName = cf.DisplayName
			}
		}

		// Graph metrics
		var fg *FeatureGraph
		if result.FeatureGraphs != nil {
			fg = result.FeatureGraphs[coord.Name]
			if fg != nil {
				metrics := fg.ComputeMetrics()
				cr.GraphMetrics = &metrics
				totalGraphNodes += metrics.NodeCount
				totalGraphEdges += metrics.EdgeCount
			}
		}

		// Get discovered coordinate for provenance
		dc := dcByName[coord.Name]

		// F_tool: ScoredFeature → ToolSpec
		// F_req:  ScoredFeature + ToolSpec → RequirementItem
		if cf != nil {
			scored := applySchemaFilter(cf.Scored, graphCfg, toolCfg)

			for i, sf := range scored {
				// Level 4: ToolSpec (with tensor fallback for I/O)
				ts := FeatureToToolSpecWithTensor(&sf, fg, dc, result.Tensor)

				// Apply tool-level pruning
				if ts.Score < toolCfg.WeightFloor {
					continue
				}

				cr.Tools = append(cr.Tools, ts)
				totalTools++

				// Level 5: RequirementItem
				provenance := BuildProvenanceChain(&sf, coord.Name, dc, result.Tensor, fg, &ts)

				itemTitle := sf.Identifier
				if sf.AssetType == AssetStep || sf.AssetType == AssetFeature {
					itemTitle = qualifyGenericName(itemTitle, sf.Service)
				}

				item := RequirementItem{
					ID:          fmt.Sprintf("%s-%d", coord.Name, i),
					Title:       itemTitle,
					Description: sf.Detail,
					Tier:        tierOrder[sf.AssetType],
					AssetType:   string(sf.AssetType),
					Score:       sf.Score,
					Provenance:  provenance,
					DependsOn:   ts.DependsOn,
					Inputs:      ts.Inputs,
					Outputs:     ts.Outputs,
					Invocation:  ts.Invocation,
				}

				// MVP path + composition for products
				if sf.AssetType == AssetUseCase && fg != nil {
					key := tupleKey(&sf)
					if nodeID, ok := fg.nodeByTuple[key]; ok {
						path := fg.MVPPath(nodeID)
						comp := make(map[string]int)
						for _, n := range path {
							item.MVPPath = append(item.MVPPath, n.Label)
							comp[mvpTierLabel(nodeTypeTier(n.NodeType))]++
						}
						if len(comp) > 0 {
							item.MVPComposition = comp
						}
					}
				}

				// Acceptance criteria + solution from use case metadata
				if sf.AssetType == AssetUseCase && result.UseCaseMetadata != nil {
					for _, ucm := range result.UseCaseMetadata {
						if ucm.Title == sf.Identifier && ucm.Service == sf.Service {
							item.AcceptanceCriteria = ucm.Problem
							if ucm.Solution != "" {
								item.Solution = ucm.Solution
							}
							break
						}
					}
				}

				// Acceptance criteria for features/steps: derive from dependent use cases
				if (sf.AssetType == AssetFeature || sf.AssetType == AssetStep) && fg != nil {
					item.AcceptanceCriteria = deriveFeatureAcceptance(&sf, fg, result.UseCaseMetadata)
				}

				// Service category from MissionLens.Eyebrow
				if result.ServiceMetadata != nil {
					if sm, ok := result.ServiceMetadata[sf.Service]; ok && sm.Eyebrow != "" {
						item.Category = sm.Eyebrow
					}
				}

				// Integration contracts from CouplingSpec shared objects
				if sf.AssetType == AssetUseCase && len(result.Couplings) > 0 {
					seen := make(map[string]bool)
					for _, c := range result.Couplings {
						if len(c.SharedObjects) == 0 || len(c.Coordinates) < 2 {
							continue
						}
						if c.Coordinates[0] == coord.Name || c.Coordinates[1] == coord.Name {
							for _, obj := range c.SharedObjects {
								if !seen[obj] {
									seen[obj] = true
									item.IntegrationObjects = append(item.IntegrationObjects, obj)
								}
							}
						}
					}
					sort.Strings(item.IntegrationObjects)
				}

				// Verification criteria (derives from asset type + I/O + invocation)
				// Must run AFTER AcceptanceCriteria, Solution, and IntegrationObjects are set.
				item.VerificationCriteria = deriveVerificationCriteria(&item, &ts, result.UseCaseMetadata)

				// Effort signal from coordinate mass + solver trajectory peak force
				if sf.AssetType == AssetUseCase {
					es := &EffortSignal{Mass: coord.Mass}
					if result.Trajectory != nil {
						for _, phase := range result.Trajectory.Phases {
							if f, ok := phase.Forces[coord.Name]; ok && f > es.Force {
								es.Force = f
							}
						}
					}
					item.EffortSignal = es
				}

				cr.Items = append(cr.Items, item)
				totalReqs++
			}
		}

		// Apply max items limit
		if reqCfg.MaxItems > 0 && len(cr.Items) > reqCfg.MaxItems {
			cr.Items = cr.Items[:reqCfg.MaxItems]
		}

		doc.Coordinates = append(doc.Coordinates, cr)
	}

	// Provenance summary
	tripleCount := 0
	for _, dc := range result.DiscoveredCoordinates {
		tripleCount += len(dc.SourceTriples)
	}
	tensorNonzeros := 0
	if result.Tensor != nil {
		for _, v := range result.Tensor.Data {
			if v != 0 {
				tensorNonzeros++
			}
		}
	}

	// Signal fidelity estimate: what fraction of information survives each level
	// Compounded: fidelity ≈ ∏(items_out / items_in) across levels
	fidelity := estimateSignalFidelity(tripleCount, tensorNonzeros, len(result.DiscoveredCoordinates), totalGraphNodes, totalReqs)

	doc.Provenance = ProvenanceSummary{
		TripleCount:      tripleCount,
		TensorNonzeros:   tensorNonzeros,
		CoordinateCount:  len(result.DiscoveredCoordinates),
		GraphNodeCount:   totalGraphNodes,
		GraphEdgeCount:   totalGraphEdges,
		ToolCount:        totalTools,
		RequirementCount: totalReqs,
		SignalFidelity:   fidelity,
	}

	return doc
}

// applySchemaFilter applies pruning thresholds from the aggregation schema
// to a scored feature list. Returns the filtered list.
func applySchemaFilter(scored []ScoredFeature, graphCfg, toolCfg LevelConfig) []ScoredFeature {
	if len(scored) == 0 {
		return scored
	}

	// Apply weight floor from graph level
	var filtered []ScoredFeature
	for _, sf := range scored {
		if sf.Score >= graphCfg.WeightFloor {
			filtered = append(filtered, sf)
		}
	}

	if len(filtered) == 0 {
		return filtered
	}

	// Apply cumulative score pruning (graph level threshold)
	totalScore := 0.0
	for _, sf := range filtered {
		totalScore += sf.Score
	}
	if totalScore == 0 {
		return filtered
	}

	cumulative := 0.0
	cutoff := len(filtered)
	for i, sf := range filtered {
		cumulative += sf.Score
		if cumulative/totalScore >= graphCfg.PruneThreshold {
			cutoff = i + 1
			break
		}
	}

	return filtered[:cutoff]
}

// estimateSignalFidelity computes a rough estimate of how much original signal
// survives through the functor chain. Each transition has an information loss
// ratio; the product gives the compound fidelity.
func estimateSignalFidelity(triples, tensorNZ, coords, graphNodes, reqs int) float64 {
	if triples == 0 {
		return 0.0
	}

	// Level 0→1: triples → tensor nonzeros (many-to-one via canonicalization)
	r01 := 1.0
	if triples > 0 && tensorNZ > 0 {
		r01 = math.Min(1.0, float64(tensorNZ)/float64(triples))
	}

	// Level 1→2: tensor → coordinates (compression via Tucker)
	r12 := 1.0
	if tensorNZ > 0 && coords > 0 {
		// Tucker compresses O(S*A*O) → O(rank_s*rank_a*rank_o)
		// Use explained variance as proxy if available
		r12 = math.Min(1.0, float64(coords)*5.0/float64(tensorNZ))
	}

	// Level 2→3: coordinates → graph nodes (expansion)
	r23 := 1.0
	if coords > 0 && graphNodes > 0 {
		r23 = math.Min(1.0, float64(graphNodes)/float64(coords*10))
	}

	// Level 3→5: graph nodes → requirements (pruning)
	r35 := 1.0
	if graphNodes > 0 && reqs > 0 {
		r35 = math.Min(1.0, float64(reqs)/float64(graphNodes))
	}

	fidelity := r01 * r12 * r23 * r35
	return round4(math.Min(1.0, math.Max(0.0, fidelity)))
}

// ---- Trajectory Injection (adds solver phase data) ----

// TrajectoryData holds parsed solver output for injection into requirements.
type TrajectoryData struct {
	Name            string          `json:"name"`
	Action          float64         `json:"action"`
	Converged       bool            `json:"converged"`
	Iterations      int             `json:"iterations"`
	Coordinates     []TrajCoord     `json:"coordinates"`
	Phases          []TrajPhase     `json:"phases"`
	SolverMethod    string          `json:"solver_method,omitempty"`
	ClassicalAction float64         `json:"classical_action,omitempty"`
	EOMResidual     float64         `json:"eom_residual,omitempty"`
}

// TrajCoord holds one coordinate's trajectory values.
type TrajCoord struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
}

// TrajPhase holds one phase from the solver output.
type TrajPhase struct {
	Phase        int       `json:"phase"`
	Time         []float64 `json:"time"`
	ActiveCoords []struct {
		Name  string  `json:"name"`
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Delta float64 `json:"delta"`
	} `json:"active_coords"`
	Forces map[string]float64 `json:"forces"`
}

// TrajectoryResultToData converts a Go-native TrajectoryResult into TrajectoryData
// for the existing InjectTrajectory path.
func TrajectoryResultToData(tr *TrajectoryResult, coords []CoordinateSpec) TrajectoryData {
	td := TrajectoryData{
		Name:            "go-native-bvp",
		Action:          tr.ClassicalAction,
		Converged:       tr.Converged,
		Iterations:      tr.Iterations,
		SolverMethod:    "newton-bvp",
		ClassicalAction: tr.ClassicalAction,
		EOMResidual:     tr.EOMResidual,
		Phases:          tr.Phases,
	}

	for i := 0; i < len(coords) && i < len(tr.Q); i++ {
		td.Coordinates = append(td.Coordinates, TrajCoord{
			Name:   coords[i].Name,
			Values: tr.Q[i],
		})
	}
	return td
}

// classifyPhase assigns a cognitive mode (explore/plan/implement/verify) and
// actionable guidance string to a solver phase based on its position and forces.
func classifyPhase(phaseIdx, totalPhases int, forces map[string]float64, doc *RequirementsDoc) (phaseType, guidance string) {
	if totalPhases <= 0 {
		return "implement", ""
	}

	// Collect high-force coordinate names and coupling info for guidance
	var highForceCoords []string
	for name, f := range forces {
		if f > 0 {
			highForceCoords = append(highForceCoords, name)
		}
	}

	// Collect shared objects from couplings for this doc
	var sharedObjs []string
	if doc != nil {
		seen := make(map[string]bool)
		for _, c := range doc.Couplings {
			for _, obj := range c.SharedObjects {
				if !seen[obj] {
					seen[obj] = true
					sharedObjs = append(sharedObjs, obj)
				}
			}
		}
	}

	// Count total items with verification criteria
	verifiedCount := 0
	totalItems := 0
	if doc != nil {
		for _, cr := range doc.Coordinates {
			totalItems += len(cr.Items)
			for _, item := range cr.Items {
				if item.VerificationCriteria != "" {
					verifiedCount++
				}
			}
		}
	}

	switch {
	case totalPhases == 1:
		return "implement", fmt.Sprintf("Build %d items.", totalItems)

	case totalPhases == 2 && phaseIdx == 0:
		g := "Explore and design."
		if len(highForceCoords) > 0 {
			top := highForceCoords
			if len(top) > 2 {
				top = top[:2]
			}
			g = fmt.Sprintf("Investigate %s.", strings.Join(top, ", "))
		}
		return "explore", g

	case totalPhases == 2 && phaseIdx == 1:
		g := fmt.Sprintf("Validate %d items with verification criteria.", verifiedCount)
		return "verify", g

	case phaseIdx == 0:
		g := "Explore and investigate."
		if len(highForceCoords) > 0 {
			top := highForceCoords
			if len(top) > 2 {
				top = top[:2]
			}
			g = fmt.Sprintf("Investigate %s.", strings.Join(top, ", "))
			if len(sharedObjs) > 0 {
				g += fmt.Sprintf(" Key decisions: %s.", strings.Join(sharedObjs, ", "))
			}
		}
		return "explore", g

	case phaseIdx == totalPhases-1:
		g := fmt.Sprintf("Validate %d items with verification criteria.", verifiedCount)
		if len(sharedObjs) > 0 {
			g += fmt.Sprintf(" Integration: %s.", strings.Join(sharedObjs, ", "))
		}
		return "verify", g

	case phaseIdx <= totalPhases/3:
		g := "Design interfaces between coupled coordinates."
		if len(sharedObjs) > 0 {
			g = fmt.Sprintf("Design interfaces. Resolve: %s.", strings.Join(sharedObjs, ", "))
		}
		return "plan", g

	default:
		g := fmt.Sprintf("Build %d items. Start with tier 0-1 primitives.", totalItems)
		return "implement", g
	}
}

// capitalizeFirst returns the string with its first letter uppercased.
func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// InjectTrajectory populates the Phases field of a RequirementsDoc from
// solver trajectory data. Also sets TotalAction in metadata.
func InjectTrajectory(doc *RequirementsDoc, traj TrajectoryData) {
	if doc == nil {
		return
	}

	doc.Metadata.TotalAction = traj.Action

	// Build item count per coordinate
	itemCounts := make(map[string]int)
	for _, cr := range doc.Coordinates {
		itemCounts[cr.Name] = len(cr.Items)
	}

	for _, tp := range traj.Phases {
		phase := PhaseRequirement{
			Phase: tp.Phase,
		}
		if len(tp.Time) >= 2 {
			phase.TimeRange = [2]float64{tp.Time[0], tp.Time[1]}
		}

		for _, ac := range tp.ActiveCoords {
			pc := PhaseCoordinate{
				Name:      ac.Name,
				Start:     ac.Start,
				End:       ac.End,
				Delta:     ac.Delta,
				Force:     tp.Forces[ac.Name],
				ItemCount: itemCounts[ac.Name],
			}
			phase.Coordinates = append(phase.Coordinates, pc)
		}

		phase.PhaseType, phase.Guidance = classifyPhase(tp.Phase, len(traj.Phases), tp.Forces, doc)
		doc.Phases = append(doc.Phases, phase)
	}
}

// ---- Schema Introspection ----

// SchemaLevels returns a human-readable description of each level in the schema.
func SchemaLevels(schema AggregationSchema) []map[string]any {
	levels := []struct {
		level AggregationLevel
		desc  string
	}{
		{LevelTriple, "Raw (Service, Action, Object) triples — the fundamental degrees of freedom"},
		{LevelTensor, "S×A×O tensor occupancy with TF-IDF confidence weights"},
		{LevelCoordinate, "Tucker HOSVD latent coordinates with mass and damping parameters"},
		{LevelGraph, "Feature knowledge graph — 4-tier hierarchy with typed dependency edges"},
		{LevelTool, "Executable tool specifications with I/O schemas and dependency chains"},
		{LevelRequirement, "Phased, auditable requirements with full provenance back to triples"},
	}

	var out []map[string]any
	for _, l := range levels {
		entry := map[string]any{
			"level":       int(l.level),
			"name":        l.level.String(),
			"description": l.desc,
		}
		if cfg, ok := schema.Levels[l.level]; ok {
			entry["config"] = map[string]any{
				"prune_threshold": cfg.PruneThreshold,
				"merge_threshold": cfg.MergeThreshold,
				"weight_floor":    cfg.WeightFloor,
				"max_items":       cfg.MaxItems,
			}
		}
		out = append(out, entry)
	}
	return out
}

// ---- Functor Composition Verification ----

// VerifyProvenance checks that a RequirementsDoc has complete provenance chains.
// Returns the count of items with complete chains and the count with gaps.
func VerifyProvenance(doc *RequirementsDoc) (complete, gaps int) {
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			pc := item.Provenance
			if pc.TripleRef != nil && pc.CoordinateRef != nil && pc.GraphRef != nil && pc.ToolRef != nil {
				complete++
			} else {
				gaps++
			}
		}
	}
	return
}

// ---- Tensor-Derived I/O (Level 4 fallback) ----

// inputVerbs are actions that typically consume data (→ input).
var inputVerbs = map[string]bool{
	"acquire": true, "detect": true, "ingest": true, "fetch": true,
	"read": true, "load": true, "import": true, "consume": true,
	"collect": true, "receive": true, "extract": true, "monitor": true,
	"scrape": true, "download": true, "pull": true,
}

// outputVerbs are actions that typically produce data (→ output).
var outputVerbs = map[string]bool{
	"persist": true, "deliver": true, "emit": true, "output": true,
	"publish": true, "send": true, "write": true, "store": true,
	"generate": true, "produce": true, "create": true, "build": true,
	"save": true, "cache": true, "export": true,
}

// deriveIOFromTensor extracts input/output parameters from a tensor cross-section.
// For service sf.Service, it finds T[s,:,:] and classifies objects by action role:
//   - inputVerbs (acquire/detect/ingest) → input
//   - outputVerbs (persist/deliver/emit) → output
//   - transform verbs → weighted toward input (features are primarily consumers)
//
// Each object is assigned exclusively to inputs OR outputs (never both).
// Cap at 5 inputs + 5 outputs, sorted by weight descending.
func deriveIOFromTensor(sf *ScoredFeature, dc *DiscoveredCoordinate, tensor *Tensor3) (inputs, outputs []ToolParam) {
	if tensor == nil || sf == nil {
		return nil, nil
	}

	svcIdx := indexMap(tensor.Services)
	si, ok := svcIdx[sf.Service]
	if !ok {
		return nil, nil
	}

	// Collect per-object weights from the tensor slice T[s, :, o],
	// tracking input vs output evidence separately.
	type objWeight struct {
		name      string
		weight    float64
		inWeight  float64 // cumulative weight from input verbs
		outWeight float64 // cumulative weight from output verbs
	}

	objMap := make(map[string]*objWeight)
	for ai, action := range tensor.Actions {
		for oi, object := range tensor.Objects {
			idx := si*tensor.DimA*tensor.DimO + ai*tensor.DimO + oi
			val := tensor.Data[idx]
			if val == 0 {
				continue
			}

			ow, exists := objMap[object]
			if !exists {
				ow = &objWeight{name: object}
				objMap[object] = ow
			}
			ow.weight += val

			if inputVerbs[action] {
				ow.inWeight += val
			} else if outputVerbs[action] {
				ow.outWeight += val
			}
			// Transform verbs contribute to total weight but don't
			// bias toward input or output — classification is decided
			// by the explicit evidence below.
		}
	}

	// Sort by weight descending
	var sorted []objWeight
	for _, ow := range objMap {
		sorted = append(sorted, *ow)
	}
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].weight > sorted[j].weight
	})

	// Assign each object exclusively to inputs OR outputs:
	//   - Explicit input evidence only → input
	//   - Explicit output evidence only → output
	//   - Both → whichever has higher weight
	//   - Neither (transform-only) → input (features consume data)
	for _, ow := range sorted {
		paramType := inferParamType(ow.name)
		isIn := false
		if ow.inWeight > 0 && ow.outWeight == 0 {
			isIn = true
		} else if ow.outWeight > 0 && ow.inWeight == 0 {
			isIn = false
		} else if ow.inWeight > 0 && ow.outWeight > 0 {
			isIn = ow.inWeight >= ow.outWeight
		} else {
			// Transform-only: default to input
			isIn = true
		}

		if isIn && len(inputs) < 5 {
			inputs = append(inputs, ToolParam{Name: ow.name, Type: paramType, Required: true})
		} else if !isIn && len(outputs) < 5 {
			outputs = append(outputs, ToolParam{Name: ow.name, Type: paramType})
		}
	}
	return inputs, outputs
}

// inferParamType guesses a JSON-schema type from an object name suffix.
func inferParamType(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, "_report") || strings.HasSuffix(lower, "_config") ||
		strings.HasSuffix(lower, "_profile") || strings.HasSuffix(lower, "_model") ||
		strings.HasSuffix(lower, "_graph") || strings.HasSuffix(lower, "_schema"):
		return "object"
	case strings.HasSuffix(lower, "_count") || strings.HasSuffix(lower, "_score") ||
		strings.HasSuffix(lower, "_rate") || strings.HasSuffix(lower, "_pct") ||
		strings.HasSuffix(lower, "_metric") || strings.HasSuffix(lower, "_measure"):
		return "number"
	case strings.HasSuffix(lower, "_list") || strings.HasSuffix(lower, "_array") ||
		strings.HasSuffix(lower, "_set") || strings.HasSuffix(lower, "_batch"):
		return "array"
	case strings.HasSuffix(lower, "_flag") || strings.HasSuffix(lower, "_enabled") ||
		strings.HasSuffix(lower, "_active"):
		return "boolean"
	case strings.HasSuffix(lower, "_alert") || strings.HasSuffix(lower, "_message") ||
		strings.HasSuffix(lower, "_name") || strings.HasSuffix(lower, "_id") ||
		strings.HasSuffix(lower, "_key") || strings.HasSuffix(lower, "_token"):
		return "string"
	default:
		return "object"
	}
}

// deriveFeatureAcceptance derives acceptance criteria for Tier 2 items (features/steps)
// by finding Tier 3 use cases that depend on them via graph edges.
func deriveFeatureAcceptance(sf *ScoredFeature, fg *FeatureGraph, ucMeta map[string]*UseCaseMeta) string {
	key := tupleKey(sf)
	nodeID, ok := fg.nodeByTuple[key]
	if !ok {
		return ""
	}

	// Find Tier 3 use cases that point to this feature (EdgesTo = incoming edges)
	edges := fg.Store.EdgesTo(nodeID)
	var dependents []string
	seen := make(map[string]bool)
	for _, e := range edges {
		if e.EdgeType != EdgeRequires && e.EdgeType != EdgeValidates {
			continue
		}
		dep := fg.tupleByNode[e.SourceID]
		if dep == nil || dep.AssetType != AssetUseCase {
			continue
		}
		// Use the use case's Problem as the acceptance frame
		matched := false
		if ucMeta != nil {
			for _, ucm := range ucMeta {
				if ucm.Title == dep.Identifier && ucm.Service == dep.Service && ucm.Problem != "" {
					if !seen[ucm.Problem] {
						dependents = append(dependents, ucm.Problem)
						seen[ucm.Problem] = true
					}
					matched = true
					break
				}
			}
		}
		if !matched && !seen[dep.Identifier] {
			dependents = append(dependents, dep.Identifier)
			seen[dep.Identifier] = true
		}
	}

	if len(dependents) == 0 {
		return ""
	}
	return "Enables: " + strings.Join(dependents, "; ")
}

// deriveVerificationCriteria generates a testable Given/When/Then string
// for a requirement item based on its asset type, I/O, and invocation data.
// Returns "" when insufficient data would produce a garbled template.
func deriveVerificationCriteria(item *RequirementItem, ts *ToolSpec, ucMeta map[string]*UseCaseMeta) string {
	switch AssetType(item.AssetType) {
	case AssetCLICommand:
		if ts == nil || ts.Invocation == "" {
			return ""
		}
		inputNames := paramNames(item.Inputs)
		outputNames := paramNames(item.Outputs)
		given := "valid environment"
		if inputNames != "" {
			given = inputNames
		}
		then := "exit 0"
		if outputNames != "" {
			then = outputNames + " produced, exit 0"
		}
		return fmt.Sprintf("Given %s, when `%s` executed, then %s", given, ts.Invocation, then)

	case AssetAPIEndpoint:
		if ts == nil || ts.Invocation == "" {
			return ""
		}
		inputNames := paramNames(item.Inputs)
		outputNames := paramNames(item.Outputs)
		given := "authenticated request"
		if inputNames != "" {
			given = inputNames
		}
		then := "HTTP 200"
		if outputNames != "" {
			then = "response contains " + outputNames
		}
		return fmt.Sprintf("Given %s, when %s called, then %s", given, ts.Invocation, then)

	case AssetWebhookEvent:
		if ts == nil || ts.Invocation == "" {
			return ""
		}
		outputNames := paramNames(item.Outputs)
		then := "event processed"
		if outputNames != "" {
			then = outputNames + " emitted"
		}
		return fmt.Sprintf("Given event trigger, when %s fires, then %s", ts.Invocation, then)

	case AssetUseCase:
		// Use IntegrationObjects + Solution if available
		if len(item.IntegrationObjects) > 0 {
			objs := strings.Join(item.IntegrationObjects, ", ")
			problem := item.AcceptanceCriteria
			if problem == "" {
				problem = item.Title
			}
			sol := item.Solution
			if sol == "" {
				sol = "solution"
			}
			return fmt.Sprintf("Given %s, when %s applied, then %s flow correctly", problem, sol, objs)
		}
		// Fallback: use AcceptanceCriteria + Solution when no coupling objects
		if item.AcceptanceCriteria != "" && item.Solution != "" {
			return fmt.Sprintf("Given %s, when %s applied, then acceptance criteria satisfied",
				item.AcceptanceCriteria, item.Solution)
		}
		return ""

	case AssetFeature, AssetStep:
		if item.AcceptanceCriteria == "" && len(item.Inputs) == 0 {
			return ""
		}
		inputNames := paramNames(item.Inputs)
		given := "system ready"
		if inputNames != "" {
			given = inputNames
		}
		then := "feature operational"
		if item.AcceptanceCriteria != "" {
			then = item.AcceptanceCriteria + " holds"
		}
		return fmt.Sprintf("Given %s, when feature activated, then %s", given, then)

	default:
		return ""
	}
}

// paramNames returns a comma-separated list of parameter names, or "".
func paramNames(params []ToolParam) string {
	if len(params) == 0 {
		return ""
	}
	var names []string
	for _, p := range params {
		names = append(names, p.Name)
	}
	return strings.Join(names, ", ")
}

// invocationPatterns maps verb categories to execution pattern descriptions.
var invocationPatterns = []struct {
	verbs   []string
	pattern string
}{
	{[]string{"monitor", "track", "poll", "watch", "observe"}, "polling loop / event listener"},
	{[]string{"validate", "verify", "check", "audit", "assert"}, "request/response validation"},
	{[]string{"aggregate", "merge", "join", "combine", "collect"}, "batch aggregation pipeline"},
	{[]string{"detect", "classify", "score", "analyze", "evaluate"}, "analysis pipeline"},
	{[]string{"generate", "produce", "emit", "render", "compose"}, "generator / producer"},
	{[]string{"ingest", "fetch", "extract", "scrape", "import"}, "data ingestion"},
	{[]string{"store", "persist", "cache", "save", "write"}, "persistence layer"},
	{[]string{"transform", "enrich", "normalize", "convert", "map"}, "ETL transform"},
}

// deriveInvocationHint infers an execution pattern for composite tool types
// (features/steps) from the dominant verb in the tensor cross-section.
func deriveInvocationHint(sf *ScoredFeature, dc *DiscoveredCoordinate, tensor *Tensor3) string {
	if tensor == nil || sf == nil {
		return ""
	}

	svcIdx := indexMap(tensor.Services)
	si, ok := svcIdx[sf.Service]
	if !ok {
		return ""
	}

	// Find the dominant verb for this service in the tensor
	bestVerb := ""
	bestWeight := 0.0
	for ai, action := range tensor.Actions {
		weight := 0.0
		for oi := 0; oi < tensor.DimO; oi++ {
			idx := si*tensor.DimA*tensor.DimO + ai*tensor.DimO + oi
			weight += tensor.Data[idx]
		}
		if weight > bestWeight {
			bestWeight = weight
			bestVerb = action
		}
	}

	if bestVerb == "" {
		return ""
	}

	// Match verb to invocation pattern
	lower := strings.ToLower(bestVerb)
	for _, ip := range invocationPatterns {
		for _, v := range ip.verbs {
			if lower == v || strings.HasPrefix(lower, v) {
				return ip.pattern
			}
		}
	}
	return ""
}

// FeatureToToolSpecWithTensor converts a scored feature into a tool specification,
// using tensor cross-section as fallback for I/O when heuristic parsing yields empty.
func FeatureToToolSpecWithTensor(sf *ScoredFeature, fg *FeatureGraph, dc *DiscoveredCoordinate, tensor *Tensor3) ToolSpec {
	ts := FeatureToToolSpec(sf, fg)

	// Fallback: if heuristic parsing yielded no I/O and tensor is available, derive from tensor
	if len(ts.Inputs) == 0 && len(ts.Outputs) == 0 && tensor != nil {
		ts.Inputs, ts.Outputs = deriveIOFromTensor(sf, dc, tensor)
	}

	// Derive invocation hint for features/steps that lack one
	if ts.Invocation == "" && (sf.AssetType == AssetFeature || sf.AssetType == AssetStep) {
		ts.Invocation = deriveInvocationHint(sf, dc, tensor)
	}

	return ts
}

// mvpTierLabel returns a human-readable label for a graph hierarchy tier.
func mvpTierLabel(tier int) string {
	switch tier {
	case 0:
		return "cli/deploy"
	case 1:
		return "api/webhook"
	case 2:
		return "feature"
	case 3:
		return "use_case"
	default:
		return fmt.Sprintf("tier_%d", tier)
	}
}

// ---- Sort helpers ----

// sortToolsByTierThenScore sorts tools: lower tier first (primitives before products),
// then by score descending within tier.
func sortToolsByTierThenScore(tools []ToolSpec) {
	sort.Slice(tools, func(i, j int) bool {
		if tools[i].Tier != tools[j].Tier {
			return tools[i].Tier < tools[j].Tier
		}
		return tools[i].Score > tools[j].Score
	})
}

// sortItemsByTierThenScore sorts requirement items by tier then score.
func sortItemsByTierThenScore(items []RequirementItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].Tier != items[j].Tier {
			return items[i].Tier < items[j].Tier
		}
		return items[i].Score > items[j].Score
	})
}
