package planner

import (
	"fmt"
	"sort"
	"strings"
)

// FormatRequirementsMarkdown renders a full RequirementsDoc as agent-consumable markdown.
// The output includes: header, schema summary, per-coordinate sections with
// tool tables, dependency ordering, provenance, MVP paths, and phase timeline.
func FormatRequirementsMarkdown(doc *RequirementsDoc, config ...PlanConfig) string {
	if doc == nil {
		return ""
	}

	var cfg PlanConfig
	if len(config) > 0 {
		cfg = config[0]
	}

	var b strings.Builder

	// ---- Header ----
	name := doc.Metadata.Name
	if name == "" {
		name = "Untitled"
	}
	fmt.Fprintf(&b, "# Requirements: %s\n\n", name)
	fmt.Fprintf(&b, "_Generated from Lagrangian trajectory optimization._\n")
	fmt.Fprintf(&b, "_Schema: %s v%s | Fidelity: %.1f%% | %s_\n\n",
		doc.Schema.Name, doc.Schema.Version,
		doc.Provenance.SignalFidelity*100,
		doc.Metadata.GeneratedAt)

	// ---- Pipeline Summary ----
	fmt.Fprintf(&b, "## Pipeline Summary\n\n")
	fmt.Fprintf(&b, "| Level | Count | Description |\n")
	fmt.Fprintf(&b, "|-------|-------|-------------|\n")

	dims := doc.Metadata.TensorDimensions
	fmt.Fprintf(&b, "| Triples | %d | Raw (S,A,O) extractions |\n", doc.Provenance.TripleCount)
	fmt.Fprintf(&b, "| Tensor | %d | Nonzero cells in %d×%d×%d tensor (density: %.1f%%) |\n",
		doc.Provenance.TensorNonzeros, dims[0], dims[1], dims[2],
		doc.Metadata.TensorDensity*100)
	fmt.Fprintf(&b, "| Coordinates | %d | Tucker HOSVD latent workstreams |\n", doc.Provenance.CoordinateCount)
	fmt.Fprintf(&b, "| Graph Nodes | %d | Feature hierarchy (4-tier, typed edges) |\n", doc.Provenance.GraphNodeCount)
	fmt.Fprintf(&b, "| Tools | %d | Executable specifications (CLI, API, webhook, deploy) |\n", doc.Provenance.ToolCount)
	fmt.Fprintf(&b, "| Requirements | %d | Actionable items with full provenance |\n", doc.Provenance.RequirementCount)
	fmt.Fprintf(&b, "\n")

	if doc.Metadata.TotalAction > 0 {
		fmt.Fprintf(&b, "_Solver action: %.4f_\n\n", doc.Metadata.TotalAction)
	}

	// ---- Shared Prerequisites (cross-coordinate dependencies) ----
	if cfg.AllowSharedPrereqs {
		writeSharedPrereqs(&b, doc)
	}

	// ---- Interface Contracts (shared objects from Tucker tensor) ----
	if len(doc.Couplings) > 0 {
		writeInterfaceContracts(&b, doc.Couplings)
	}

	// ---- Per-Coordinate Sections ----
	for _, cr := range doc.Coordinates {
		writeCoordinateSection(&b, &cr)
	}

	// ---- Phases ----
	if len(doc.Phases) > 0 {
		writePhases(&b, doc)
	}

	// ---- Provenance Audit ----
	writeProvenanceAudit(&b, doc)

	return b.String()
}

