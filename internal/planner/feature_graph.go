package planner

import (
	"fmt"
	"sort"

	"github.com/haiphen/haiphen-cli/internal/graph"
)

// ---- Node/Edge types for the feature knowledge graph ----

const (
	NodePrimitive graph.NodeType = "primitive"  // tier 0: cli_command, cloud_deploy
	NodeComponent graph.NodeType = "component"  // tier 1: api_endpoint, webhook_event
	NodeService   graph.NodeType = "service"    // tier 2: feature, step
	NodeProduct   graph.NodeType = "product"    // tier 3: use_case
)

const (
	EdgeRequires  graph.EdgeType = "requires"  // higher tier → lower tier (same service)
	EdgeEnables   graph.EdgeType = "enables"   // cross-service, shared verb
	EdgeExtends   graph.EdgeType = "extends"   // same service, same tier, lateral
	EdgeValidates graph.EdgeType = "validates" // use_case → lower-tier (same service)
)

// tierOrder maps asset types to their hierarchy tier (0=primitive, 3=product).
var tierOrder = map[AssetType]int{
	AssetCLICommand:   0,
	AssetCloudDeploy:  0,
	AssetAPIEndpoint:  1,
	AssetWebhookEvent: 1,
	AssetFeature:      2,
	AssetStep:         2,
	AssetUseCase:      3,
}

// assetToNodeType maps asset types to graph node types.
var assetToNodeType = map[AssetType]graph.NodeType{
	AssetCLICommand:   NodePrimitive,
	AssetCloudDeploy:  NodePrimitive,
	AssetAPIEndpoint:  NodeComponent,
	AssetWebhookEvent: NodeComponent,
	AssetFeature:      NodeService,
	AssetStep:         NodeService,
	AssetUseCase:      NodeProduct,
}

// FeatureGraph wraps GraphStore with planner-specific indices and methods.
type FeatureGraph struct {
	Store       *graph.GraphStore
	nodeByTuple map[string]string         // "asset_type|identifier" → node ID
	tupleByNode map[string]*ScoredFeature // node ID → scored feature
	config      PlanConfig
}

// GraphMetrics holds computed statistics about a feature graph.
type GraphMetrics struct {
	NodeCount      int     `json:"node_count"`
	EdgeCount      int     `json:"edge_count"`
	MaxDepth       int     `json:"max_depth"`       // longest requires chain
	Density        float64 `json:"density"`          // edges / (n*(n-1))
	AvgDegree      float64 `json:"avg_degree"`       // average node degree
	PrimitiveCount int     `json:"primitive_count"`
	ProductCount   int     `json:"product_count"`
}

// tupleKey returns the dedup key for a scored feature.
func tupleKey(sf *ScoredFeature) string {
	return string(sf.AssetType) + "|" + sf.Identifier
}

// BuildFeatureGraph creates a FeatureGraph from scored features for one coordinate.
// Nodes are created from each ScoredFeature; edges are inferred by heuristics.
func BuildFeatureGraph(cf *CoordinateFeatures, config ...PlanConfig) *FeatureGraph {
	var cfg PlanConfig
	if len(config) > 0 {
		cfg = config[0]
	} else {
		cfg = DefaultPlanConfig()
	}

	fg := &FeatureGraph{
		Store:       graph.NewGraphStore(),
		nodeByTuple: make(map[string]string),
		tupleByNode: make(map[string]*ScoredFeature),
		config:      cfg,
	}

	if cf == nil || len(cf.Scored) == 0 {
		return fg
	}

	// Create nodes
	for i := range cf.Scored {
		sf := &cf.Scored[i]
		key := tupleKey(sf)
		nodeID := fmt.Sprintf("feat-%d", i)

		nt, ok := assetToNodeType[sf.AssetType]
		if !ok {
			nt = NodeService // fallback
		}

		fg.Store.AddNode(graph.Node{
			ID:       nodeID,
			Label:    sf.Identifier,
			NodeType: nt,
			Properties: map[string]string{
				"service":    sf.Service,
				"asset_type": string(sf.AssetType),
				"verb":       sf.Verb,
				"score":      fmt.Sprintf("%.4f", sf.Score),
			},
		})

		fg.nodeByTuple[key] = nodeID
		fg.tupleByNode[nodeID] = sf
	}

	// Infer edges
	fg.inferEdges(cf)

	return fg
}

