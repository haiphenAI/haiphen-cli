package graph

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// NodeType categorizes a graph node.
type NodeType string

const (
	NodeCompany    NodeType = "company"
	NodePerson     NodeType = "person"
	NodeFiling     NodeType = "filing"
	NodeVulnerable NodeType = "vulnerability"
)

// EdgeType categorizes a graph edge.
type EdgeType string

const (
	EdgeOwns          EdgeType = "owns"
	EdgeOwnedBy       EdgeType = "owned_by"
	EdgeDirects       EdgeType = "directs"
	EdgeDirectedBy    EdgeType = "directed_by"
	EdgeOfficerOf     EdgeType = "officer_of"
	EdgeHasOfficer    EdgeType = "has_officer"
	EdgeSupplies      EdgeType = "supplies"
	EdgeSuppliedBy    EdgeType = "supplied_by"
	EdgeCustomerOf    EdgeType = "customer_of"
	EdgeHasCustomer   EdgeType = "has_customer"
	EdgePartnerOf     EdgeType = "partner_of"
	EdgeInvestsIn     EdgeType = "invests_in"
	EdgeInvestedBy    EdgeType = "invested_by"
	EdgeCreditorOf    EdgeType = "creditor_of"
	EdgeDebtorOf      EdgeType = "debtor_of"
	EdgeAffiliatedTo  EdgeType = "affiliated_to"
	EdgeSubsidiaryOf  EdgeType = "subsidiary_of"
	EdgeParentOf      EdgeType = "parent_of"
	EdgeFiledBy       EdgeType = "filed_by"
	EdgeAcquired      EdgeType = "acquired"
	EdgeAcquiredBy    EdgeType = "acquired_by"
	EdgeMergedWith    EdgeType = "merged_with"
)

