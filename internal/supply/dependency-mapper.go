package supply

import (
	"fmt"
	"math"
	"sort"
)

// ---------- domain types ----------

// Vendor represents an infrastructure or service vendor in the dependency graph.
type Vendor struct {
	Name            string `json:"name"`
	Category        string `json:"category"`         // e.g. "data", "cloud", "network", "security"
	Criticality     int    `json:"criticality"`       // 1-5 (5 = most critical)
	Substitutes     int    `json:"substitutes"`       // number of available substitutes
	ReplacementDays int    `json:"replacement_days"`  // estimated days to replace
	Status          string `json:"status"`            // "active", "degraded", "inactive"
}

// Dependency represents a directed edge in the vendor dependency graph.
type Dependency struct {
	From string `json:"from"`
	To   string `json:"to"`
	Type string `json:"type"` // "requires", "enhances", "optional"
}

// VendorRisk holds the computed risk score for a single vendor.
type VendorRisk struct {
	Vendor         string  `json:"vendor"`
	RiskScore      float64 `json:"risk_score"`
	Criticality    int     `json:"criticality"`
	Substitutes    int     `json:"substitutes"`
	ReplacementDays int    `json:"replacement_days"`
	Dependents     int     `json:"dependents"` // number of downstream dependents
}

// DisruptionResult holds the result of simulating a vendor removal.
type DisruptionResult struct {
	RemovedVendor    string   `json:"removed_vendor"`
	AffectedVendors  []string `json:"affected_vendors"`
	AffectedCount    int      `json:"affected_count"`
}

// ---------- dependency graph ----------

// DependencyGraph is a directed graph of vendor dependencies.
type DependencyGraph struct {
	Vendors      map[string]*Vendor `json:"vendors"`
	Dependencies []Dependency       `json:"dependencies"`
}

// NewDependencyGraph creates an empty dependency graph.
func NewDependencyGraph() *DependencyGraph {
	return &DependencyGraph{
		Vendors: make(map[string]*Vendor),
	}
}

// AddVendor adds a vendor to the graph. Returns an error if a vendor with
// the same name already exists.
func (g *DependencyGraph) AddVendor(v Vendor) error {
	if _, exists := g.Vendors[v.Name]; exists {
		return fmt.Errorf("vendor %q already exists", v.Name)
	}
	g.Vendors[v.Name] = &v
	return nil
}

// AddDependency adds a directed dependency edge. Both From and To vendors
// must already exist in the graph.
func (g *DependencyGraph) AddDependency(d Dependency) error {
	if _, ok := g.Vendors[d.From]; !ok {
		return fmt.Errorf("vendor %q not found", d.From)
	}
	if _, ok := g.Vendors[d.To]; !ok {
		return fmt.Errorf("vendor %q not found", d.To)
	}
	g.Dependencies = append(g.Dependencies, d)
	return nil
}

// RemoveVendor removes a vendor and all edges that reference it.
func (g *DependencyGraph) RemoveVendor(name string) error {
	if _, ok := g.Vendors[name]; !ok {
		return fmt.Errorf("vendor %q not found", name)
	}
	delete(g.Vendors, name)
	filtered := g.Dependencies[:0]
	for _, d := range g.Dependencies {
		if d.From != name && d.To != name {
			filtered = append(filtered, d)
		}
	}
	g.Dependencies = filtered
	return nil
}

// ---------- risk scoring ----------

// VendorRiskScore computes the risk score for a single vendor.
// Formula: Criticality * (1 / max(Substitutes, 1)) * log(ReplacementDays + 1)
func (g *DependencyGraph) VendorRiskScore(name string) (VendorRisk, error) {
	v, ok := g.Vendors[name]
	if !ok {
		return VendorRisk{}, fmt.Errorf("vendor %q not found", name)
	}

	subs := math.Max(float64(v.Substitutes), 1)
	score := float64(v.Criticality) * (1.0 / subs) * math.Log(float64(v.ReplacementDays)+1)
	score = math.Round(score*100) / 100

	dependents := g.countDependents(name)

	return VendorRisk{
		Vendor:          name,
		RiskScore:       score,
		Criticality:     v.Criticality,
		Substitutes:     v.Substitutes,
		ReplacementDays: v.ReplacementDays,
		Dependents:      dependents,
	}, nil
}

// AllRiskScores computes and returns risk scores for all vendors, sorted
// by risk score descending (highest risk first).
func (g *DependencyGraph) AllRiskScores() []VendorRisk {
	risks := make([]VendorRisk, 0, len(g.Vendors))
	for name := range g.Vendors {
		r, _ := g.VendorRiskScore(name)
		risks = append(risks, r)
	}
	sort.Slice(risks, func(i, j int) bool {
		return risks[i].RiskScore > risks[j].RiskScore
	})
	return risks
}

// ---------- critical path ----------

// CriticalPath returns vendors sorted by disruption potential (descending).
// Disruption potential = number of downstream vendors that would be affected
// by removal of the vendor.
func (g *DependencyGraph) CriticalPath() []VendorRisk {
	risks := g.AllRiskScores()
	// Re-sort by dependents descending, then risk score descending as tiebreaker.
	sort.Slice(risks, func(i, j int) bool {
		if risks[i].Dependents != risks[j].Dependents {
			return risks[i].Dependents > risks[j].Dependents
		}
		return risks[i].RiskScore > risks[j].RiskScore
	})
	return risks
}

