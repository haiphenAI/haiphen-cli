package graph

import (
	"math"
)

// OwnershipConfig controls the traversal parameters for UBO discovery.
type OwnershipConfig struct {
	MaxDepth       int     `json:"max_depth"`
	MinOwnershipPct float64 `json:"min_ownership_pct"`
}

// DefaultOwnershipConfig returns sensible defaults for ownership traversal.
func DefaultOwnershipConfig() OwnershipConfig {
	return OwnershipConfig{
		MaxDepth:       5,
		MinOwnershipPct: 5.0,
	}
}

// OwnershipHop records one step in the ownership chain.
type OwnershipHop struct {
	Entity       Node    `json:"entity"`
	OwnershipPct float64 `json:"ownership_pct"`
	Hop          int     `json:"hop"`
}

// OwnershipChain is the result of UBO traversal.
type OwnershipChain struct {
	Target         Node           `json:"target"`
	UBO            *Node          `json:"ubo,omitempty"`
	Chain          []OwnershipHop `json:"chain"`
	Confidence     float64        `json:"confidence"`
	CyclesDetected []string       `json:"cycles_detected,omitempty"`
	EffectivePct   float64        `json:"effective_pct"`
}

// OwnershipTraversor performs recursive ownership chain resolution.
type OwnershipTraversor struct {
	store  *GraphStore
	config OwnershipConfig
}

// NewOwnershipTraversor creates a traversor backed by the given graph store.
func NewOwnershipTraversor(store *GraphStore, config OwnershipConfig) *OwnershipTraversor {
	if config.MaxDepth <= 0 {
		config.MaxDepth = 5
	}
	if config.MaxDepth > 10 {
		config.MaxDepth = 10
	}
	if config.MinOwnershipPct <= 0 {
		config.MinOwnershipPct = 5.0
	}
	return &OwnershipTraversor{store: store, config: config}
}

// TraceOwnership performs a BFS/DFS traversal from the target entity upwards
// through ownership edges to find the Ultimate Beneficial Owner (UBO).
// It handles:
//   - Nested subsidiaries (multi-hop ownership)
//   - Circular ownership detection
//   - Partial ownership percentage tracking
//   - Confidence decay with hop distance
func (ot *OwnershipTraversor) TraceOwnership(targetID string) *OwnershipChain {
	store := ot.store
	store.mu.RLock()
	defer store.mu.RUnlock()

	targetNode, ok := store.nodes[targetID]
	if !ok {
		return nil
	}

	result := &OwnershipChain{
		Target:     *targetNode,
		Confidence: 1.0,
	}

	// BFS upward through ownership edges (owned_by, subsidiary_of, parent_of inbound).
	type queueItem struct {
		nodeID       string
		hop          int
		effectivePct float64
		path         []string
	}

	visited := make(map[string]bool)
	visited[targetID] = true

	queue := []queueItem{{
		nodeID:       targetID,
		hop:          0,
		effectivePct: 100.0,
		path:         []string{targetID},
	}}

	// Track terminal nodes (nodes with no further ownership edges).
	// The UBO is the terminal node at the highest hop with the highest effective pct.
	type uboCandidate struct {
		node         *Node
		hop          int
		effectivePct float64
		isTerminal   bool
	}
	var candidates []uboCandidate

	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]

		if item.hop >= ot.config.MaxDepth {
			// Treat depth-limited nodes as terminal.
			node := store.nodes[item.nodeID]
			if node != nil && item.nodeID != targetID {
				candidates = append(candidates, uboCandidate{
					node: node, hop: item.hop, effectivePct: item.effectivePct, isTerminal: true,
				})
			}
			continue
		}

		// Look for ownership edges pointing to this node.
		ownerEdges := findOwnershipEdgesUp(store, item.nodeID)

		if len(ownerEdges) == 0 {
			// This is a terminal node in the ownership chain -- a UBO candidate.
			node := store.nodes[item.nodeID]
			if node != nil && item.nodeID != targetID {
				candidates = append(candidates, uboCandidate{
					node: node, hop: item.hop, effectivePct: item.effectivePct, isTerminal: true,
				})
			}
			continue
		}

		foundNextHop := false
		for _, edge := range ownerEdges {
			ownerID := edgeOwnerTarget(edge, item.nodeID)
			if ownerID == "" {
				continue
			}

			// Cycle detection.
			if visited[ownerID] {
				result.CyclesDetected = append(result.CyclesDetected,
					item.nodeID+"->"+ownerID)
				continue
			}

			// Extract ownership percentage from edge properties.
			pct := extractEdgeOwnershipPct(edge)
			if pct <= 0 {
				pct = 100.0 // Assume full ownership if not specified.
			}

			effectivePct := item.effectivePct * (pct / 100.0)
			if effectivePct < ot.config.MinOwnershipPct {
				continue
			}

			visited[ownerID] = true
			newPath := make([]string, len(item.path)+1)
			copy(newPath, item.path)
			newPath[len(item.path)] = ownerID
			foundNextHop = true

			ownerNode := store.nodes[ownerID]
			if ownerNode != nil {
				result.Chain = append(result.Chain, OwnershipHop{
					Entity:       *ownerNode,
					OwnershipPct: pct,
					Hop:          item.hop + 1,
				})
			}

			queue = append(queue, queueItem{
				nodeID:       ownerID,
				hop:          item.hop + 1,
				effectivePct: effectivePct,
				path:         newPath,
			})
		}

		// If all next-hop edges were filtered or cycled, treat current as terminal.
		if !foundNextHop && item.nodeID != targetID {
			node := store.nodes[item.nodeID]
			if node != nil {
				candidates = append(candidates, uboCandidate{
					node: node, hop: item.hop, effectivePct: item.effectivePct, isTerminal: true,
				})
			}
		}
	}

	// Select the best UBO candidate: prefer terminal nodes, then highest hop (furthest up the chain),
	// then highest effective pct.
	var bestCandidate *Node
	var bestHop int
	var bestPct float64
	for _, c := range candidates {
		// Prefer deeper (further from target) terminal nodes.
		if c.hop > bestHop || (c.hop == bestHop && c.effectivePct > bestPct) {
			bestCandidate = c.node
			bestHop = c.hop
			bestPct = c.effectivePct
		}
	}

	if bestCandidate != nil {
		cp := *bestCandidate
		result.UBO = &cp
		result.EffectivePct = bestPct
	}

	// Compute confidence: decays with hop distance.
	// Base confidence 0.95 at hop 1, decaying by 0.05 per hop.
	if len(result.Chain) > 0 {
		maxHop := 0
		for _, h := range result.Chain {
			if h.Hop > maxHop {
				maxHop = h.Hop
			}
		}
		result.Confidence = hopConfidence(maxHop)
	}

	// Reduce confidence if cycles detected.
	if len(result.CyclesDetected) > 0 {
		result.Confidence *= 0.8
	}

	return result
}

