package planner

import (
	"sort"
)

// FlowNode is a node in the information flow DAG.
type FlowNode struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	NodeType  string `json:"node_type"` // "data_object" or "service"
	Service   string `json:"service"`
	InDegree  int    `json:"in_degree"`
	OutDegree int    `json:"out_degree"`
}

// FlowEdge is a directed edge representing a transformation.
type FlowEdge struct {
	FromID     string  `json:"from_id"`
	ToID       string  `json:"to_id"`
	Action     string  `json:"action"`
	Service    string  `json:"service"`
	Confidence float64 `json:"confidence"`
}

// FlowDAG is the information flow directed acyclic graph.
type FlowDAG struct {
	Nodes map[string]*FlowNode `json:"nodes"`
	Edges []FlowEdge           `json:"edges"`
}

// BuildFlowDAG constructs a DAG from a TripleSet.
// Nodes are data objects (inputs/outputs). Edges are actions.
// Cross-service edges appear when one service's output is another's input.
func BuildFlowDAG(triples *TripleSet) *FlowDAG {
	dag := &FlowDAG{
		Nodes: make(map[string]*FlowNode),
	}

	// Create nodes for all objects
	for _, t := range triples.Triples {
		if t.Input != "" {
			dag.ensureNode(t.Input, "data_object", t.Service)
		}
		if t.Output != "" {
			dag.ensureNode(t.Output, "data_object", t.Service)
		}
	}

	// Create edges from each triple
	seen := make(map[string]bool)
	for _, t := range triples.Triples {
		if t.Input == "" || t.Output == "" {
			continue
		}
		key := t.Input + "|" + t.Action + "|" + t.Output
		if seen[key] {
			continue
		}
		seen[key] = true

		dag.Edges = append(dag.Edges, FlowEdge{
			FromID:     t.Input,
			ToID:       t.Output,
			Action:     t.Action,
			Service:    t.Service,
			Confidence: t.Confidence,
		})
		if n := dag.Nodes[t.Input]; n != nil {
			n.OutDegree++
		}
		if n := dag.Nodes[t.Output]; n != nil {
			n.InDegree++
		}
	}

	return dag
}

func (dag *FlowDAG) ensureNode(id, nodeType, service string) {
	if _, ok := dag.Nodes[id]; ok {
		return
	}
	dag.Nodes[id] = &FlowNode{
		ID:       id,
		Label:    id,
		NodeType: nodeType,
		Service:  service,
	}
}

// TopologicalOrder returns nodes in topological order using Kahn's algorithm.
// Returns nil if the graph has cycles.
func (dag *FlowDAG) TopologicalOrder() []string {
	inDeg := make(map[string]int)
	for id := range dag.Nodes {
		inDeg[id] = 0
	}
	adj := make(map[string][]string)
	for _, e := range dag.Edges {
		adj[e.FromID] = append(adj[e.FromID], e.ToID)
		inDeg[e.ToID]++
	}

	// Seed queue with zero in-degree nodes (sorted for determinism)
	var queue []string
	for id, deg := range inDeg {
		if deg == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)

	var order []string
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		order = append(order, node)

		neighbors := adj[node]
		sort.Strings(neighbors) // deterministic
		for _, nb := range neighbors {
			inDeg[nb]--
			if inDeg[nb] == 0 {
				queue = append(queue, nb)
			}
		}
		// Re-sort queue to maintain determinism after additions
		sort.Strings(queue)
	}

	if len(order) != len(dag.Nodes) {
		return nil // cycle detected
	}
	return order
}