// inferEdges applies 4 edge heuristics to populate the graph.
func (fg *FeatureGraph) inferEdges(cf *CoordinateFeatures) {
	// Group nodes by service
	byService := make(map[string][]string) // service → node IDs
	for nodeID, sf := range fg.tupleByNode {
		byService[sf.Service] = append(byService[sf.Service], nodeID)
	}

	// Sort node IDs within each service for determinism
	for svc := range byService {
		sort.Strings(byService[svc])
	}

	// 1. requires: within same service, higher-tier → lower-tier (top-3 cap)
	for _, nodeIDs := range byService {
		fg.inferRequiresEdges(nodeIDs)
	}

	// 2. enables: cross-service, shared verb, adjacent tiers
	fg.inferEnablesEdges(byService)

	// 3. extends: same service, same tier (tier 1 or 2 only)
	for _, nodeIDs := range byService {
		fg.inferExtendsEdges(nodeIDs)
	}

	// 4. validates: use_case → lower-tier in same service
	for _, nodeIDs := range byService {
		fg.inferValidatesEdges(nodeIDs)
	}
}

// inferRequiresEdges: each tier-N+1 node requires top-3 scored tier-N nodes (same service).
func (fg *FeatureGraph) inferRequiresEdges(nodeIDs []string) {
	// Group by tier
	byTier := make(map[int][]string)
	for _, nid := range nodeIDs {
		sf := fg.tupleByNode[nid]
		tier := tierOrder[sf.AssetType]
		byTier[tier] = append(byTier[tier], nid)
	}

	for tier := 1; tier <= 3; tier++ {
		parents := byTier[tier]
		children := byTier[tier-1]
		if len(parents) == 0 || len(children) == 0 {
			continue
		}

		// Sort children by score desc, take top N
		sortedChildren := make([]string, len(children))
		copy(sortedChildren, children)
		sort.Slice(sortedChildren, func(i, j int) bool {
			return fg.tupleByNode[sortedChildren[i]].Score > fg.tupleByNode[sortedChildren[j]].Score
		})
		cap := fg.config.GraphRequiresCap
		if cap <= 0 {
			cap = 3
		}
		if len(sortedChildren) < cap {
			cap = len(sortedChildren)
		}
		topChildren := sortedChildren[:cap]

		for _, pid := range parents {
			for _, cid := range topChildren {
				fg.Store.AddEdge(graph.Edge{
					SourceID: pid,
					TargetID: cid,
					EdgeType: EdgeRequires,
					Weight:   1.0,
				})
			}
		}
	}
}

// inferEnablesEdges: cross-service, shared verb, adjacent tiers, both score > 0.3.
func (fg *FeatureGraph) inferEnablesEdges(byService map[string][]string) {
	// Build verb → [(nodeID, service, tier)] index
	type verbEntry struct {
		nodeID  string
		service string
		tier    int
		score   float64
	}
	verbIndex := make(map[string][]verbEntry)
	for _, nodeIDs := range byService {
		for _, nid := range nodeIDs {
			sf := fg.tupleByNode[nid]
			floor := fg.config.GraphEnablesScoreFloor
			if floor == 0 {
				floor = 0.3
			}
			if sf.Verb == "" || sf.Score <= floor {
				continue
			}
			verbIndex[sf.Verb] = append(verbIndex[sf.Verb], verbEntry{
				nodeID:  nid,
				service: sf.Service,
				tier:    tierOrder[sf.AssetType],
				score:   sf.Score,
			})
		}
	}

	for _, entries := range verbIndex {
		if len(entries) < 2 {
			continue
		}
		for i := 0; i < len(entries); i++ {
			for j := i + 1; j < len(entries); j++ {
				a, b := entries[i], entries[j]
				// Must be different services
				if a.service == b.service {
					continue
				}
				// Must be adjacent tiers
				diff := a.tier - b.tier
				if diff < -1 || diff > 1 {
					continue
				}
				// Lower tier enables higher (or same)
				src, tgt := a.nodeID, b.nodeID
				if a.tier > b.tier {
					src, tgt = b.nodeID, a.nodeID
				}
				fg.Store.AddEdge(graph.Edge{
					SourceID: src,
					TargetID: tgt,
					EdgeType: EdgeEnables,
					Weight:   1.0,
				})
			}
		}
	}
}

