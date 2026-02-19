package causal

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// ---------- Root Cause Types ----------

// RootCauseCandidate represents a potential root cause identified by backward
// traversal through the causal DAG.
type RootCauseCandidate struct {
	EventID       string   `json:"event_id"`
	EventType     string   `json:"event_type"`
	Source        string   `json:"source"`
	TimestampNS   int64    `json:"timestamp_ns"`
	Confidence    float64  `json:"confidence"`
	PathLength    int      `json:"path_length"`
	Path          []string `json:"path"`          // node IDs from root cause to incident
	Explanation   string   `json:"explanation"`
	IsRare        bool     `json:"is_rare"`        // event type is infrequent
	DomainScore   float64  `json:"domain_score"`   // domain heuristic weighting
	TemporalScore float64  `json:"temporal_score"` // proximity weighting
}

// ContributingFactor is a secondary factor that amplified the incident.
type ContributingFactor struct {
	EventID     string  `json:"event_id"`
	EventType   string  `json:"event_type"`
	Source      string  `json:"source"`
	Relevance   float64 `json:"relevance"`
	Description string  `json:"description"`
}

// RootCauseReport is the output of the root cause engine.
type RootCauseReport struct {
	IncidentID          string               `json:"incident_id"`
	IncidentType        string               `json:"incident_type"`
	Causes              []RootCauseCandidate  `json:"causes"`
	ContributingFactors []ContributingFactor  `json:"contributing_factors"`
	CausalChainSummary  string               `json:"causal_chain_summary"`
}

// RootCauseConfig controls the root cause analysis parameters.
type RootCauseConfig struct {
	// MaxCandidates limits the number of root cause candidates returned.
	MaxCandidates int
	// MaxPathDepth limits backward traversal depth.
	MaxPathDepth int
	// RarityThreshold: event types occurring less than this fraction are "rare".
	RarityThreshold float64
	// MinPathConfidence: minimum product-of-edge-confidences along a path.
	MinPathConfidence float64
}

// DefaultRootCauseConfig returns sensible defaults.
func DefaultRootCauseConfig() RootCauseConfig {
	return RootCauseConfig{
		MaxCandidates:     10,
		MaxPathDepth:      20,
		RarityThreshold:   0.1,
		MinPathConfidence: 0.1,
	}
}

// RootCauseEngine performs backward traversal from incident events to
// identify root causes with scoring.
type RootCauseEngine struct {
	config RootCauseConfig
	dag    *CausalDAG
}

// NewRootCauseEngine creates a new engine for the given DAG.
func NewRootCauseEngine(dag *CausalDAG, cfg RootCauseConfig) *RootCauseEngine {
	return &RootCauseEngine{
		config: cfg,
		dag:    dag,
	}
}

// ---------- Domain Heuristics ----------

// domainWeight assigns a weight to an event type based on how likely it is
// to be a genuine root cause (vs. a symptom).
var domainWeights = map[string]float64{
	// High causality signals (likely root causes).
	"market_halt":         0.95,
	"order_reject":        0.30, // usually a symptom
	"security_event":      0.90,
	"power_event":         0.90,
	"config_change":       0.85,
	"firmware_update":     0.80,
	"network_change":      0.80,
	"resource_exhaustion": 0.75,
	"deployment":          0.70,
	"maintenance":         0.65,

	// Medium causality signals.
	"connectivity_loss":    0.50,
	"service_degradation":  0.40,

	// Low causality signals (usually symptoms).
	"price_update":  0.15,
	"signal":        0.20,
	"order_submit":  0.25,
	"order_ack":     0.10,
	"order_fill":    0.10,
	"alert":         0.20,
	"restart":       0.35,
}

func getDomainWeight(eventType string) float64 {
	if w, ok := domainWeights[eventType]; ok {
		return w
	}
	return 0.5 // neutral default
}

// ---------- Analysis ----------

// Analyze performs root cause analysis starting from the given incident event.
// It walks backward through the DAG, scoring each path, and returns the
// top candidates.
func (rce *RootCauseEngine) Analyze(incidentID string) *RootCauseReport {
	incident, ok := rce.dag.Nodes[incidentID]
	if !ok {
		return &RootCauseReport{
			IncidentID:         incidentID,
			CausalChainSummary: "incident node not found in DAG",
		}
	}

	report := &RootCauseReport{
		IncidentID:   incidentID,
		IncidentType: incident.Event.EventType,
	}

	// Build reverse adjacency for backward traversal.
	reverseAdj := rce.buildReverseAdj()

	// Compute event type frequency for rarity scoring.
	typeFreq := rce.computeTypeFrequency()

	// Backward BFS/DFS to find all paths from ancestors to incident.
	candidates := rce.findCandidates(incidentID, reverseAdj, typeFreq)

	// Score and rank candidates.
	rce.scoreCandidates(candidates, incident, typeFreq)

	// Sort by confidence descending.
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Confidence > candidates[j].Confidence
	})

	// Limit to top N.
	if len(candidates) > rce.config.MaxCandidates {
		candidates = candidates[:rce.config.MaxCandidates]
	}

	report.Causes = candidates

	// Find contributing factors (high-degree nodes on causal paths that
	// are not the root cause themselves).
	report.ContributingFactors = rce.findContributingFactors(incidentID, candidates, reverseAdj)

	// Build summary.
	report.CausalChainSummary = rce.buildSummary(report)

	return report
}

