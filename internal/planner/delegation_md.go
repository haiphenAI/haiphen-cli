package planner

import (
	"fmt"
	"strings"
)

// FormatDelegationBrief produces a self-contained delegation brief for one
// coordinate workstream. Includes context, scoped items with verification
// criteria, interface contracts filtered to this coordinate, and aggregated
// done criteria. Designed for direct consumption by coding agents.
func FormatDelegationBrief(doc *RequirementsDoc, coordIdx int, couplings []CouplingSpec) string {
	if doc == nil || coordIdx < 0 || coordIdx >= len(doc.Coordinates) {
		return ""
	}

	cr := &doc.Coordinates[coordIdx]
	var b strings.Builder

	displayName := cr.DisplayName
	if displayName == "" {
		displayName = cr.Name
	}

	// ---- Header ----
	fmt.Fprintf(&b, "# Delegation Brief: %s\n\n", displayName)

	// ---- Context ----
	fmt.Fprintf(&b, "## Context\n\n")
	fmt.Fprintf(&b, "Category: %s. Mass: %.2f (effort), Damping: %.2f (friction).\n",
		cr.Name, cr.Mass, cr.Damping)
	if cr.GraphMetrics != nil {
		fmt.Fprintf(&b, "Graph: %d nodes, %d edges, depth %d.\n",
			cr.GraphMetrics.NodeCount, cr.GraphMetrics.EdgeCount, cr.GraphMetrics.MaxDepth)
	}
	fmt.Fprintf(&b, "\n")

	// ---- Phase Guidance ----
	if len(doc.Phases) > 0 {
		var phaseLines []string
		for _, phase := range doc.Phases {
			for _, pc := range phase.Coordinates {
				if pc.Name == cr.Name {
					phaseType := phase.PhaseType
					if phaseType == "" {
						phaseType = "implement"
					}
					guidance := phase.Guidance
					if guidance == "" {
						guidance = fmt.Sprintf("%.0f%% \u2192 %.0f%%", pc.Start*100, pc.End*100)
					}
					phaseLines = append(phaseLines, fmt.Sprintf("- **Phase %d** (%s): %s", phase.Phase, phaseType, guidance))
				}
			}
		}
		if len(phaseLines) > 0 {
			fmt.Fprintf(&b, "## Phase Guidance\n\n")
			for _, line := range phaseLines {
				fmt.Fprintf(&b, "%s\n", line)
			}
			fmt.Fprintf(&b, "\n")
		}
	}

	// ---- Scope ----
	fmt.Fprintf(&b, "## Scope\n\n")
	sortItemsByTierThenScore(cr.Items)
	byTier := make(map[int][]RequirementItem)
	for _, item := range cr.Items {
		byTier[item.Tier] = append(byTier[item.Tier], item)
	}
	for _, tier := range tierSectionOrder {
		tierItems := byTier[tier]
		if len(tierItems) == 0 {
			continue
		}
		fmt.Fprintf(&b, "**Tier %d \u2014 %s**\n\n", tier, tierSectionName[tier])
		for _, item := range tierItems {
			fmt.Fprintf(&b, "- [ ] **%s** (score=%.2f)\n", item.Title, item.Score)
			if item.VerificationCriteria != "" {
				fmt.Fprintf(&b, "  - Verify: %s\n", item.VerificationCriteria)
			}
		}
		fmt.Fprintf(&b, "\n")
	}

	// ---- Interface Contracts ----
	var relevantCouplings []CouplingSpec
	for _, c := range couplings {
		if len(c.SharedObjects) == 0 || len(c.Coordinates) < 2 {
			continue
		}
		if c.Coordinates[0] == cr.Name || c.Coordinates[1] == cr.Name {
			relevantCouplings = append(relevantCouplings, c)
		}
	}
	if len(relevantCouplings) > 0 {
		fmt.Fprintf(&b, "## Interface Contracts\n\n")
		for _, c := range relevantCouplings {
			other := c.Coordinates[0]
			if other == cr.Name && len(c.Coordinates) > 1 {
				other = c.Coordinates[1]
			}
			fmt.Fprintf(&b, "**Shared with %s** (strength=%.1f): ", other, c.Strength)
			fmt.Fprintf(&b, "`%s`\n", strings.Join(c.SharedObjects, "`, `"))
		}
		fmt.Fprintf(&b, "\n")
	}

	// ---- Done Criteria ----
	fmt.Fprintf(&b, "## Done Criteria\n\n")
	for _, item := range cr.Items {
		if item.VerificationCriteria != "" {
			fmt.Fprintf(&b, "- [ ] %s\n", item.VerificationCriteria)
		}
	}
	// Add integration object accessibility checks
	for _, c := range relevantCouplings {
		other := c.Coordinates[0]
		if other == cr.Name && len(c.Coordinates) > 1 {
			other = c.Coordinates[1]
		}
		for _, obj := range c.SharedObjects {
			fmt.Fprintf(&b, "- [ ] `%s` accessible from %s\n", obj, other)
		}
	}
	fmt.Fprintf(&b, "\n")

	return b.String()
}