// inferExtendsEdges: same service, same tier (1 or 2 only), lateral connection.
func (fg *FeatureGraph) inferExtendsEdges(nodeIDs []string) {
	// Group by tier
	byTier := make(map[int][]string)
	for _, nid := range nodeIDs {
		sf := fg.tupleByNode[nid]
		tier := tierOrder[sf.AssetType]
		byTier[tier] = append(byTier[tier], nid)
	}

	for _, tier := range []int{1, 2} {
		siblings := byTier[tier]
		if len(siblings) < 2 {
			continue
		}
		for i := 0; i < len(siblings); i++ {
			for j := i + 1; j < len(siblings); j++ {
				fg.Store.AddEdge(graph.Edge{
					SourceID: siblings[i],
					TargetID: siblings[j],
					EdgeType: EdgeExtends,
					Weight:   1.0,
				})
			}
		}
	}
}

// inferValidatesEdges: use_case → lower-tier nodes in same service.
func (fg *FeatureGraph) inferValidatesEdges(nodeIDs []string) {
	var products []string
	var lowerTier []string
	for _, nid := range nodeIDs {
		sf := fg.tupleByNode[nid]
		if tierOrder[sf.AssetType] == 3 {
			products = append(products, nid)
		} else {
			lowerTier = append(lowerTier, nid)
		}
	}

	for _, pid := range products {
		for _, lid := range lowerTier {
			fg.Store.AddEdge(graph.Edge{
				SourceID: pid,
				TargetID: lid,
				EdgeType: EdgeValidates,
				Weight:   1.0,
			})
		}
	}
}

// ComputeMetrics computes graph statistics.
func (fg *FeatureGraph) ComputeMetrics() GraphMetrics {
	n := fg.Store.NodeCount()
	e := fg.Store.EdgeCount()

	if n == 0 {
		return GraphMetrics{}
	}

	// Density
	var density float64
	if n > 1 {
		density = float64(e) / float64(n*(n-1))
	}

	// Average degree
	totalDeg := 0
	nodes := fg.Store.AllNodes()
	primitives := 0
	products := 0
	for _, nd := range nodes {
		totalDeg += fg.Store.Degree(nd.ID)
		switch nd.NodeType {
		case NodePrimitive:
			primitives++
		case NodeProduct:
			products++
		}
	}

	// Max requires depth (BFS from each node)
	maxDepth := 0
	for _, nd := range nodes {
		d := fg.maxRequiresDepth(nd.ID)
		if d > maxDepth {
			maxDepth = d
		}
	}

	return GraphMetrics{
		NodeCount:      n,
		EdgeCount:      e,
		MaxDepth:       maxDepth,
		Density:        round4(density),
		AvgDegree:      round4(float64(totalDeg) / float64(n)),
		PrimitiveCount: primitives,
		ProductCount:   products,
	}
}

// maxRequiresDepth computes the longest chain of "requires" edges reachable
// by following outgoing requires edges from nodeID (BFS).
func (fg *FeatureGraph) maxRequiresDepth(nodeID string) int {
	visited := map[string]bool{nodeID: true}
	queue := []string{nodeID}
	depth := 0

	for len(queue) > 0 {
		nextQueue := make([]string, 0)
		for _, nid := range queue {
			edges := fg.Store.EdgesFrom(nid)
			for _, e := range edges {
				if e.EdgeType != EdgeRequires {
					continue
				}
				if !visited[e.TargetID] {
					visited[e.TargetID] = true
					nextQueue = append(nextQueue, e.TargetID)
				}
			}
		}
		if len(nextQueue) > 0 {
			depth++
		}
		queue = nextQueue
	}

	return depth
}

