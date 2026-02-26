package planner

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/haiphen/haiphen-cli/internal/graph"
)

// FormatArchitectureMarkdown renders an architecture overview with Mermaid diagrams
// showing the feature knowledge graph structure, cross-coordinate connections,
// and a feature inventory table.
//
// When graphs is non-nil, full edge information (requires/enables/extends/validates)
// is rendered. When nil, falls back to DependsOn from ToolSpec in the RequirementsDoc.
func FormatArchitectureMarkdown(doc *RequirementsDoc, graphs map[string]*FeatureGraph, couplings ...[]CouplingSpec) string {
	if doc == nil {
		return ""
	}

	var b strings.Builder

	name := doc.Metadata.Name
	if name == "" {
		name = "Untitled"
	}

	// ---- Header ----
	fmt.Fprintf(&b, "# Architecture: %s\n\n", name)
	fmt.Fprintf(&b, "_Feature knowledge graph derived from Lagrangian trajectory optimization._\n")
	fmt.Fprintf(&b, "_Schema: %s v%s | %d coordinates | %d features | %s_\n\n",
		doc.Schema.Name, doc.Schema.Version,
		len(doc.Coordinates), doc.Provenance.RequirementCount,
		doc.Metadata.GeneratedAt)

	// ---- System Overview (cross-coordinate map) ----
	var cpls []CouplingSpec
	if len(couplings) > 0 {
		cpls = couplings[0]
	}
	writeSystemOverview(&b, doc, cpls)

	// ---- Per-Coordinate Feature DAGs ----
	for i, cr := range doc.Coordinates {
		var fg *FeatureGraph
		if graphs != nil {
			fg = graphs[cr.Name]
		}
		writeCoordinateDAG(&b, &cr, fg, i)
	}

	// ---- Feature Inventory ----
	writeFeatureInventory(&b, doc)

	// ---- Edge Legend ----
	writeEdgeLegend(&b)

	// ---- Schema Configuration ----
	writeSchemaConfig(&b, doc)

	return b.String()
}

// ---- Internal rendering helpers ----

// writeSystemOverview renders a top-level Mermaid diagram showing all coordinates
// and their relative mass/damping as a system map.
func writeSystemOverview(b *strings.Builder, doc *RequirementsDoc, couplings []CouplingSpec) {
	if len(doc.Coordinates) == 0 {
		return
	}

	fmt.Fprintf(b, "## System Overview\n\n")
	fmt.Fprintf(b, "```mermaid\nflowchart LR\n")

	for _, cr := range doc.Coordinates {
		displayName := cr.DisplayName
		if displayName == "" {
			displayName = cr.Name
		}
		nodeID := mermaidID("coord", cr.Name)
		items := len(cr.Items)
		tools := len(cr.Tools)
		fmt.Fprintf(b, "    %s[\"%s\\n%d items, %d tools\\nmass=%.2f, damp=%.2f\"]\n",
			nodeID, displayName, items, tools, cr.Mass, cr.Damping)
	}

	// Cross-coordinate edges: if two coordinates share tool dependencies,
	// draw an edge between them.
	crossEdges := findCrossCoordinateEdges(doc)
	for _, ce := range crossEdges {
		from := mermaidID("coord", ce.from)
		to := mermaidID("coord", ce.to)
		fmt.Fprintf(b, "    %s -.->|%s| %s\n", from, ce.label, to)
	}

	// Coupling edges with shared objects from Tucker tensor
	couplingRendered := make(map[string]bool)
	for _, c := range couplings {
		if len(c.Coordinates) < 2 || len(c.SharedObjects) == 0 {
			continue
		}
		key := c.Coordinates[0] + "|" + c.Coordinates[1]
		if couplingRendered[key] {
			continue
		}
		couplingRendered[key] = true
		from := mermaidID("coord", c.Coordinates[0])
		to := mermaidID("coord", c.Coordinates[1])
		label := strings.Join(c.SharedObjects, ", ")
		if len(label) > 40 {
			label = label[:37] + "..."
		}
		fmt.Fprintf(b, "    %s <-.->|%s| %s\n", from, label, to)
	}

	// Style
	for _, cr := range doc.Coordinates {
		nodeID := mermaidID("coord", cr.Name)
		// Color by mass: heavier = darker
		if cr.Mass > 2.0 {
			fmt.Fprintf(b, "    style %s fill:#e74c3c,color:#fff\n", nodeID)
		} else if cr.Mass > 1.5 {
			fmt.Fprintf(b, "    style %s fill:#f39c12,color:#fff\n", nodeID)
		} else {
			fmt.Fprintf(b, "    style %s fill:#3498db,color:#fff\n", nodeID)
		}
	}

	fmt.Fprintf(b, "```\n\n")
}