// TraceMultiple traces ownership for multiple targets at once.
func (ot *OwnershipTraversor) TraceMultiple(targetIDs []string) []*OwnershipChain {
	results := make([]*OwnershipChain, 0, len(targetIDs))
	for _, id := range targetIDs {
		chain := ot.TraceOwnership(id)
		if chain != nil {
			results = append(results, chain)
		}
	}
	return results
}

// hopConfidence returns the confidence score for a given hop distance.
// Hop 1: 0.95, Hop 2: 0.90, Hop 3: 0.85, Hop 4: 0.80, Hop 5: 0.70
func hopConfidence(hop int) float64 {
	if hop <= 0 {
		return 1.0
	}
	if hop >= 5 {
		return 0.70
	}
	// Confidence = 1.0 - 0.05 * hop, with an extra penalty at hop 5.
	base := 1.0 - 0.05*float64(hop)
	// Apply slight exponential decay for deeper hops.
	decay := math.Pow(0.98, float64(hop-1))
	conf := base * decay
	if conf < 0.70 {
		conf = 0.70
	}
	return math.Round(conf*100) / 100
}

// findOwnershipEdgesUp finds edges that indicate this node is owned by someone.
func findOwnershipEdgesUp(store *GraphStore, nodeID string) []Edge {
	var result []Edge

	// Outbound "owned_by" or "subsidiary_of" edges from this node.
	if outEdges, ok := store.out[nodeID]; ok {
		for eid := range outEdges {
			e := store.edges[eid]
			if e == nil {
				continue
			}
			if e.EdgeType == EdgeOwnedBy || e.EdgeType == EdgeSubsidiaryOf {
				result = append(result, *e)
			}
		}
	}

	// Inbound "owns" or "parent_of" edges to this node.
	if inEdges, ok := store.in[nodeID]; ok {
		for eid := range inEdges {
			e := store.edges[eid]
			if e == nil {
				continue
			}
			if e.EdgeType == EdgeOwns || e.EdgeType == EdgeParentOf {
				result = append(result, *e)
			}
		}
	}

	return result
}

// edgeOwnerTarget returns the owner entity ID based on edge direction.
func edgeOwnerTarget(e Edge, currentID string) string {
	switch e.EdgeType {
	case EdgeOwnedBy, EdgeSubsidiaryOf:
		// Outbound: current --owned_by--> owner
		if e.SourceID == currentID {
			return e.TargetID
		}
	case EdgeOwns, EdgeParentOf:
		// Inbound: owner --owns--> current
		if e.TargetID == currentID {
			return e.SourceID
		}
	}
	return ""
}

// extractEdgeOwnershipPct extracts the ownership percentage from edge properties.
func extractEdgeOwnershipPct(e Edge) float64 {
	if e.Properties == nil {
		return 0
	}
	pctStr, ok := e.Properties["ownership_pct"]
	if !ok {
		return 0
	}
	return parseSimpleFloat(pctStr)
}