// MVPPath returns the minimal set of nodes reachable by backward traversal
// through "requires" edges from a product node. Returns nodes in bottom-up
// order (primitives first).
func (fg *FeatureGraph) MVPPath(productNodeID string) []graph.Node {
	node := fg.Store.GetNode(productNodeID)
	if node == nil {
		return nil
	}

	visited := map[string]bool{productNodeID: true}
	queue := []string{productNodeID}
	var result []graph.Node

	// BFS backward through requires edges
	for len(queue) > 0 {
		nextQueue := make([]string, 0)
		for _, nid := range queue {
			// Follow outgoing requires edges (parent → child)
			edges := fg.Store.EdgesFrom(nid)
			for _, e := range edges {
				if e.EdgeType != EdgeRequires {
					continue
				}
				if !visited[e.TargetID] {
					visited[e.TargetID] = true
					nextQueue = append(nextQueue, e.TargetID)
					if n := fg.Store.GetNode(e.TargetID); n != nil {
						result = append(result, *n)
					}
				}
			}
		}
		queue = nextQueue
	}

	// Sort: primitives first (lowest tier), then by ID for determinism
	sort.Slice(result, func(i, j int) bool {
		ti := nodeTypeTier(result[i].NodeType)
		tj := nodeTypeTier(result[j].NodeType)
		if ti != tj {
			return ti < tj
		}
		return result[i].ID < result[j].ID
	})

	return result
}

// ExtensionPaths returns nodes reachable by forward BFS through "enables" edges.
func (fg *FeatureGraph) ExtensionPaths(nodeID string) []graph.Node {
	node := fg.Store.GetNode(nodeID)
	if node == nil {
		return nil
	}

	visited := map[string]bool{nodeID: true}
	queue := []string{nodeID}
	var result []graph.Node

	for len(queue) > 0 {
		nextQueue := make([]string, 0)
		for _, nid := range queue {
			edges := fg.Store.EdgesFrom(nid)
			for _, e := range edges {
				if e.EdgeType != EdgeEnables {
					continue
				}
				if !visited[e.TargetID] {
					visited[e.TargetID] = true
					nextQueue = append(nextQueue, e.TargetID)
					if n := fg.Store.GetNode(e.TargetID); n != nil {
						result = append(result, *n)
					}
				}
			}
		}
		queue = nextQueue
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})

	return result
}

// nodeTypeTier returns the hierarchy tier for a graph NodeType.
func nodeTypeTier(nt graph.NodeType) int {
	switch nt {
	case NodePrimitive:
		return 0
	case NodeComponent:
		return 1
	case NodeService:
		return 2
	case NodeProduct:
		return 3
	default:
		return -1
	}
}

// ModulateMassDamping adjusts a coordinate's mass and damping based on graph metrics.
//
//	mass   *= (1.0 + 0.3 × normalizedDepth)
//	damping *= (1.0 + 0.4 × normalizedDensity)
//
// normalizedDepth = maxDepth / 3 (4 tiers = max 3 hops)
// normalizedDensity = density (already [0,1])
// Results clamped to mass [0.5, 3.0], damping [1.0, 5.0].
func ModulateMassDamping(coord *CoordinateSpec, metrics GraphMetrics, config ...PlanConfig) {
	if metrics.NodeCount == 0 {
		return
	}

	depthFactor := 0.3
	densityFactor := 0.4
	if len(config) > 0 {
		if config[0].GraphMassDepthFactor != 0 {
			depthFactor = config[0].GraphMassDepthFactor
		}
		if config[0].GraphDampingDensityFactor != 0 {
			densityFactor = config[0].GraphDampingDensityFactor
		}
	}

	normalizedDepth := float64(metrics.MaxDepth) / 3.0
	if normalizedDepth > 1.0 {
		normalizedDepth = 1.0
	}

	coord.Mass *= (1.0 + depthFactor*normalizedDepth)
	coord.Mass = round4(clamp(coord.Mass, 0.5, 3.0))

	coord.Damping *= (1.0 + densityFactor*metrics.Density)
	coord.Damping = round4(clamp(coord.Damping, 1.0, 5.0))
}