// ---------- disruption simulation ----------

// SimulateRemoval computes the downstream impact of removing a vendor.
// It performs a BFS/DFS from the removed vendor's direct dependents and
// transitively finds all affected nodes.
func (g *DependencyGraph) SimulateRemoval(name string) (DisruptionResult, error) {
	if _, ok := g.Vendors[name]; !ok {
		return DisruptionResult{}, fmt.Errorf("vendor %q not found", name)
	}

	affected := g.transitiveDownstream(name)

	return DisruptionResult{
		RemovedVendor:   name,
		AffectedVendors: affected,
		AffectedCount:   len(affected),
	}, nil
}

// MaxDisruption finds the vendor whose removal causes the most downstream
// disruption.
func (g *DependencyGraph) MaxDisruption() (DisruptionResult, error) {
	if len(g.Vendors) == 0 {
		return DisruptionResult{}, fmt.Errorf("graph is empty")
	}

	var worst DisruptionResult
	for name := range g.Vendors {
		result, _ := g.SimulateRemoval(name)
		if result.AffectedCount > worst.AffectedCount {
			worst = result
		}
	}
	return worst, nil
}

// ---------- topological sort ----------

// TopologicalSort returns a topological ordering of the vendors. If a cycle
// is detected, it returns an error and the partial ordering.
func (g *DependencyGraph) TopologicalSort() ([]string, error) {
	// Build adjacency list and in-degree map.
	adj := make(map[string][]string)
	inDegree := make(map[string]int)

	for name := range g.Vendors {
		adj[name] = nil
		inDegree[name] = 0
	}

	for _, d := range g.Dependencies {
		adj[d.From] = append(adj[d.From], d.To)
		inDegree[d.To]++
	}

	// Kahn's algorithm.
	var queue []string
	for name, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, name)
		}
	}
	// Sort the initial queue for deterministic output.
	sort.Strings(queue)

	var order []string
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		order = append(order, node)

		neighbors := adj[node]
		sort.Strings(neighbors)
		for _, next := range neighbors {
			inDegree[next]--
			if inDegree[next] == 0 {
				queue = append(queue, next)
				// Re-sort for determinism.
				sort.Strings(queue)
			}
		}
	}

	if len(order) != len(g.Vendors) {
		return order, fmt.Errorf("cycle detected: processed %d of %d vendors", len(order), len(g.Vendors))
	}

	return order, nil
}

// ---------- cycle detection ----------

// HasCycle returns true if the dependency graph contains a cycle, along with
// the names of vendors involved in a cycle (if any).
func (g *DependencyGraph) HasCycle() (bool, []string) {
	// Build adjacency list.
	adj := make(map[string][]string)
	for name := range g.Vendors {
		adj[name] = nil
	}
	for _, d := range g.Dependencies {
		adj[d.From] = append(adj[d.From], d.To)
	}

	const (
		white = 0 // unvisited
		gray  = 1 // in progress
		black = 2 // done
	)

	color := make(map[string]int)
	for name := range g.Vendors {
		color[name] = white
	}

	var cycleNodes []string
	var hasCycle bool

	var dfs func(node string) bool
	dfs = func(node string) bool {
		color[node] = gray
		for _, next := range adj[node] {
			if color[next] == gray {
				cycleNodes = append(cycleNodes, next)
				hasCycle = true
				return true
			}
			if color[next] == white {
				if dfs(next) {
					// Unwind: add nodes until we complete the cycle.
					if len(cycleNodes) > 0 && cycleNodes[0] != node {
						cycleNodes = append(cycleNodes, node)
					}
					return true
				}
			}
		}
		color[node] = black
		return false
	}

	// Visit in sorted order for determinism.
	names := make([]string, 0, len(g.Vendors))
	for name := range g.Vendors {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if color[name] == white {
			dfs(name)
			if hasCycle {
				break
			}
		}
	}

	return hasCycle, cycleNodes
}

// ---------- helpers ----------

// countDependents counts how many vendors directly depend on the given vendor.
// "Depends on" means there is an edge From → To where To == name, i.e. name
// is a dependency of From.
func (g *DependencyGraph) countDependents(name string) int {
	count := 0
	for _, d := range g.Dependencies {
		if d.To == name {
			count++
		}
	}
	return count
}

// transitiveDownstream finds all vendors transitively affected by removing
// the given vendor. A vendor is affected if it depends (directly or
// transitively) on the removed vendor via "requires" edges.
func (g *DependencyGraph) transitiveDownstream(name string) []string {
	// Build reverse adjacency: for each dependency From→To (requires),
	// To's removal affects From. So we need "who depends on name" = From
	// where To == name.
	reverseAdj := make(map[string][]string)
	for _, d := range g.Dependencies {
		if d.Type == "requires" || d.Type == "" {
			reverseAdj[d.To] = append(reverseAdj[d.To], d.From)
		}
	}

	visited := make(map[string]bool)
	var stack []string
	stack = append(stack, name)
	visited[name] = true

	var affected []string
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		for _, dep := range reverseAdj[current] {
			if !visited[dep] {
				visited[dep] = true
				affected = append(affected, dep)
				stack = append(stack, dep)
			}
		}
	}

	sort.Strings(affected)
	return affected
}