// crossCoordEdge represents a shared dependency between two coordinates.
type crossCoordEdge struct {
	from  string
	to    string
	label string
}

// findCrossCoordinateEdges detects shared tool names across coordinates.
func findCrossCoordinateEdges(doc *RequirementsDoc) []crossCoordEdge {
	// Build tool→coordinate map
	toolToCoord := make(map[string][]string)
	for _, cr := range doc.Coordinates {
		for _, ts := range cr.Tools {
			toolToCoord[ts.Name] = append(toolToCoord[ts.Name], cr.Name)
		}
	}

	// Find tools shared by 2+ coordinates
	seen := make(map[string]bool)
	var edges []crossCoordEdge
	for tool, coords := range toolToCoord {
		if len(coords) < 2 {
			continue
		}
		for i := 0; i < len(coords); i++ {
			for j := i + 1; j < len(coords); j++ {
				key := coords[i] + "|" + coords[j]
				if seen[key] {
					continue
				}
				seen[key] = true
				edges = append(edges, crossCoordEdge{
					from:  coords[i],
					to:    coords[j],
					label: truncate(tool, 30),
				})
			}
		}
	}
	return edges
}

// writeCoordinateDAG renders a Mermaid DAG for one coordinate's feature graph.
func writeCoordinateDAG(b *strings.Builder, cr *CoordinateRequirement, fg *FeatureGraph, idx int) {
	displayName := cr.DisplayName
	if displayName == "" {
		displayName = cr.Name
	}

	fmt.Fprintf(b, "---\n\n")
	fmt.Fprintf(b, "## %s\n\n", displayName)

	if cr.GraphMetrics != nil {
		gm := cr.GraphMetrics
		fmt.Fprintf(b, "> **%d** nodes, **%d** edges, depth=%d, density=%.2f | mass=%.2f, damping=%.2f\n\n",
			gm.NodeCount, gm.EdgeCount, gm.MaxDepth, gm.Density, cr.Mass, cr.Damping)
	} else {
		fmt.Fprintf(b, "> mass=%.2f, damping=%.2f | %d tools, %d items\n\n",
			cr.Mass, cr.Damping, len(cr.Tools), len(cr.Items))
	}

	// Mermaid diagram
	if fg != nil && fg.Store.NodeCount() > 0 {
		writeGraphMermaid(b, cr, fg, idx)
	} else if len(cr.Tools) > 0 {
		writeToolDependencyMermaid(b, cr, idx)
	}

	// MVP paths
	writeMVPPaths(b, cr)
}

// writeGraphMermaid renders a full Mermaid graph from a FeatureGraph.
func writeGraphMermaid(b *strings.Builder, cr *CoordinateRequirement, fg *FeatureGraph, idx int) {
	prefix := fmt.Sprintf("c%d", idx)

	fmt.Fprintf(b, "```mermaid\nflowchart TD\n")

	// Group nodes by tier using subgraphs
	allNodes := fg.Store.AllNodes()

	// Build node → ScoredFeature map for labels
	nodeTuples := make(map[string]*ScoredFeature)
	for nid, sf := range fg.tupleByNode {
		nodeTuples[nid] = sf
	}

	// Group by tier
	byTier := make(map[int][]nodeInfo)
	for _, n := range allNodes {
		tier := nodeTierFromType(n.NodeType)
		sf := nodeTuples[n.ID]
		score := 0.0
		if sf != nil {
			score = sf.Score
		}
		byTier[tier] = append(byTier[tier], nodeInfo{
			id:    n.ID,
			label: n.Label,
			tier:  tier,
			score: score,
		})
	}

	// Render tier subgraphs
	tierNames := map[int]string{
		0: "Primitives (CLI, Deploy)",
		1: "Components (API, Webhooks)",
		2: "Services (Features, Steps)",
		3: "Products (Use Cases)",
	}

	for _, tier := range tierSectionOrder {
		nodes := byTier[tier]
		if len(nodes) == 0 {
			continue
		}
		// Sort by score descending for consistent output
		sort.Slice(nodes, func(i, j int) bool { return nodes[i].score > nodes[j].score })

		subID := fmt.Sprintf("%s_t%d", prefix, tier)
		fmt.Fprintf(b, "    subgraph %s [\"%s\"]\n", subID, tierNames[tier])
		for _, ni := range nodes {
			nodeID := mermaidID(prefix, ni.id)
			label := truncate(ni.label, 40)
			if tier == 3 {
				// Products get rounded rectangles
				fmt.Fprintf(b, "        %s(\"%s\")\n", nodeID, label)
			} else {
				fmt.Fprintf(b, "        %s[\"%s\"]\n", nodeID, label)
			}
		}
		fmt.Fprintf(b, "    end\n")
	}

	// Render edges
	edgeStyles := map[string]string{
		"requires":  "-->",
		"enables":   "-.->",
		"extends":   "<-->",
		"validates": "==>",
	}
	edgeLabels := map[string]string{
		"requires":  "",
		"enables":   "enables",
		"extends":   "extends",
		"validates": "validates",
	}

	for _, n := range allNodes {
		edges := fg.Store.EdgesFrom(n.ID)
		for _, e := range edges {
			srcID := mermaidID(prefix, e.SourceID)
			tgtID := mermaidID(prefix, e.TargetID)
			arrow := edgeStyles[string(e.EdgeType)]
			if arrow == "" {
				arrow = "-->"
			}
			lbl := edgeLabels[string(e.EdgeType)]
			if lbl != "" {
				fmt.Fprintf(b, "    %s %s|%s| %s\n", srcID, arrow, lbl, tgtID)
			} else {
				fmt.Fprintf(b, "    %s %s %s\n", srcID, arrow, tgtID)
			}
		}
	}

	// Style product nodes
	for _, ni := range byTier[3] {
		nodeID := mermaidID(prefix, ni.id)
		fmt.Fprintf(b, "    style %s fill:#2ecc71,color:#fff,stroke:#27ae60\n", nodeID)
	}
	// Style primitives
	for _, ni := range byTier[0] {
		nodeID := mermaidID(prefix, ni.id)
		fmt.Fprintf(b, "    style %s fill:#95a5a6,color:#fff\n", nodeID)
	}

	fmt.Fprintf(b, "```\n\n")
}