// FormatCoordinateMarkdown renders a single CoordinateRequirement as a
// standalone markdown document with full context header.
// Used by --split to produce one file per workstream.
func FormatCoordinateMarkdown(doc *RequirementsDoc, coordIdx int) string {
	if doc == nil || coordIdx < 0 || coordIdx >= len(doc.Coordinates) {
		return ""
	}

	cr := &doc.Coordinates[coordIdx]
	var b strings.Builder

	// ---- Standalone Header ----
	name := doc.Metadata.Name
	if name == "" {
		name = "Untitled"
	}
	displayName := cr.DisplayName
	if displayName == "" {
		displayName = cr.Name
	}

	fmt.Fprintf(&b, "# Workstream: %s\n\n", displayName)
	fmt.Fprintf(&b, "_Part of: %s | Coordinate: `%s`_\n", name, cr.Name)
	fmt.Fprintf(&b, "_Generated: %s | Schema: %s | Fidelity: %.1f%%_\n\n",
		doc.Metadata.GeneratedAt, doc.Schema.Name, doc.Provenance.SignalFidelity*100)

	// ---- Context ----
	fmt.Fprintf(&b, "## Context\n\n")
	fmt.Fprintf(&b, "This workstream was discovered by Tucker HOSVD decomposition of the service-action-object tensor.\n")
	fmt.Fprintf(&b, "Mass: %.2f (higher = more development effort), Damping: %.2f (higher = more friction/coupling).\n\n",
		cr.Mass, cr.Damping)

	// ---- Tool Specifications ----
	writeToolTable(&b, cr.Tools)

	// ---- Requirements (with provenance) ----
	writeRequirementItems(&b, cr.Items)

	// ---- Phase Timeline for this coordinate ----
	if len(doc.Phases) > 0 {
		fmt.Fprintf(&b, "## Phase Timeline\n\n")
		fmt.Fprintf(&b, "| Phase | Progress | Force |\n")
		fmt.Fprintf(&b, "|-------|----------|-------|\n")
		for _, phase := range doc.Phases {
			for _, pc := range phase.Coordinates {
				if pc.Name == cr.Name {
					fmt.Fprintf(&b, "| %d | %.0f%% → %.0f%% | %.1f |\n",
						phase.Phase, pc.Start*100, pc.End*100, pc.Force)
				}
			}
		}
		fmt.Fprintf(&b, "\n")
	}

	// ---- Per-item provenance ----
	writeItemProvenance(&b, cr.Items)

	return b.String()
}

// ---- Internal rendering helpers ----

// writeCoordinateSection renders one coordinate section in the master doc.
func writeCoordinateSection(b *strings.Builder, cr *CoordinateRequirement) {
	fmt.Fprintf(b, "---\n\n")

	displayName := cr.DisplayName
	if displayName == "" {
		displayName = cr.Name
	}
	fmt.Fprintf(b, "## Workstream: %s\n\n", displayName)
	fmt.Fprintf(b, "**Coordinate**: `%s` | **Mass**: %.2f | **Damping**: %.2f\n",
		cr.Name, cr.Mass, cr.Damping)

	if cr.GraphMetrics != nil {
		gm := cr.GraphMetrics
		fmt.Fprintf(b, "**Graph**: %d nodes, %d edges, depth=%d, density=%.2f\n",
			gm.NodeCount, gm.EdgeCount, gm.MaxDepth, gm.Density)
	}
	fmt.Fprintf(b, "\n")

	// Tool table
	writeToolTable(b, cr.Tools)

	// Requirements grouped by tier
	writeRequirementItems(b, cr.Items)
}

// writeToolTable renders the tool specification table.
func writeToolTable(b *strings.Builder, tools []ToolSpec) {
	if len(tools) == 0 {
		return
	}

	fmt.Fprintf(b, "### Tool Specifications\n\n")
	fmt.Fprintf(b, "| Tool | Type | Tier | Score | Depends On |\n")
	fmt.Fprintf(b, "|------|------|------|-------|------------|\n")

	sortToolsByTierThenScore(tools)

	for _, ts := range tools {
		deps := "—"
		if len(ts.DependsOn) > 0 {
			deps = strings.Join(ts.DependsOn, ", ")
		}
		fmt.Fprintf(b, "| `%s` | %s | %d | %.2f | %s |\n",
			ts.Name, string(ts.ToolType), ts.Tier, ts.Score, deps)
	}
	fmt.Fprintf(b, "\n")
}