// CriticalPaths finds the longest paths through the DAG.
// Returns up to maxPaths paths, sorted by length descending.
func (dag *FlowDAG) CriticalPaths(maxPaths int) [][]string {
	order := dag.TopologicalOrder()
	if order == nil {
		return nil
	}

	adj := make(map[string][]string)
	for _, e := range dag.Edges {
		adj[e.FromID] = append(adj[e.FromID], e.ToID)
	}

	// Find all roots and leaves
	var roots []string
	leaves := make(map[string]bool)
	for id := range dag.Nodes {
		leaves[id] = true
	}
	for _, e := range dag.Edges {
		delete(leaves, e.FromID)
	}

	inDeg := make(map[string]int)
	for _, e := range dag.Edges {
		inDeg[e.ToID]++
	}
	for id := range dag.Nodes {
		if inDeg[id] == 0 {
			roots = append(roots, id)
		}
	}
	sort.Strings(roots)

	// DFS from each root to each leaf, collecting paths
	var allPaths [][]string
	for _, root := range roots {
		dag.dfs(root, []string{root}, adj, leaves, &allPaths, maxPaths*10)
	}

	// Sort by length descending
	sort.Slice(allPaths, func(i, j int) bool {
		return len(allPaths[i]) > len(allPaths[j])
	})

	if len(allPaths) > maxPaths {
		allPaths = allPaths[:maxPaths]
	}
	return allPaths
}

func (dag *FlowDAG) dfs(node string, path []string, adj map[string][]string, leaves map[string]bool, result *[][]string, limit int) {
	if len(*result) >= limit {
		return
	}
	neighbors := adj[node]
	if len(neighbors) == 0 || leaves[node] {
		if len(path) > 1 {
			cp := make([]string, len(path))
			copy(cp, path)
			*result = append(*result, cp)
		}
		if len(neighbors) == 0 {
			return
		}
	}
	sort.Strings(neighbors)
	for _, nb := range neighbors {
		dag.dfs(nb, append(path, nb), adj, leaves, result, limit)
	}
}

// ServiceSubgraph extracts the subgraph for a single service.
func (dag *FlowDAG) ServiceSubgraph(service string) *FlowDAG {
	sub := &FlowDAG{
		Nodes: make(map[string]*FlowNode),
	}
	for _, e := range dag.Edges {
		if e.Service != service {
			continue
		}
		sub.Edges = append(sub.Edges, e)
		if n, ok := dag.Nodes[e.FromID]; ok {
			sub.Nodes[e.FromID] = n
		}
		if n, ok := dag.Nodes[e.ToID]; ok {
			sub.Nodes[e.ToID] = n
		}
	}
	return sub
}

// CrossServiceEdges returns edges where the producing and consuming services differ.
// It also accepts raw triples to detect consumption that doesn't appear as DAG edges
// (e.g., "aggregate X from Y" produces input-only triples with no Output).
func (dag *FlowDAG) CrossServiceEdges(triples ...Triple) []FlowEdge {
	// For each object, find all services that produce it (as an edge ToID = output)
	producers := make(map[string]map[string]bool) // object → set of producer services
	for _, e := range dag.Edges {
		if producers[e.ToID] == nil {
			producers[e.ToID] = make(map[string]bool)
		}
		producers[e.ToID][e.Service] = true
	}

	// For each object, find all services that consume it (as an edge FromID = input)
	consumers := make(map[string]map[string]bool) // object → set of consumer services
	for _, e := range dag.Edges {
		if consumers[e.FromID] == nil {
			consumers[e.FromID] = make(map[string]bool)
		}
		consumers[e.FromID][e.Service] = true
	}

	// Also check raw triples for input-only consumption (no Output, just Input).
	// This captures "aggregate X from Y" where the service consumes X but
	// doesn't produce anything in this triple — no DAG edge was created.
	for _, t := range triples {
		if t.Input != "" {
			if consumers[t.Input] == nil {
				consumers[t.Input] = make(map[string]bool)
			}
			consumers[t.Input][t.Service] = true
		}
	}

	// Cross-service edges: object produced by service A, consumed by service B
	var cross []FlowEdge
	seen := make(map[string]bool)
	for obj, prods := range producers {
		cons, ok := consumers[obj]
		if !ok {
			continue
		}
		for p := range prods {
			for c := range cons {
				if p != c {
					key := p + "|" + c + "|" + obj
					if seen[key] {
						continue
					}
					seen[key] = true
					cross = append(cross, FlowEdge{
						FromID:     p,
						ToID:       c,
						Action:     "depends_via_" + obj,
						Confidence: 0.85,
					})
				}
			}
		}
	}

	sort.Slice(cross, func(i, j int) bool {
		if cross[i].FromID != cross[j].FromID {
			return cross[i].FromID < cross[j].FromID
		}
		return cross[i].ToID < cross[j].ToID
	})
	return cross
}