// writeToolDependencyMermaid renders a simpler Mermaid from ToolSpec.DependsOn
// when a full FeatureGraph is not available.
func writeToolDependencyMermaid(b *strings.Builder, cr *CoordinateRequirement, idx int) {
	prefix := fmt.Sprintf("c%d", idx)

	fmt.Fprintf(b, "```mermaid\nflowchart TD\n")

	// Sort tools by tier
	tools := make([]ToolSpec, len(cr.Tools))
	copy(tools, cr.Tools)
	sortToolsByTierThenScore(tools)

	// Render nodes grouped by tier
	byTier := make(map[int][]ToolSpec)
	for _, ts := range tools {
		byTier[ts.Tier] = append(byTier[ts.Tier], ts)
	}

	tierNames := map[int]string{
		0: "Primitives",
		1: "Components",
		2: "Services",
		3: "Products",
	}

	for _, tier := range tierSectionOrder {
		items := byTier[tier]
		if len(items) == 0 {
			continue
		}
		subID := fmt.Sprintf("%s_t%d", prefix, tier)
		fmt.Fprintf(b, "    subgraph %s [\"%s\"]\n", subID, tierNames[tier])
		for _, ts := range items {
			nodeID := mermaidID(prefix, ts.Name)
			label := truncate(ts.Name, 40)
			fmt.Fprintf(b, "        %s[\"%s\\n(%s, %.2f)\"]\n", nodeID, label, string(ts.ToolType), ts.Score)
		}
		fmt.Fprintf(b, "    end\n")
	}

	// DependsOn edges
	for _, ts := range tools {
		for _, dep := range ts.DependsOn {
			src := mermaidID(prefix, ts.Name)
			tgt := mermaidID(prefix, dep)
			fmt.Fprintf(b, "    %s --> %s\n", src, tgt)
		}
	}

	fmt.Fprintf(b, "```\n\n")
}

// writeMVPPaths renders MVP build paths as ordered lists.
func writeMVPPaths(b *strings.Builder, cr *CoordinateRequirement) {
	var products []RequirementItem
	for _, item := range cr.Items {
		if item.Tier == 3 && len(item.MVPPath) > 0 {
			products = append(products, item)
		}
	}
	if len(products) == 0 {
		return
	}

	fmt.Fprintf(b, "### MVP Build Paths\n\n")
	for _, item := range products {
		fmt.Fprintf(b, "**%s**:\n", item.Title)
		for i, step := range item.MVPPath {
			fmt.Fprintf(b, "%d. `%s`\n", i+1, step)
		}
		fmt.Fprintf(b, "\n")
	}
}