// Node represents a vertex in the property graph.
type Node struct {
	ID         string            `json:"id"`
	Label      string            `json:"label"`
	NodeType   NodeType          `json:"node_type"`
	Properties map[string]string `json:"properties,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
	UpdatedAt  time.Time         `json:"updated_at"`
}

// Edge represents a directed relationship between two nodes.
type Edge struct {
	ID         string            `json:"id"`
	SourceID   string            `json:"source_id"`
	TargetID   string            `json:"target_id"`
	EdgeType   EdgeType          `json:"edge_type"`
	Subtype    string            `json:"subtype,omitempty"`
	Weight     float64           `json:"weight"`
	Confidence float64           `json:"confidence"`
	Evidence   string            `json:"evidence,omitempty"`
	Properties map[string]string `json:"properties,omitempty"`
	CreatedAt  time.Time         `json:"created_at"`
}

// Snapshot records a point-in-time version of the graph.
type Snapshot struct {
	Version   int       `json:"version"`
	Timestamp time.Time `json:"timestamp"`
	NodeCount int       `json:"node_count"`
	EdgeCount int       `json:"edge_count"`
}

// TraversalFilter constrains graph traversals.
type TraversalFilter struct {
	NodeTypes []NodeType `json:"node_types,omitempty"`
	EdgeTypes []EdgeType `json:"edge_types,omitempty"`
	MinWeight float64    `json:"min_weight,omitempty"`
}

// PathResult represents a path between two nodes.
type PathResult struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
	Hops  int    `json:"hops"`
}

// SubgraphResult represents a subgraph centered on a node.
type SubgraphResult struct {
	Center Node   `json:"center"`
	Nodes  []Node `json:"nodes"`
	Edges  []Edge `json:"edges"`
}

// GraphStore is an in-memory property graph with versioned snapshots.
// It is concurrency-safe via a read-write mutex.
type GraphStore struct {
	mu sync.RWMutex

	nodes map[string]*Node           // id -> node
	edges map[string]*Edge           // id -> edge
	out   map[string]map[string]bool // source_id -> set of edge_ids
	in    map[string]map[string]bool // target_id -> set of edge_ids

	// Label index for fast lookup by label (lowercased).
	labelIdx map[string][]string // lower(label) -> node IDs

	// Type index for fast type-filtered queries.
	typeIdx map[NodeType]map[string]bool // node_type -> set of node IDs

	// Snapshot history.
	snapshots []Snapshot
	nextEdgeN int
}

// NewGraphStore creates an empty graph store.
func NewGraphStore() *GraphStore {
	return &GraphStore{
		nodes:    make(map[string]*Node),
		edges:    make(map[string]*Edge),
		out:      make(map[string]map[string]bool),
		in:       make(map[string]map[string]bool),
		labelIdx: make(map[string][]string),
		typeIdx:  make(map[NodeType]map[string]bool),
	}
}

// ---------- Node operations ----------

// AddNode inserts or updates a node. Returns the node ID.
func (gs *GraphStore) AddNode(n Node) string {
	gs.mu.Lock()
	defer gs.mu.Unlock()

	now := time.Now().UTC()

	if existing, ok := gs.nodes[n.ID]; ok {
		// Update existing node.
		gs.removeLabelIndex(existing.ID, existing.Label)
		gs.removeTypeIndex(existing.ID, existing.NodeType)

		existing.Label = n.Label
		existing.NodeType = n.NodeType
		if n.Properties != nil {
			existing.Properties = n.Properties
		}
		existing.UpdatedAt = now

		gs.addLabelIndex(existing.ID, existing.Label)
		gs.addTypeIndex(existing.ID, existing.NodeType)
		return existing.ID
	}

	// New node.
	node := &Node{
		ID:         n.ID,
		Label:      n.Label,
		NodeType:   n.NodeType,
		Properties: n.Properties,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if node.Properties == nil {
		node.Properties = make(map[string]string)
	}
	gs.nodes[node.ID] = node
	gs.addLabelIndex(node.ID, node.Label)
	gs.addTypeIndex(node.ID, node.NodeType)
	return node.ID
}

// AddNodes inserts or updates nodes in bulk.
func (gs *GraphStore) AddNodes(nodes []Node) []string {
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = gs.AddNode(n)
	}
	return ids
}

// GetNode returns a node by ID, or nil if not found.
func (gs *GraphStore) GetNode(id string) *Node {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	if n, ok := gs.nodes[id]; ok {
		cp := *n
		return &cp
	}
	return nil
}

// GetNodesByLabel returns nodes matching the given label (case-insensitive).
func (gs *GraphStore) GetNodesByLabel(label string) []Node {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	key := strings.ToLower(strings.TrimSpace(label))
	ids, ok := gs.labelIdx[key]
	if !ok {
		return nil
	}

	result := make([]Node, 0, len(ids))
	for _, id := range ids {
		if n, exists := gs.nodes[id]; exists {
			result = append(result, *n)
		}
	}
	return result
}

// GetNodesByType returns all nodes of a given type.
func (gs *GraphStore) GetNodesByType(nt NodeType) []Node {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	idSet, ok := gs.typeIdx[nt]
	if !ok {
		return nil
	}

	result := make([]Node, 0, len(idSet))
	for id := range idSet {
		if n, exists := gs.nodes[id]; exists {
			result = append(result, *n)
		}
	}
	return result
}

// RemoveNode deletes a node and all its connected edges.
func (gs *GraphStore) RemoveNode(id string) bool {
	gs.mu.Lock()
	defer gs.mu.Unlock()

	n, ok := gs.nodes[id]
	if !ok {
		return false
	}

	// Remove all outgoing edges.
	if edgeIDs, ok := gs.out[id]; ok {
		for eid := range edgeIDs {
			if e, ok := gs.edges[eid]; ok {
				if inSet, ok := gs.in[e.TargetID]; ok {
					delete(inSet, eid)
				}
				delete(gs.edges, eid)
			}
		}
		delete(gs.out, id)
	}

	// Remove all incoming edges.
	if edgeIDs, ok := gs.in[id]; ok {
		for eid := range edgeIDs {
			if e, ok := gs.edges[eid]; ok {
				if outSet, ok := gs.out[e.SourceID]; ok {
					delete(outSet, eid)
				}
				delete(gs.edges, eid)
			}
		}
		delete(gs.in, id)
	}

	gs.removeLabelIndex(id, n.Label)
	gs.removeTypeIndex(id, n.NodeType)
	delete(gs.nodes, id)
	return true
}

// NodeCount returns the number of nodes in the graph.
func (gs *GraphStore) NodeCount() int {
	gs.mu.RLock()
	defer gs.mu.RUnlock()
	return len(gs.nodes)
}

// AllNodes returns a copy of all nodes.
func (gs *GraphStore) AllNodes() []Node {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	result := make([]Node, 0, len(gs.nodes))
	for _, n := range gs.nodes {
		result = append(result, *n)
	}
	return result
}

// ---------- Edge operations ----------

// AddEdge inserts an edge between two existing nodes. Returns an error if
// source or target does not exist. The edge ID is auto-generated if empty.
func (gs *GraphStore) AddEdge(e Edge) (string, error) {
	gs.mu.Lock()
	defer gs.mu.Unlock()

	if _, ok := gs.nodes[e.SourceID]; !ok {
		return "", fmt.Errorf("source node %q not found", e.SourceID)
	}
	if _, ok := gs.nodes[e.TargetID]; !ok {
		return "", fmt.Errorf("target node %q not found", e.TargetID)
	}

	if e.ID == "" {
		gs.nextEdgeN++
		e.ID = fmt.Sprintf("edge-%d", gs.nextEdgeN)
	}
	if e.Weight == 0 {
		e.Weight = 1.0
	}
	if e.Confidence == 0 {
		e.Confidence = 1.0
	}

	now := time.Now().UTC()
	edge := &Edge{
		ID:         e.ID,
		SourceID:   e.SourceID,
		TargetID:   e.TargetID,
		EdgeType:   e.EdgeType,
		Subtype:    e.Subtype,
		Weight:     e.Weight,
		Confidence: e.Confidence,
		Evidence:   e.Evidence,
		Properties: e.Properties,
		CreatedAt:  now,
	}
	if edge.Properties == nil {
		edge.Properties = make(map[string]string)
	}

	gs.edges[edge.ID] = edge

	if gs.out[e.SourceID] == nil {
		gs.out[e.SourceID] = make(map[string]bool)
	}
	gs.out[e.SourceID][edge.ID] = true

	if gs.in[e.TargetID] == nil {
		gs.in[e.TargetID] = make(map[string]bool)
	}
	gs.in[e.TargetID][edge.ID] = true

	return edge.ID, nil
}

// AddEdges inserts edges in bulk, skipping any with missing endpoints.
func (gs *GraphStore) AddEdges(edges []Edge) ([]string, []error) {
	ids := make([]string, 0, len(edges))
	var errs []error
	for _, e := range edges {
		id, err := gs.AddEdge(e)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ids = append(ids, id)
	}
	return ids, errs
}

// GetEdge returns an edge by ID.
func (gs *GraphStore) GetEdge(id string) *Edge {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	if e, ok := gs.edges[id]; ok {
		cp := *e
		return &cp
	}
	return nil
}

// EdgesFrom returns all outgoing edges from a node.
func (gs *GraphStore) EdgesFrom(nodeID string) []Edge {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	return gs.edgesFromLocked(nodeID)
}

func (gs *GraphStore) edgesFromLocked(nodeID string) []Edge {
	edgeIDs, ok := gs.out[nodeID]
	if !ok {
		return nil
	}
	result := make([]Edge, 0, len(edgeIDs))
	for eid := range edgeIDs {
		if e, ok := gs.edges[eid]; ok {
			result = append(result, *e)
		}
	}
	return result
}

// EdgesTo returns all incoming edges to a node.
func (gs *GraphStore) EdgesTo(nodeID string) []Edge {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	return gs.edgesToLocked(nodeID)
}

func (gs *GraphStore) edgesToLocked(nodeID string) []Edge {
	edgeIDs, ok := gs.in[nodeID]
	if !ok {
		return nil
	}
	result := make([]Edge, 0, len(edgeIDs))
	for eid := range edgeIDs {
		if e, ok := gs.edges[eid]; ok {
			result = append(result, *e)
		}
	}
	return result
}

// EdgesBetween returns edges from sourceID to targetID.
func (gs *GraphStore) EdgesBetween(sourceID, targetID string) []Edge {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	outEdges, ok := gs.out[sourceID]
	if !ok {
		return nil
	}

	var result []Edge
	for eid := range outEdges {
		if e, ok := gs.edges[eid]; ok && e.TargetID == targetID {
			result = append(result, *e)
		}
	}
	return result
}

// EdgeCount returns the number of edges in the graph.
func (gs *GraphStore) EdgeCount() int {
	gs.mu.RLock()
	defer gs.mu.RUnlock()
	return len(gs.edges)
}

// RemoveEdge deletes an edge by ID.
func (gs *GraphStore) RemoveEdge(id string) bool {
	gs.mu.Lock()
	defer gs.mu.Unlock()

	e, ok := gs.edges[id]
	if !ok {
		return false
	}

	if outSet, ok := gs.out[e.SourceID]; ok {
		delete(outSet, id)
	}
	if inSet, ok := gs.in[e.TargetID]; ok {
		delete(inSet, id)
	}
	delete(gs.edges, id)
	return true
}

// ---------- Traversal operations ----------

// Neighbors returns nodes reachable within `depth` hops from the root,
// filtered by the optional filter. Uses BFS.
func (gs *GraphStore) Neighbors(rootID string, depth int, filter *TraversalFilter) []Node {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	if _, ok := gs.nodes[rootID]; !ok {
		return nil
	}
	if depth < 1 {
		depth = 1
	}
	if depth > 10 {
		depth = 10
	}

	visited := map[string]bool{rootID: true}
	queue := []string{rootID}
	var result []Node

	for d := 0; d < depth && len(queue) > 0; d++ {
		nextQueue := make([]string, 0)
		for _, nid := range queue {
			// Outgoing edges.
			for eid := range gs.out[nid] {
				e := gs.edges[eid]
				if e == nil {
					continue
				}
				if !gs.edgeMatchesFilter(e, filter) {
					continue
				}
				if !visited[e.TargetID] {
					visited[e.TargetID] = true
					target := gs.nodes[e.TargetID]
					if target != nil && gs.nodeMatchesFilter(target, filter) {
						result = append(result, *target)
						nextQueue = append(nextQueue, target.ID)
					}
				}
			}
			// Incoming edges (bidirectional traversal).
			for eid := range gs.in[nid] {
				e := gs.edges[eid]
				if e == nil {
					continue
				}
				if !gs.edgeMatchesFilter(e, filter) {
					continue
				}
				if !visited[e.SourceID] {
					visited[e.SourceID] = true
					source := gs.nodes[e.SourceID]
					if source != nil && gs.nodeMatchesFilter(source, filter) {
						result = append(result, *source)
						nextQueue = append(nextQueue, source.ID)
					}
				}
			}
		}
		queue = nextQueue
	}

	return result
}

// Paths finds all simple paths from source to target up to maxDepth hops.
// Returns at most maxPaths results to avoid combinatorial explosion.
func (gs *GraphStore) Paths(sourceID, targetID string, maxDepth, maxPaths int) []PathResult {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	if _, ok := gs.nodes[sourceID]; !ok {
		return nil
	}
	if _, ok := gs.nodes[targetID]; !ok {
		return nil
	}
	if maxDepth < 1 {
		maxDepth = 5
	}
	if maxDepth > 10 {
		maxDepth = 10
	}
	if maxPaths < 1 {
		maxPaths = 10
	}

	var results []PathResult

	// DFS with path tracking.
	type frame struct {
		nodeID string
		path   []string // node IDs visited so far
		edges  []string // edge IDs traversed so far
	}

	stack := []frame{{nodeID: sourceID, path: []string{sourceID}}}

	for len(stack) > 0 && len(results) < maxPaths {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if f.nodeID == targetID && len(f.path) > 1 {
			// Build the result.
			pr := PathResult{
				Nodes: make([]Node, 0, len(f.path)),
				Edges: make([]Edge, 0, len(f.edges)),
				Hops:  len(f.edges),
			}
			for _, nid := range f.path {
				if n, ok := gs.nodes[nid]; ok {
					pr.Nodes = append(pr.Nodes, *n)
				}
			}
			for _, eid := range f.edges {
				if e, ok := gs.edges[eid]; ok {
					pr.Edges = append(pr.Edges, *e)
				}
			}
			results = append(results, pr)
			continue
		}

		if len(f.path)-1 >= maxDepth {
			continue
		}

		// Explore outgoing edges.
		visited := make(map[string]bool, len(f.path))
		for _, nid := range f.path {
			visited[nid] = true
		}

		for eid := range gs.out[f.nodeID] {
			e := gs.edges[eid]
			if e == nil {
				continue
			}
			if visited[e.TargetID] && e.TargetID != targetID {
				continue
			}
			if e.TargetID == targetID || !visited[e.TargetID] {
				newPath := make([]string, len(f.path), len(f.path)+1)
				copy(newPath, f.path)
				newPath = append(newPath, e.TargetID)
				newEdges := make([]string, len(f.edges), len(f.edges)+1)
				copy(newEdges, f.edges)
				newEdges = append(newEdges, eid)
				stack = append(stack, frame{
					nodeID: e.TargetID,
					path:   newPath,
					edges:  newEdges,
				})
			}
		}
	}

	// Sort by hop count.
	sort.Slice(results, func(i, j int) bool {
		return results[i].Hops < results[j].Hops
	})

	return results
}

// Subgraph returns all nodes and edges within `radius` hops of the center.
func (gs *GraphStore) Subgraph(centerID string, radius int) *SubgraphResult {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	centerNode, ok := gs.nodes[centerID]
	if !ok {
		return nil
	}
	if radius < 1 {
		radius = 2
	}
	if radius > 5 {
		radius = 5
	}

	visited := map[string]bool{centerID: true}
	queue := []string{centerID}
	var nodes []Node
	edgeSet := make(map[string]bool)

	for d := 0; d < radius && len(queue) > 0; d++ {
		nextQueue := make([]string, 0)
		for _, nid := range queue {
			// Outgoing edges.
			for eid := range gs.out[nid] {
				e := gs.edges[eid]
				if e == nil {
					continue
				}
				edgeSet[eid] = true
				if !visited[e.TargetID] {
					visited[e.TargetID] = true
					if target, ok := gs.nodes[e.TargetID]; ok {
						nodes = append(nodes, *target)
						nextQueue = append(nextQueue, e.TargetID)
					}
				}
			}
			// Incoming edges.
			for eid := range gs.in[nid] {
				e := gs.edges[eid]
				if e == nil {
					continue
				}
				edgeSet[eid] = true
				if !visited[e.SourceID] {
					visited[e.SourceID] = true
					if source, ok := gs.nodes[e.SourceID]; ok {
						nodes = append(nodes, *source)
						nextQueue = append(nextQueue, e.SourceID)
					}
				}
			}
		}
		queue = nextQueue
	}

	var edges []Edge
	for eid := range edgeSet {
		if e, ok := gs.edges[eid]; ok {
			edges = append(edges, *e)
		}
	}

	return &SubgraphResult{
		Center: *centerNode,
		Nodes:  nodes,
		Edges:  edges,
	}
}

// Degree returns the total degree (in + out) of a node.
func (gs *GraphStore) Degree(nodeID string) int {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	return len(gs.out[nodeID]) + len(gs.in[nodeID])
}

// ---------- Snapshot operations ----------

// TakeSnapshot records the current graph state. Returns the snapshot version.
func (gs *GraphStore) TakeSnapshot() Snapshot {
	gs.mu.Lock()
	defer gs.mu.Unlock()

	s := Snapshot{
		Version:   len(gs.snapshots) + 1,
		Timestamp: time.Now().UTC(),
		NodeCount: len(gs.nodes),
		EdgeCount: len(gs.edges),
	}
	gs.snapshots = append(gs.snapshots, s)
	return s
}

// Snapshots returns all recorded snapshots.
func (gs *GraphStore) Snapshots() []Snapshot {
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	cp := make([]Snapshot, len(gs.snapshots))
	copy(cp, gs.snapshots)
	return cp
}

// ---------- internal index helpers ----------

func (gs *GraphStore) addLabelIndex(id, label string) {
	key := strings.ToLower(strings.TrimSpace(label))
	gs.labelIdx[key] = append(gs.labelIdx[key], id)
}

func (gs *GraphStore) removeLabelIndex(id, label string) {
	key := strings.ToLower(strings.TrimSpace(label))
	ids := gs.labelIdx[key]
	for i, existing := range ids {
		if existing == id {
			gs.labelIdx[key] = append(ids[:i], ids[i+1:]...)
			break
		}
	}
}

func (gs *GraphStore) addTypeIndex(id string, nt NodeType) {
	if gs.typeIdx[nt] == nil {
		gs.typeIdx[nt] = make(map[string]bool)
	}
	gs.typeIdx[nt][id] = true
}

func (gs *GraphStore) removeTypeIndex(id string, nt NodeType) {
	if s, ok := gs.typeIdx[nt]; ok {
		delete(s, id)
	}
}

func (gs *GraphStore) nodeMatchesFilter(n *Node, f *TraversalFilter) bool {
	if f == nil {
		return true
	}
	if len(f.NodeTypes) > 0 {
		found := false
		for _, nt := range f.NodeTypes {
			if n.NodeType == nt {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (gs *GraphStore) edgeMatchesFilter(e *Edge, f *TraversalFilter) bool {
	if f == nil {
		return true
	}
	if len(f.EdgeTypes) > 0 {
		found := false
		for _, et := range f.EdgeTypes {
			if e.EdgeType == et {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if f.MinWeight > 0 && e.Weight < f.MinWeight {
		return false
	}
	return true
}