// AnalyzeAll finds root causes for all leaf nodes (potential incidents) in the DAG.
func (rce *RootCauseEngine) AnalyzeAll() []*RootCauseReport {
	var reports []*RootCauseReport

	// Leaf nodes (high in-degree, zero out-degree) are candidate incidents.
	for id, node := range rce.dag.Nodes {
		if node.OutDegree == 0 && node.InDegree > 0 {
			report := rce.Analyze(id)
			if len(report.Causes) > 0 {
				reports = append(reports, report)
			}
		}
	}

	// Sort reports by the confidence of their top cause.
	sort.Slice(reports, func(i, j int) bool {
		if len(reports[i].Causes) == 0 {
			return false
		}
		if len(reports[j].Causes) == 0 {
			return true
		}
		return reports[i].Causes[0].Confidence > reports[j].Causes[0].Confidence
	})

	return reports
}

// ---------- Internal Methods ----------

// buildReverseAdj builds a reverse adjacency list (child → parents).
func (rce *RootCauseEngine) buildReverseAdj() map[string][]DAGEdge {
	rev := make(map[string][]DAGEdge)
	for _, e := range rce.dag.Edges {
		rev[e.ToID] = append(rev[e.ToID], e)
	}
	return rev
}

// computeTypeFrequency returns the fraction of nodes of each event type.
func (rce *RootCauseEngine) computeTypeFrequency() map[string]float64 {
	counts := make(map[string]int)
	total := len(rce.dag.Nodes)
	for _, n := range rce.dag.Nodes {
		counts[n.Event.EventType]++
	}

	freq := make(map[string]float64, len(counts))
	for t, c := range counts {
		freq[t] = float64(c) / float64(total)
	}
	return freq
}

// findCandidates performs backward traversal from the incident to find
// all candidate root cause nodes with their paths.
func (rce *RootCauseEngine) findCandidates(
	incidentID string,
	reverseAdj map[string][]DAGEdge,
	typeFreq map[string]float64,
) []RootCauseCandidate {
	type pathState struct {
		nodeID        string
		path          []string
		pathConf      float64 // product of edge confidences along path
		depth         int
	}

	var candidates []RootCauseCandidate
	visited := make(map[string]bool)

	// Start backward from incident.
	stack := []pathState{{
		nodeID:   incidentID,
		path:     []string{incidentID},
		pathConf: 1.0,
		depth:    0,
	}}

	for len(stack) > 0 {
		// Pop from stack (DFS).
		curr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		parents := reverseAdj[curr.nodeID]

		if len(parents) == 0 {
			// This is a root node: it's a candidate root cause.
			node := rce.dag.Nodes[curr.nodeID]
			if node != nil && curr.nodeID != incidentID {
				// Reverse the path so it goes root → ... → incident.
				reversedPath := make([]string, len(curr.path))
				for i, p := range curr.path {
					reversedPath[len(curr.path)-1-i] = p
				}

				candidates = append(candidates, RootCauseCandidate{
					EventID:     curr.nodeID,
					EventType:   node.Event.EventType,
					Source:       node.Event.Source,
					TimestampNS: node.Event.TimestampNS,
					PathLength:  len(curr.path) - 1,
					Path:        reversedPath,
					Confidence:  curr.pathConf,
					IsRare:      typeFreq[node.Event.EventType] < rce.config.RarityThreshold,
					DomainScore: getDomainWeight(node.Event.EventType),
				})
			}
			continue
		}

		if curr.depth >= rce.config.MaxPathDepth {
			continue
		}

		for _, edge := range parents {
			parentID := edge.FromID
			if visited[parentID+":"+curr.nodeID] {
				continue
			}
			visited[parentID+":"+curr.nodeID] = true

			newConf := curr.pathConf * edge.Confidence
			if newConf < rce.config.MinPathConfidence {
				continue
			}

			newPath := make([]string, len(curr.path)+1)
			copy(newPath, curr.path)
			newPath[len(curr.path)] = parentID

			stack = append(stack, pathState{
				nodeID:   parentID,
				path:     newPath,
				pathConf: newConf,
				depth:    curr.depth + 1,
			})
		}
	}

	return candidates
}