// writeRequirementItems renders the hierarchical requirement checklist.
func writeRequirementItems(b *strings.Builder, items []RequirementItem) {
	if len(items) == 0 {
		return
	}

	fmt.Fprintf(b, "### Requirements\n\n")

	sortItemsByTierThenScore(items)

	// Group by tier
	byTier := make(map[int][]RequirementItem)
	for _, item := range items {
		byTier[item.Tier] = append(byTier[item.Tier], item)
	}

	for _, tier := range tierSectionOrder {
		tierItems := byTier[tier]
		if len(tierItems) == 0 {
			continue
		}

		sectionName := tierSectionName[tier]
		fmt.Fprintf(b, "#### Tier %d — %s\n\n", tier, sectionName)

		for _, item := range tierItems {
			fmt.Fprintf(b, "- [ ] **%s** (%s, score=%.2f)\n", item.Title, item.AssetType, item.Score)

			// Inputs from tool spec (rendered inline)
			writeItemInputsOutputs(b, item)

			// Dependencies
			if len(item.DependsOn) > 0 {
				fmt.Fprintf(b, "  - Depends on: %s\n", strings.Join(item.DependsOn, ", "))
			}

			// MVP path for products (tier 3)
			if tier == 3 && len(item.MVPPath) > 0 {
				fmt.Fprintf(b, "  - MVP build path:\n")
				for i, step := range item.MVPPath {
					fmt.Fprintf(b, "    %d. `%s`\n", i+1, step)
				}
			}

			// Solution approach
			if tier == 3 && item.Solution != "" {
				fmt.Fprintf(b, "  - **Solution**: %s\n", item.Solution)
			}

			// MVP composition
			if tier == 3 && len(item.MVPComposition) > 0 {
				var parts []string
				for label, count := range item.MVPComposition {
					parts = append(parts, fmt.Sprintf("%d %s", count, label))
				}
				sort.Strings(parts)
				fmt.Fprintf(b, "  - MVP scope: %s\n", strings.Join(parts, ", "))
			}

			// Integration contracts
			if len(item.IntegrationObjects) > 0 {
				fmt.Fprintf(b, "  - Integration contracts: `%s`\n",
					strings.Join(item.IntegrationObjects, "`, `"))
			}

			// Effort signal
			if item.EffortSignal != nil {
				fmt.Fprintf(b, "  - Effort: mass=%.2f, peak force=%.1f\n",
					item.EffortSignal.Mass, item.EffortSignal.Force)
			}

			// Acceptance criteria
			if item.AcceptanceCriteria != "" {
				fmt.Fprintf(b, "  - **Acceptance**: %s\n", item.AcceptanceCriteria)
			}

			// Verification criteria
			if item.VerificationCriteria != "" {
				fmt.Fprintf(b, "  - **Verify**: %s\n", item.VerificationCriteria)
			}

			// Provenance inline (compact)
			writeInlineProvenance(b, &item.Provenance)
		}
		fmt.Fprintf(b, "\n")
	}
}

// writeItemInputsOutputs renders input/output/invocation/category for any
// requirement item. I/O is sourced from RequirementItem.Inputs/Outputs
// (populated by ToolSpec → RequirementItem threading in BuildRequirementsDoc).
func writeItemInputsOutputs(b *strings.Builder, item RequirementItem) {
	// Category context
	if item.Category != "" {
		fmt.Fprintf(b, "  - Category: %s\n", item.Category)
	}

	// Invocation hint
	if item.Invocation != "" {
		fmt.Fprintf(b, "  - Invocation: `%s`\n", item.Invocation)
	}

	// Inputs
	if len(item.Inputs) > 0 {
		var names []string
		for _, p := range item.Inputs {
			req := ""
			if p.Required {
				req = ", required"
			}
			names = append(names, fmt.Sprintf("`%s` (%s%s)", p.Name, p.Type, req))
		}
		fmt.Fprintf(b, "  - Inputs: %s\n", strings.Join(names, ", "))
	}

	// Outputs
	if len(item.Outputs) > 0 {
		var names []string
		for _, p := range item.Outputs {
			names = append(names, fmt.Sprintf("`%s` (%s)", p.Name, p.Type))
		}
		fmt.Fprintf(b, "  - Outputs: %s\n", strings.Join(names, ", "))
	}
}

