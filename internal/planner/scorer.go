package planner

import (
	"math"
	"sort"
)

// NodeScore holds the risk-weighted scores for a DAG node.
type NodeScore struct {
	NodeID        string  `json:"node_id"`
	Priority      float64 `json:"priority"`
	BlastRadius   float64 `json:"blast_radius"`
	Concentration float64 `json:"concentration"`
	Composite     float64 `json:"composite"`
}

// ServiceRank ranks services by aggregate node scores.
type ServiceRank struct {
	Service        string  `json:"service"`
	TotalPriority  float64 `json:"total_priority"`
	MaxBlastRadius float64 `json:"max_blast_radius"`
	AvgConcentration float64 `json:"avg_concentration"`
	Composite      float64 `json:"composite"`
}

// ScoreNodes computes priority, blast radius, and concentration for each node.
func ScoreNodes(dag *FlowDAG) []NodeScore {
	if len(dag.Nodes) == 0 {
		return nil
	}

	// Build adjacency for blast radius computation
	adj := make(map[string][]string)
	for _, e := range dag.Edges {
		adj[e.FromID] = append(adj[e.FromID], e.ToID)
	}

	// Find max in-degree for normalization
	maxIn := 1
	for _, n := range dag.Nodes {
		if n.InDegree > maxIn {
			maxIn = n.InDegree
		}
	}

	// Compute services touching each object (for concentration)
	objServices := make(map[string]map[string]bool) // object → set of services
	for _, e := range dag.Edges {
		if objServices[e.FromID] == nil {
			objServices[e.FromID] = make(map[string]bool)
		}
		objServices[e.FromID][e.Service] = true
		if objServices[e.ToID] == nil {
			objServices[e.ToID] = make(map[string]bool)
		}
		objServices[e.ToID][e.Service] = true
	}

	totalNodes := float64(len(dag.Nodes))
	var scores []NodeScore

	for id, node := range dag.Nodes {
		// Priority: normalized in-degree
		priority := float64(node.InDegree) / float64(maxIn)

		// Blast radius: fraction of nodes reachable from this node
		reachable := countReachable(id, adj)
		blastRadius := float64(reachable) / totalNodes

		// Concentration: how many distinct services touch this object
		numSvcs := 0
		if s, ok := objServices[id]; ok {
			numSvcs = len(s)
		}
		// Normalize: >1 service touching the same object = cross-service dependency
		concentration := 0.0
		if numSvcs > 1 {
			concentration = math.Min(1.0, float64(numSvcs-1)/3.0) // saturates at 4 services
		}

		composite := 0.4*priority + 0.3*blastRadius + 0.3*concentration

		scores = append(scores, NodeScore{
			NodeID:        id,
			Priority:      round4(priority),
			BlastRadius:   round4(blastRadius),
			Concentration: round4(concentration),
			Composite:     round4(composite),
		})
	}

	sort.Slice(scores, func(i, j int) bool {
		return scores[i].Composite > scores[j].Composite
	})
	return scores
}

// RankServices aggregates node scores into per-service rankings.
func RankServices(dag *FlowDAG, scores []NodeScore) []ServiceRank {
	scoreMap := make(map[string]NodeScore)
	for _, s := range scores {
		scoreMap[s.NodeID] = s
	}

	// Map each node to its service (from edges)
	nodeService := make(map[string]string)
	for _, e := range dag.Edges {
		nodeService[e.FromID] = e.Service
		nodeService[e.ToID] = e.Service
	}
	// Also from node metadata
	for id, n := range dag.Nodes {
		if n.Service != "" {
			nodeService[id] = n.Service
		}
	}

	// Aggregate per service
	type svcAcc struct {
		totalPriority  float64
		maxBlast       float64
		sumConc        float64
		count          int
	}
	acc := make(map[string]*svcAcc)

	for id, svc := range nodeService {
		s, ok := scoreMap[id]
		if !ok {
			continue
		}
		if acc[svc] == nil {
			acc[svc] = &svcAcc{}
		}
		a := acc[svc]
		a.totalPriority += s.Priority
		if s.BlastRadius > a.maxBlast {
			a.maxBlast = s.BlastRadius
		}
		a.sumConc += s.Concentration
		a.count++
	}

	var ranks []ServiceRank
	for svc, a := range acc {
		avgConc := 0.0
		if a.count > 0 {
			avgConc = a.sumConc / float64(a.count)
		}
		ranks = append(ranks, ServiceRank{
			Service:          svc,
			TotalPriority:    round4(a.totalPriority),
			MaxBlastRadius:   round4(a.maxBlast),
			AvgConcentration: round4(avgConc),
			Composite:        round4(0.4*a.totalPriority + 0.3*a.maxBlast + 0.3*avgConc),
		})
	}

	sort.Slice(ranks, func(i, j int) bool {
		return ranks[i].Composite > ranks[j].Composite
	})
	return ranks
}

// countReachable counts nodes reachable from start via BFS.
func countReachable(start string, adj map[string][]string) int {
	visited := map[string]bool{start: true}
	queue := []string{start}
	count := 0

	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		for _, nb := range adj[node] {
			if !visited[nb] {
				visited[nb] = true
				queue = append(queue, nb)
				count++
			}
		}
	}
	return count
}

func round4(f float64) float64 {
	return math.Round(f*10000) / 10000
}