// scoreCandidates applies multi-factor scoring to each candidate.
func (rce *RootCauseEngine) scoreCandidates(
	candidates []RootCauseCandidate,
	incident *DAGNode,
	typeFreq map[string]float64,
) {
	if len(candidates) == 0 {
		return
	}

	for i := range candidates {
		c := &candidates[i]

		// Factor 1: Path confidence (already computed as product of edge confidences).
		pathScore := c.Confidence

		// Factor 2: Temporal proximity (closer in time = higher score).
		// Normalize by the range of timestamps in the DAG.
		timeDelta := float64(incident.Event.TimestampNS - c.TimestampNS)
		if timeDelta < 0 {
			timeDelta = 0
		}
		// Use inverse proportional scoring: closer events score higher.
		temporalScore := 1.0 / (1.0 + timeDelta/1e9) // normalize to seconds
		c.TemporalScore = temporalScore

		// Factor 3: Domain heuristic (from domainWeights).
		domainScore := c.DomainScore

		// Factor 4: Rarity bonus (rare events are more likely root causes).
		rarityBonus := 1.0
		if c.IsRare {
			rarityBonus = 1.5
		}

		// Factor 5: Path length penalty (shorter paths = more direct causation).
		pathLengthPenalty := 1.0 / math.Sqrt(float64(c.PathLength+1))

		// Composite score: weighted combination.
		composite := (pathScore*0.30 +
			temporalScore*0.15 +
			domainScore*0.30 +
			pathLengthPenalty*0.15) * rarityBonus

		// Normalize to [0, 1].
		c.Confidence = math.Min(composite, 1.0)

		// Build explanation.
		c.Explanation = buildCauseExplanation(c, incident)
	}
}

// buildCauseExplanation generates a human-readable explanation for a root cause candidate.
func buildCauseExplanation(c *RootCauseCandidate, incident *DAGNode) string {
	parts := []string{}

	parts = append(parts, fmt.Sprintf(
		"%s event from %s (path length: %d, path confidence: %.0f%%)",
		c.EventType, c.Source, c.PathLength, c.Confidence*100,
	))

	if c.IsRare {
		parts = append(parts, "this event type is rare, increasing root-cause likelihood")
	}

	if c.DomainScore > 0.7 {
		parts = append(parts, "domain heuristics strongly support this as a root cause")
	} else if c.DomainScore > 0.4 {
		parts = append(parts, "domain heuristics moderately support this as a root cause")
	}

	if c.TemporalScore > 0.5 {
		parts = append(parts, "temporally proximate to the incident")
	}

	return strings.Join(parts, "; ")
}

// findContributingFactors identifies nodes on the causal path that aren't
// root causes but contributed to the incident (e.g., high fan-out nodes).
func (rce *RootCauseEngine) findContributingFactors(
	incidentID string,
	causes []RootCauseCandidate,
	reverseAdj map[string][]DAGEdge,
) []ContributingFactor {
	// Collect all nodes on causal paths.
	pathNodes := make(map[string]bool)
	for _, c := range causes {
		for _, id := range c.Path {
			pathNodes[id] = true
		}
	}

	// Root cause IDs.
	causeSet := make(map[string]bool)
	for _, c := range causes {
		causeSet[c.EventID] = true
	}

	var factors []ContributingFactor

	for id := range pathNodes {
		if causeSet[id] || id == incidentID {
			continue
		}

		node := rce.dag.Nodes[id]
		if node == nil {
			continue
		}

		// Relevance based on: how many paths go through this node, plus out-degree.
		pathCount := 0
		for _, c := range causes {
			for _, pid := range c.Path {
				if pid == id {
					pathCount++
					break
				}
			}
		}

		relevance := float64(pathCount) / float64(len(causes))
		if node.OutDegree > 2 {
			relevance *= 1.0 + 0.1*float64(node.OutDegree)
		}
		if relevance > 1.0 {
			relevance = 1.0
		}

		if relevance >= 0.2 {
			factors = append(factors, ContributingFactor{
				EventID:   id,
				EventType: node.Event.EventType,
				Source:     node.Event.Source,
				Relevance: relevance,
				Description: fmt.Sprintf(
					"%s from %s — on %d/%d causal paths (out-degree: %d)",
					node.Event.EventType, node.Event.Source,
					pathCount, len(causes), node.OutDegree,
				),
			})
		}
	}

	// Sort by relevance descending.
	sort.Slice(factors, func(i, j int) bool {
		return factors[i].Relevance > factors[j].Relevance
	})

	// Limit to top 10.
	if len(factors) > 10 {
		factors = factors[:10]
	}

	return factors
}

// buildSummary produces a textual summary of the root cause analysis.
func (rce *RootCauseEngine) buildSummary(report *RootCauseReport) string {
	if len(report.Causes) == 0 {
		return "No root causes identified for the incident."
	}

	topCause := report.Causes[0]
	summary := fmt.Sprintf(
		"Primary root cause: %s from %s (confidence: %.0f%%). ",
		topCause.EventType, topCause.Source, topCause.Confidence*100,
	)

	if len(report.Causes) > 1 {
		summary += fmt.Sprintf(
			"%d additional candidate(s) identified. ",
			len(report.Causes)-1,
		)
	}

	if len(report.ContributingFactors) > 0 {
		summary += fmt.Sprintf(
			"%d contributing factor(s) amplified the incident.",
			len(report.ContributingFactors),
		)
	}

	return summary
}