// writeInlineProvenance renders a compact provenance chain on one line.
func writeInlineProvenance(b *strings.Builder, pc *ProvenanceChain) {
	var parts []string

	if pc.TripleRef != nil {
		parts = append(parts, fmt.Sprintf("%s/%s/%s (weight=%.2f)",
			pc.TripleRef.Service, pc.TripleRef.Action, pc.TripleRef.Object, pc.TripleRef.Weight))
	}
	if pc.TensorRef != nil {
		parts = append(parts, fmt.Sprintf("tensor[%d,%d,%d]",
			pc.TensorRef.ServiceIdx, pc.TensorRef.ActionIdx, pc.TensorRef.ObjectIdx))
	}
	if pc.CoordinateRef != nil {
		parts = append(parts, fmt.Sprintf("%s (svcW=%.2f)",
			pc.CoordinateRef.Name, pc.CoordinateRef.ServiceWeight))
	}
	if pc.GraphRef != nil {
		parts = append(parts, fmt.Sprintf("%s/tier%d (score=%.2f)",
			pc.GraphRef.NodeType, pc.GraphRef.Tier, pc.GraphRef.Score))
	}

	if len(parts) > 0 {
		fmt.Fprintf(b, "  - Provenance: %s\n", strings.Join(parts, " → "))
	}
}

// writePhases renders the development phases section.
func writePhases(b *strings.Builder, doc *RequirementsDoc) {
	fmt.Fprintf(b, "---\n\n")
	fmt.Fprintf(b, "## Development Phases\n\n")

	for _, phase := range doc.Phases {
		fmt.Fprintf(b, "### Phase %d", phase.Phase)
		if phase.TimeRange[0] != 0 || phase.TimeRange[1] != 0 {
			fmt.Fprintf(b, " (t=%.2f → %.2f)", phase.TimeRange[0], phase.TimeRange[1])
		}
		fmt.Fprintf(b, "\n\n")

		if phase.PhaseType != "" {
			fmt.Fprintf(b, "**Mode**: %s\n\n", capitalizeFirst(phase.PhaseType))
		}
		if phase.Guidance != "" {
			fmt.Fprintf(b, "> %s\n\n", phase.Guidance)
		}

		if len(phase.Coordinates) == 0 {
			fmt.Fprintf(b, "**Stabilization** — all workstreams at target.\n\n")
			continue
		}

		fmt.Fprintf(b, "| Workstream | From | To | Delta | Force | Requirements |\n")
		fmt.Fprintf(b, "|------------|------|----|-------|-------|--------------|\n")
		for _, pc := range phase.Coordinates {
			fmt.Fprintf(b, "| %s | %.0f%% | %.0f%% | +%.0f%% | %.1f | %d |\n",
				pc.Name, pc.Start*100, pc.End*100, pc.Delta*100, pc.Force, pc.ItemCount)
		}
		fmt.Fprintf(b, "\n")
	}
}

// writeProvenanceAudit renders the provenance audit trail section.
func writeProvenanceAudit(b *strings.Builder, doc *RequirementsDoc) {
	fmt.Fprintf(b, "---\n\n")
	fmt.Fprintf(b, "## Provenance Audit\n\n")

	complete, gaps := VerifyProvenance(doc)
	total := complete + gaps
	pct := 0.0
	if total > 0 {
		pct = float64(complete) / float64(total) * 100
	}

	fmt.Fprintf(b, "| Metric | Value |\n")
	fmt.Fprintf(b, "|--------|-------|\n")
	fmt.Fprintf(b, "| Complete chains (triple → tool) | %d / %d (%.1f%%) |\n", complete, total, pct)
	fmt.Fprintf(b, "| Gaps | %d |\n", gaps)
	fmt.Fprintf(b, "| Signal fidelity | %.1f%% |\n", doc.Provenance.SignalFidelity*100)

	pruned := 1.0 - doc.Provenance.SignalFidelity
	if pruned < 0 {
		pruned = 0
	}
	fmt.Fprintf(b, "| Schema pruning | %.1f%% of signal pruned |\n", pruned*100)
	fmt.Fprintf(b, "\n")
}