// writeFeatureInventory renders a compact table of all features across coordinates.
func writeFeatureInventory(b *strings.Builder, doc *RequirementsDoc) {
	fmt.Fprintf(b, "---\n\n")
	fmt.Fprintf(b, "## Feature Inventory\n\n")
	fmt.Fprintf(b, "| Workstream | Tier | Type | Feature | Score |\n")
	fmt.Fprintf(b, "|------------|------|------|---------|-------|\n")

	for _, cr := range doc.Coordinates {
		displayName := cr.DisplayName
		if displayName == "" {
			displayName = cr.Name
		}
		// Sort items by tier then score for consistent output
		items := make([]RequirementItem, len(cr.Items))
		copy(items, cr.Items)
		sortItemsByTierThenScore(items)

		for _, item := range items {
			title := truncate(item.Title, 50)
			fmt.Fprintf(b, "| %s | %d | %s | %s | %.2f |\n",
				displayName, item.Tier, item.AssetType, title, item.Score)
		}
	}
	fmt.Fprintf(b, "\n")

	// Summary counts per type
	typeCounts := make(map[string]int)
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			typeCounts[item.AssetType]++
		}
	}
	if len(typeCounts) > 0 {
		fmt.Fprintf(b, "**Totals**: ")
		var parts []string
		for _, at := range assetTypeOrder {
			if c, ok := typeCounts[string(at)]; ok {
				parts = append(parts, fmt.Sprintf("%d %s", c, assetTypeSectionName[at]))
			}
		}
		fmt.Fprintf(b, "%s\n\n", strings.Join(parts, " | "))
	}
}

// writeEdgeLegend renders a legend explaining edge types in the diagrams.
func writeEdgeLegend(b *strings.Builder) {
	fmt.Fprintf(b, "---\n\n")
	fmt.Fprintf(b, "## Edge Legend\n\n")
	fmt.Fprintf(b, "| Arrow | Edge Type | Meaning |\n")
	fmt.Fprintf(b, "|-------|-----------|----------|\n")
	fmt.Fprintf(b, "| `-->` | requires | Higher tier depends on lower tier (same service) |\n")
	fmt.Fprintf(b, "| `-.->` | enables | Cross-service shared verb (adjacent tiers) |\n")
	fmt.Fprintf(b, "| `<-->` | extends | Lateral peer (same service + tier) |\n")
	fmt.Fprintf(b, "| `==>` | validates | Use case validates lower-tier feature |\n")
	fmt.Fprintf(b, "\n")
}

// writeSchemaConfig renders the aggregation schema configuration.
func writeSchemaConfig(b *strings.Builder, doc *RequirementsDoc) {
	fmt.Fprintf(b, "## Schema Configuration\n\n")
	fmt.Fprintf(b, "| Level | Name | Prune Threshold | Weight Floor | Max Items |\n")
	fmt.Fprintf(b, "|-------|------|-----------------|--------------|----------|\n")

	levelOrder := []AggregationLevel{
		LevelTriple, LevelTensor, LevelCoordinate,
		LevelGraph, LevelTool, LevelRequirement,
	}
	for _, lvl := range levelOrder {
		cfg, ok := doc.Schema.Levels[lvl]
		if !ok {
			continue
		}
		maxItems := "∞"
		if cfg.MaxItems > 0 {
			maxItems = fmt.Sprintf("%d", cfg.MaxItems)
		}
		fmt.Fprintf(b, "| %d | %s | %.0f%% | %.1f | %s |\n",
			int(lvl), lvl.String(), cfg.PruneThreshold*100, cfg.WeightFloor, maxItems)
	}
	fmt.Fprintf(b, "\n")
	fmt.Fprintf(b, "_Signal fidelity: %.1f%% — %.1f%% pruned by schema_\n\n",
		doc.Provenance.SignalFidelity*100,
		(1.0-doc.Provenance.SignalFidelity)*100)
}

// ---- Helpers ----

type nodeInfo struct {
	id    string
	label string
	tier  int
	score float64
}

// nodeTierFromType maps graph node types to tier numbers.
func nodeTierFromType(nt graph.NodeType) int {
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
		return 2
	}
}

// mermaidSanitizer replaces characters invalid in Mermaid node IDs.
var mermaidSanitizer = regexp.MustCompile(`[^a-zA-Z0-9_]`)

// mermaidID creates a valid Mermaid node ID from a prefix and a raw string.
func mermaidID(prefix, raw string) string {
	sanitized := mermaidSanitizer.ReplaceAllString(raw, "_")
	// Collapse multiple underscores
	for strings.Contains(sanitized, "__") {
		sanitized = strings.ReplaceAll(sanitized, "__", "_")
	}
	sanitized = strings.Trim(sanitized, "_")
	if len(sanitized) > 40 {
		sanitized = sanitized[:40]
	}
	return prefix + "_" + sanitized
}

// truncate shortens a string to maxLen with ellipsis.
func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}