// writeItemProvenance renders a detailed provenance section for standalone files.
func writeItemProvenance(b *strings.Builder, items []RequirementItem) {
	if len(items) == 0 {
		return
	}

	fmt.Fprintf(b, "## Provenance\n\n")
	for _, item := range items {
		pc := &item.Provenance
		fmt.Fprintf(b, "**%s**\n", item.Title)

		if pc.TripleRef != nil {
			fmt.Fprintf(b, "- Triple: `%s` / `%s` / `%s` (weight=%.2f)\n",
				pc.TripleRef.Service, pc.TripleRef.Action, pc.TripleRef.Object, pc.TripleRef.Weight)
		}
		if pc.TensorRef != nil {
			fmt.Fprintf(b, "- Tensor: [%d, %d, %d] (value=%.2f)\n",
				pc.TensorRef.ServiceIdx, pc.TensorRef.ActionIdx, pc.TensorRef.ObjectIdx, pc.TensorRef.Value)
		}
		if pc.CoordinateRef != nil {
			fmt.Fprintf(b, "- Coordinate: `%s` (svcW=%.2f, actL=%.2f, mass=%.2f, damping=%.2f)\n",
				pc.CoordinateRef.Name, pc.CoordinateRef.ServiceWeight,
				pc.CoordinateRef.ActionLoading, pc.CoordinateRef.Mass, pc.CoordinateRef.Damping)
		}
		if pc.GraphRef != nil {
			fmt.Fprintf(b, "- Graph: node `%s` type=%s tier=%d (score=%.2f)\n",
				pc.GraphRef.NodeID, pc.GraphRef.NodeType, pc.GraphRef.Tier, pc.GraphRef.Score)
		}
		if pc.ToolRef != nil {
			fmt.Fprintf(b, "- Tool: `%s` (%s)\n",
				pc.ToolRef.ToolName, string(pc.ToolRef.ToolType))
		}
		fmt.Fprintf(b, "\n")
	}
}

// writeInterfaceContracts renders shared objects between coordinate couplings.
func writeInterfaceContracts(b *strings.Builder, couplings []CouplingSpec) {
	// Filter to couplings that have SharedObjects
	var withObjects []CouplingSpec
	for _, c := range couplings {
		if len(c.SharedObjects) > 0 && len(c.Coordinates) >= 2 {
			withObjects = append(withObjects, c)
		}
	}
	if len(withObjects) == 0 {
		return
	}

	fmt.Fprintf(b, "## Interface Contracts\n\n")
	fmt.Fprintf(b, "_Shared data objects coupling workstreams — derived from Tucker core tensor._\n\n")

	for _, c := range withObjects {
		fmt.Fprintf(b, "- **%s** ↔ **%s** (strength=%.1f)\n",
			c.Coordinates[0], c.Coordinates[1], c.Strength)
		for _, obj := range c.SharedObjects {
			fmt.Fprintf(b, "  - `%s`\n", obj)
		}
	}
	fmt.Fprintf(b, "\n")
}

// writeSharedPrereqs renders a section listing cross-coordinate dangling dependencies.
// When AllowSharedPrereqs is enabled, this shows items that depend on items in other coordinates.
func writeSharedPrereqs(b *strings.Builder, doc *RequirementsDoc) {
	// Build per-coordinate item index
	coordByItem := make(map[string]string) // item ID → coord name
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			coordByItem[item.ID] = cr.Name
		}
	}

	// Find cross-coordinate deps
	type crossDep struct {
		fromCoord string
		fromItem  string
		toCoord   string
		depID     string
	}
	var cross []crossDep
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			for _, dep := range item.DependsOn {
				depCoord, ok := coordByItem[dep]
				if ok && depCoord != cr.Name {
					cross = append(cross, crossDep{
						fromCoord: cr.Name,
						fromItem:  item.ID,
						toCoord:   depCoord,
						depID:     dep,
					})
				}
			}
		}
	}

	if len(cross) == 0 {
		return
	}

	fmt.Fprintf(b, "## Shared Prerequisites\n\n")
	fmt.Fprintf(b, "_Cross-coordinate dependencies that require coordination between workstreams._\n\n")
	fmt.Fprintf(b, "| From (coord) | Item | Depends On (coord) | Dependency |\n")
	fmt.Fprintf(b, "|---|---|---|---|\n")
	for _, cd := range cross {
		fmt.Fprintf(b, "| %s | `%s` | %s | `%s` |\n",
			cd.fromCoord, cd.fromItem, cd.toCoord, cd.depID)
	}
	fmt.Fprintf(b, "\n")
}
