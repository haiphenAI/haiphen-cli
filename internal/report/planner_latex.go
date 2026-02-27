package report

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/haiphen/haiphen-cli/internal/planner"
)

// MermaidToTikZ converts a Mermaid flowchart string to LaTeX TikZ commands.
// Handles: subgraph → scope, node definitions → \node, edges → \draw.
// This is a best-effort converter for simple Mermaid DAGs.
func MermaidToTikZ(mermaid string) string {
	if mermaid == "" {
		return ""
	}

	var b strings.Builder
	b.WriteString("\\begin{tikzpicture}[node distance=2cm, auto,\n")
	b.WriteString("  every node/.style={draw, rounded corners, minimum height=1cm, minimum width=2.5cm, font=\\small}]\n")

	lines := strings.Split(mermaid, "\n")
	nodePositions := make(map[string]int)
	nodeCount := 0
	var edges []string

	// Node pattern: A[Label] or A(Label) or A{Label}
	nodeRe := regexp.MustCompile(`^\s*([A-Za-z0-9_]+)\s*[\[\({]([^}\]\)]+)[\]\)}]`)
	// Edge pattern: A --> B or A -->|label| B or A --- B
	edgeRe := regexp.MustCompile(`^\s*([A-Za-z0-9_]+)\s*(-+>|-->|---|==>)\s*(?:\|([^|]*)\|\s*)?([A-Za-z0-9_]+)`)
	// Subgraph pattern
	subgraphRe := regexp.MustCompile(`^\s*subgraph\s+(.+)`)

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || line == "```" || strings.HasPrefix(line, "graph ") || strings.HasPrefix(line, "flowchart ") {
			continue
		}

		if subgraphRe.MatchString(line) {
			matches := subgraphRe.FindStringSubmatch(line)
			b.WriteString(fmt.Sprintf("\n  %% Subgraph: %s\n", EscapeLatex(matches[1])))
			b.WriteString("  \\begin{scope}[on background layer]\n")
			continue
		}
		if line == "end" {
			b.WriteString("  \\end{scope}\n")
			continue
		}

		// Parse edges (must check before nodes since nodes can appear in edge lines)
		if m := edgeRe.FindStringSubmatch(line); m != nil {
			from, to := m[1], m[4]
			label := m[3]
			// Register nodes if not seen
			for _, n := range []string{from, to} {
				if _, ok := nodePositions[n]; !ok {
					nodePositions[n] = nodeCount
					nodeCount++
				}
			}
			edgeStr := fmt.Sprintf("  \\draw[->] (%s) -- (%s)", from, to)
			if label != "" {
				edgeStr += fmt.Sprintf(" node[midway, above, draw=none, font=\\tiny] {%s}", EscapeLatex(label))
			}
			edgeStr += ";"
			edges = append(edges, edgeStr)
			continue
		}

		// Parse node definitions
		if m := nodeRe.FindStringSubmatch(line); m != nil {
			nodeID := m[1]
			nodeLabel := m[2]
			if _, ok := nodePositions[nodeID]; !ok {
				nodePositions[nodeID] = nodeCount
				nodeCount++
			}
			// Position: stack vertically with horizontal offset for variety
			row := nodePositions[nodeID] / 3
			col := nodePositions[nodeID] % 3
			b.WriteString(fmt.Sprintf("  \\node (%s) at (%dcm, -%dcm) {%s};\n",
				nodeID, col*4, row*2, EscapeLatex(nodeLabel)))
		}
	}

	// Write edges
	if len(edges) > 0 {
		b.WriteString("\n")
		for _, e := range edges {
			b.WriteString(e + "\n")
		}
	}

	b.WriteString("\\end{tikzpicture}\n")
	return b.String()
}

// ParseMermaidBlocks extracts Mermaid code blocks from a markdown string,
// keyed by the most recent ## heading. Returns map[sectionName]→mermaidCode.
func ParseMermaidBlocks(md string) map[string]string {
	result := make(map[string]string)
	lines := strings.Split(md, "\n")
	currentSection := ""
	inMermaid := false
	var mermaidBuf strings.Builder

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			currentSection = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			continue
		}
		if trimmed == "```mermaid" {
			inMermaid = true
			mermaidBuf.Reset()
			continue
		}
		if inMermaid && trimmed == "```" {
			inMermaid = false
			if currentSection != "" {
				result[currentSection] = strings.TrimSpace(mermaidBuf.String())
			}
			continue
		}
		if inMermaid {
			mermaidBuf.WriteString(line + "\n")
		}
	}
	return result
}

// RequirementsToLaTeX renders a RequirementsDoc as LaTeX sections.
// An optional TrajectoryData adds a Solver Dynamics section.
func RequirementsToLaTeX(doc *planner.RequirementsDoc, trajectory ...*planner.TrajectoryData) string {
	if doc == nil || len(doc.Coordinates) == 0 {
		return ""
	}

	var b strings.Builder

	// Architecture Overview section
	b.WriteString("\\section{Architecture Overview}\n\n")
	b.WriteString(fmt.Sprintf("The lagrangian planner identified \\textbf{%d coordinates} (workstreams) ", len(doc.Coordinates)))
	b.WriteString(fmt.Sprintf("containing \\textbf{%d requirements} with full provenance chains.\n\n", doc.Provenance.RequirementCount))

	if doc.Provenance.TripleCount > 0 {
		b.WriteString("\\begin{tabular}{ll}\n")
		b.WriteString("\\hline\n")
		b.WriteString("\\textbf{Pipeline Level} & \\textbf{Count} \\\\\n")
		b.WriteString("\\hline\n")
		b.WriteString(fmt.Sprintf("Raw triples & %d \\\\\n", doc.Provenance.TripleCount))
		b.WriteString(fmt.Sprintf("Tensor nonzeros & %d \\\\\n", doc.Provenance.TensorNonzeros))
		b.WriteString(fmt.Sprintf("Coordinates & %d \\\\\n", doc.Provenance.CoordinateCount))
		b.WriteString(fmt.Sprintf("Graph nodes & %d \\\\\n", doc.Provenance.GraphNodeCount))
		b.WriteString(fmt.Sprintf("Graph edges & %d \\\\\n", doc.Provenance.GraphEdgeCount))
		b.WriteString(fmt.Sprintf("Tool specs & %d \\\\\n", doc.Provenance.ToolCount))
		b.WriteString(fmt.Sprintf("Requirements & %d \\\\\n", doc.Provenance.RequirementCount))
		b.WriteString("\\hline\n")
		b.WriteString("\\end{tabular}\n\n")
	}

	// Implementation Workstreams section
	b.WriteString("\\section{Implementation Workstreams}\n\n")

	for i, coord := range doc.Coordinates {
		b.WriteString(fmt.Sprintf("\\subsection{Workstream %d: %s}\n\n", i+1, EscapeLatex(coord.DisplayName)))
		b.WriteString(fmt.Sprintf("Mass: %.3f \\quad Damping: %.3f\n\n", coord.Mass, coord.Damping))

		if len(coord.Tools) > 0 {
			b.WriteString("\\paragraph{Tools}\n")
			b.WriteString("\\begin{itemize}\n")
			for _, t := range coord.Tools {
				b.WriteString(fmt.Sprintf("  \\item \\texttt{%s} (%s): %s\n",
					EscapeLatex(t.Name), EscapeLatex(string(t.ToolType)), EscapeLatex(t.Description)))
			}
			b.WriteString("\\end{itemize}\n\n")
		}

		if len(coord.Items) > 0 {
			b.WriteString("\\paragraph{Requirements}\n")
			b.WriteString("\\begin{enumerate}\n")
			for _, item := range coord.Items {
				b.WriteString(fmt.Sprintf("  \\item \\textbf{%s} (Tier %d, Score %.2f)\\\\\n",
					EscapeLatex(item.Title), item.Tier, item.Score))
				b.WriteString(fmt.Sprintf("  %s\n", EscapeLatex(item.Description)))
				if len(item.DependsOn) > 0 {
					deps := strings.Join(item.DependsOn, ", ")
					b.WriteString(fmt.Sprintf("  \\\\\\textit{Depends on: %s}\n", EscapeLatex(deps)))
				}
				if item.Solution != "" {
					b.WriteString(fmt.Sprintf("  \\\\\\textit{Solution: %s}\n", EscapeLatex(item.Solution)))
				}
				if len(item.MVPComposition) > 0 {
					var parts []string
					for label, count := range item.MVPComposition {
						parts = append(parts, fmt.Sprintf("%d %s", count, label))
					}
					sort.Strings(parts)
					b.WriteString(fmt.Sprintf("  \\\\MVP scope: %s\n", EscapeLatex(strings.Join(parts, ", "))))
				}
				if len(item.IntegrationObjects) > 0 {
					b.WriteString(fmt.Sprintf("  \\\\Integration: \\texttt{%s}\n",
						EscapeLatex(strings.Join(item.IntegrationObjects, ", "))))
				}
				if item.EffortSignal != nil {
					b.WriteString(fmt.Sprintf("  \\\\Effort: mass=%.2f, peak force=%.1f\n",
						item.EffortSignal.Mass, item.EffortSignal.Force))
				}
			}
			b.WriteString("\\end{enumerate}\n\n")
		}
	}

	// MVP Roadmap section
	if len(doc.Phases) > 0 {
		b.WriteString("\\section{MVP Roadmap}\n\n")
		b.WriteString("\\begin{tabular}{ccccc}\n")
		b.WriteString("\\hline\n")
		b.WriteString("\\textbf{Phase} & \\textbf{Time} & \\textbf{Coordinate} & \\textbf{Progress} & \\textbf{Items} \\\\\n")
		b.WriteString("\\hline\n")
		for _, phase := range doc.Phases {
			for _, pc := range phase.Coordinates {
				if pc.Delta > 0.01 {
					b.WriteString(fmt.Sprintf("P%d & %.1f--%.1f & %s & %.0f\\%%$\\to$%.0f\\%% & %d \\\\\n",
						phase.Phase, phase.TimeRange[0], phase.TimeRange[1],
						EscapeLatex(pc.Name), pc.Start*100, pc.End*100, pc.ItemCount))
				}
			}
		}
		b.WriteString("\\hline\n")
		b.WriteString("\\end{tabular}\n\n")
	}

	// Tool Coverage section
	b.WriteString("\\section{Tool Coverage}\n\n")
	cliCount, apiCount, webhookCount, otherCount := 0, 0, 0, 0
	for _, coord := range doc.Coordinates {
		for _, t := range coord.Tools {
			switch t.ToolType {
			case planner.ToolCLI:
				cliCount++
			case planner.ToolAPI:
				apiCount++
			case planner.ToolWebhook:
				webhookCount++
			default:
				otherCount++
			}
		}
	}
	b.WriteString("\\begin{tabular}{lr}\n")
	b.WriteString("\\hline\n")
	b.WriteString("\\textbf{Tool Type} & \\textbf{Count} \\\\\n")
	b.WriteString("\\hline\n")
	b.WriteString(fmt.Sprintf("CLI Commands & %d \\\\\n", cliCount))
	b.WriteString(fmt.Sprintf("API Endpoints & %d \\\\\n", apiCount))
	b.WriteString(fmt.Sprintf("Webhook Handlers & %d \\\\\n", webhookCount))
	b.WriteString(fmt.Sprintf("Composite/Other & %d \\\\\n", otherCount))
	b.WriteString("\\hline\n")
	b.WriteString("\\end{tabular}\n\n")

	// Solver Dynamics section (from trajectory sidecar)
	if len(trajectory) > 0 && trajectory[0] != nil {
		traj := trajectory[0]
		b.WriteString("\\section{Solver Dynamics}\n\n")

		convStr := "converged"
		if !traj.Converged {
			convStr = "did not converge"
		}
		b.WriteString(fmt.Sprintf("BVP solver %s in %d iterations. ", convStr, traj.Iterations))
		b.WriteString(fmt.Sprintf("Classical action $S = %.4f$, EOM residual $= %.2e$.\n\n",
			traj.ClassicalAction, traj.EOMResidual))

		// Phase force table
		if len(traj.Phases) > 0 {
			b.WriteString("\\begin{tabular}{ccc}\n\\hline\n")
			b.WriteString("\\textbf{Phase} & \\textbf{Time} & \\textbf{Peak Force} \\\\\n\\hline\n")
			for _, phase := range traj.Phases {
				maxForce, maxCoord := 0.0, ""
				for name, f := range phase.Forces {
					if f > maxForce {
						maxForce = f
						maxCoord = name
					}
				}
				t0, t1 := 0.0, 0.0
				if len(phase.Time) >= 2 {
					t0, t1 = phase.Time[0], phase.Time[1]
				}
				b.WriteString(fmt.Sprintf("P%d & %.2f--%.2f & %.1f (%s) \\\\\n",
					phase.Phase, t0, t1, maxForce, EscapeLatex(maxCoord)))
			}
			b.WriteString("\\hline\n\\end{tabular}\n\n")
		}

		// Coordinate evolution
		if len(traj.Coordinates) > 0 {
			b.WriteString("\\paragraph{Coordinate Evolution}\n\\begin{itemize}\n")
			for _, tc := range traj.Coordinates {
				if len(tc.Values) > 0 {
					b.WriteString(fmt.Sprintf("  \\item \\textbf{%s}: %.3f $\\to$ %.3f\n",
						EscapeLatex(tc.Name), tc.Values[0], tc.Values[len(tc.Values)-1]))
				}
			}
			b.WriteString("\\end{itemize}\n\n")
		}
	}

	return b.String()
}

// PlanReportContext holds all data needed to render a plan report.
type PlanReportContext struct {
	EntityName     string
	Problem        string
	Solution       string
	Services       map[string]float64 // service key → score
	Findings       map[string]string  // service key → finding description
	EntityContext  string             // crawled text snippet for abstract/intro enrichment
	MermaidDiagrams map[string]string // section name → mermaid code (from architecture.md)
}

// humanizeWorkstream converts snake_case display names to Title Case.
func humanizeWorkstream(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	words := strings.Fields(s)
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// plannerServiceRegistry is the single source of truth for service display metadata
// in planner reports. Uses the package-level ServiceMeta type from report.go.
// Add new services here — all planner rendering (TikZ pipeline, tables, branding) reads from this.
var plannerServiceRegistry = map[string]ServiceMeta{
	"secure":   {Key: "secure", Label: "Secure", Color: "haiphenRed", Desc: "CVE matching \\& vulnerability assessment"},
	"network":  {Key: "network", Label: "Network", Color: "haiphenBlue", Desc: "Protocol analysis \\& traffic inspection"},
	"graph":    {Key: "graph", Label: "Graph", Color: "haiphenPurple", Desc: "Entity intelligence \\& relationship mapping"},
	"risk":     {Key: "risk", Label: "Risk", Color: "haiphenAmber", Desc: "Monte Carlo risk simulation \\& VaR"},
	"causal":   {Key: "causal", Label: "Causal", Color: "haiphenTeal", Desc: "DAG builder \\& root-cause inference"},
	"supply":   {Key: "supply", Label: "Supply", Color: "haiphenBlue", Desc: "Counterparty risk scoring"},
	"platform": {Key: "platform", Label: "Platform", Color: "haiphenBlue", Desc: "Brokerage integration \\& trade execution"},
	"prospect": {Key: "prospect", Label: "Prospect", Color: "haiphenPurple", Desc: "Automated infrastructure research"},
}

// servicePipelineOrder defines the left-to-right rendering order for the TikZ pipeline.
// Services not in this list are appended at the end in alphabetical order.
var servicePipelineOrder = []string{"secure", "network", "causal", "risk", "graph", "supply", "platform", "prospect"}

// getServiceMeta returns metadata for a service key, with auto-generated fallbacks
// for services not in the registry (so new services render without code changes).
func getServiceMeta(key string) ServiceMeta {
	if m, ok := plannerServiceRegistry[key]; ok {
		return m
	}
	// Auto-generate: capitalize key as label, default color, empty desc
	label := key
	if len(key) > 0 {
		label = strings.ToUpper(key[:1]) + key[1:]
	}
	return ServiceMeta{Label: label, Color: "haiphenBlue", Desc: ""}
}

// serviceLabel returns the human-friendly label for a service key.
func serviceLabel(key string) string { return getServiceMeta(key).Label }

// serviceColor returns the LaTeX color for a service key.
func serviceColor(key string) string { return getServiceMeta(key).Color }

// serviceDesc returns a short description for a service key.
func serviceDesc(key string) string { return getServiceMeta(key).Desc }

// RenderPlanReport generates a 4-page, two-column implementation proposal
// matching the professional density of the prospect security report.
// No solver internals — this is a client teaser, not a technical document.
func RenderPlanReport(entityName string, doc *planner.RequirementsDoc, traj *planner.TrajectoryData, ctx ...*PlanReportContext) string {
	var b strings.Builder
	date := time.Now().Format("2006-01-02")

	var pctx *PlanReportContext
	if len(ctx) > 0 && ctx[0] != nil {
		pctx = ctx[0]
	}
	problem, solution := "", ""
	if pctx != nil {
		problem = pctx.Problem
		solution = pctx.Solution
		if entityName == "" || entityName == "Report" {
			entityName = pctx.EntityName
		}
	}

	// Count assets
	nCLI, nAPI, nWebhook, nFeature, nUseCase := 0, 0, 0, 0, 0
	if doc != nil {
		for _, coord := range doc.Coordinates {
			for _, item := range coord.Items {
				switch item.AssetType {
				case "cli_command":
					nCLI++
				case "api_endpoint":
					nAPI++
				case "webhook_event":
					nWebhook++
				case "feature", "step":
					nFeature++
				case "use_case":
					nUseCase++
				}
			}
		}
	}
	nWorkstreams := 0
	if doc != nil {
		nWorkstreams = len(doc.Coordinates)
	}

	// Sort services by score
	type svcEntry struct {
		key   string
		score float64
	}
	var svcs []svcEntry
	if pctx != nil {
		for k, v := range pctx.Services {
			svcs = append(svcs, svcEntry{k, v})
		}
		sort.Slice(svcs, func(i, j int) bool { return svcs[i].score > svcs[j].score })
	}

	// ─── Preamble (identical to report.tex.tmpl) ───
	b.WriteString(`\documentclass[10pt,twocolumn]{article}
\usepackage[margin=0.75in,top=1in,bottom=0.8in]{geometry}
\usepackage{tikz}
\usetikzlibrary{positioning,backgrounds}
\usepackage{pgfplots}
\pgfplotsset{compat=1.18}
\usepackage{booktabs}
\usepackage{hyperref}
\usepackage{fancyhdr}
\usepackage{xcolor}
\usepackage{lastpage}
\usepackage{enumitem}
\usepackage{tabularx}
\usepackage{graphicx}
\usepackage{caption}
\usepackage{amsmath}

\definecolor{haiphenBlue}{HTML}{5A9BD4}
\definecolor{haiphenTeal}{HTML}{10B981}
\definecolor{haiphenPurple}{HTML}{8B5CF6}
\definecolor{haiphenAmber}{HTML}{F59E0B}
\definecolor{haiphenRed}{HTML}{EF4444}
\definecolor{haiphenBg}{HTML}{F8FAFC}
\definecolor{haiphenGray}{HTML}{64748B}

\pagestyle{fancy}
\fancyhf{}
\fancyhead[L]{\small\textcolor{haiphenBlue}{\textbf{Haiphen Intelligence Platform}}}
\fancyhead[R]{\small\textcolor{gray}{Confidential}}
\fancyfoot[C]{\small Page \thepage\ of \pageref{LastPage}}
\renewcommand{\headrulewidth}{0.4pt}
\renewcommand{\footrulewidth}{0pt}

\hypersetup{colorlinks=true,linkcolor=haiphenBlue,urlcolor=haiphenBlue}

\begin{document}

`)

	// ─── PAGE 1: Title + Abstract + Introduction (full-width header, then two-col) ───
	b.WriteString("\\twocolumn[{%\n\\begin{center}\n")
	b.WriteString(fmt.Sprintf("{\\LARGE\\textbf{Implementation Proposal}}\\\\[4pt]\n"))
	b.WriteString(fmt.Sprintf("{\\Large\\textcolor{haiphenBlue}{%s}}\\\\[6pt]\n", EscapeLatex(entityName)))
	b.WriteString(fmt.Sprintf("{\\small Haiphen Intelligence Platform \\quad|\\quad %s}\\\\[2pt]\n", date))
	b.WriteString(fmt.Sprintf("{\\small\\textcolor{gray}{%d workstreams, %d tools, %d features, %d use cases}}\\\\[8pt]\n",
		nWorkstreams, nCLI+nAPI+nWebhook, nFeature, nUseCase))
	b.WriteString("\\end{center}\n\n")

	// Abstract
	b.WriteString("\\noindent\\fcolorbox{haiphenBlue}{haiphenBg}{\\parbox{\\dimexpr\\textwidth-2\\fboxsep-2\\fboxrule}{%\n")
	b.WriteString(fmt.Sprintf("\\small\\textbf{Abstract.} This proposal outlines an implementation plan for %s", EscapeLatex(entityName)))
	if pctx != nil && pctx.EntityContext != "" {
		snippet := firstTwoSentences(pctx.EntityContext)
		if snippet != "" {
			b.WriteString(fmt.Sprintf(". %s", EscapeLatex(snippet)))
		}
	}
	if problem != "" {
		b.WriteString(fmt.Sprintf(", addressing the challenge of %s", EscapeLatex(strings.ToLower(firstSentence(problem)))))
	}
	b.WriteString(fmt.Sprintf(". The Haiphen platform matched %d services across %d workstreams, ",
		len(svcs), nWorkstreams))
	b.WriteString(fmt.Sprintf("yielding %d actionable deliverables including %d CLI commands, %d API integrations, ",
		nCLI+nAPI+nWebhook+nFeature+nUseCase, nCLI, nAPI))
	b.WriteString(fmt.Sprintf("and %d production features. ", nFeature))
	if solution != "" {
		b.WriteString(fmt.Sprintf("The proposed solution delivers %s ", EscapeLatex(strings.ToLower(firstSentence(solution)))))
	}
	b.WriteString("All workstreams are immediately actionable via the Haiphen CLI.\n")
	b.WriteString("}}\\\\[10pt]\n")
	b.WriteString("}]\n\n")

	// Introduction — problem + solution prose
	b.WriteString("\\section{Introduction}\n\n")
	if problem != "" {
		b.WriteString(fmt.Sprintf("%s\n\n", EscapeLatex(problem)))
	}
	if solution != "" {
		b.WriteString(fmt.Sprintf("Haiphen proposes: %s\n\n", EscapeLatex(solution)))
	}

	// Target profile table
	b.WriteString("\\subsection{Engagement Profile}\n")
	b.WriteString("\\begin{tabularx}{\\columnwidth}{lX}\n")
	b.WriteString(fmt.Sprintf("\\textbf{Client} & %s \\\\\n", EscapeLatex(entityName)))
	b.WriteString(fmt.Sprintf("\\textbf{Workstreams} & %d \\\\\n", nWorkstreams))
	b.WriteString(fmt.Sprintf("\\textbf{Deliverables} & %d total \\\\\n", nCLI+nAPI+nWebhook+nFeature+nUseCase))
	b.WriteString(fmt.Sprintf("\\textbf{Services} & %d matched \\\\\n", len(svcs)))
	b.WriteString("\\end{tabularx}\n\n")

	// Service pipeline figure
	if len(svcs) > 0 {
		b.WriteString("\\subsection{Service Coverage}\n\n")
		// TikZ pipeline — same style as report.tex.tmpl
		b.WriteString("\\begin{center}\n")
		b.WriteString("\\begin{tikzpicture}[\n")
		b.WriteString("  node distance=0.3cm,\n")
		b.WriteString("  svcbox/.style={draw,rounded corners=2pt,minimum width=1.1cm,minimum height=0.7cm,font=\\tiny\\bfseries,align=center},\n")
		b.WriteString("]\n")

		// Build ordered service keys: pipeline order first, then any extras alphabetically
		matchedKeys := make(map[string]bool)
		for _, s := range svcs {
			matchedKeys[s.key] = true
		}
		var orderedKeys []string
		for _, k := range servicePipelineOrder {
			if matchedKeys[k] {
				orderedKeys = append(orderedKeys, k)
			}
		}
		// Append any matched services not in the pipeline order
		var extraKeys []string
		for _, s := range svcs {
			found := false
			for _, k := range servicePipelineOrder {
				if s.key == k {
					found = true
					break
				}
			}
			if !found {
				extraKeys = append(extraKeys, s.key)
			}
		}
		sort.Strings(extraKeys)
		orderedKeys = append(orderedKeys, extraKeys...)

		prevNode := ""
		nodeIdx := 0
		for _, key := range orderedKeys {
			score := 0.0
			for _, s := range svcs {
				if s.key == key {
					score = s.score
					break
				}
			}
			meta := getServiceMeta(key)
			nodeID := fmt.Sprintf("s%d", nodeIdx)
			pos := ""
			if prevNode != "" {
				pos = fmt.Sprintf(",right=of %s", prevNode)
			}
			scoreStr := fmt.Sprintf("%.0f\\%%", score*100)
			if score >= 1.0 {
				scoreStr = fmt.Sprintf("%.0f", score)
			}
			b.WriteString(fmt.Sprintf("  \\node[svcbox,fill=%s!15%s] (%s) {%s\\\\%s};\n",
				meta.Color, pos, nodeID, meta.Label, scoreStr))
			if prevNode != "" {
				b.WriteString(fmt.Sprintf("  \\draw[->,thick,haiphenBlue] (%s) -- (%s);\n", prevNode, nodeID))
			}
			prevNode = nodeID
			nodeIdx++
		}
		b.WriteString("\\end{tikzpicture}\n")
		b.WriteString("\\end{center}\n\n")

		// Service detail table
		b.WriteString("\\begin{tabularx}{\\columnwidth}{lrX}\n")
		b.WriteString("\\toprule\n")
		b.WriteString("\\textbf{Service} & \\textbf{Score} & \\textbf{Finding} \\\\\n")
		b.WriteString("\\midrule\n")
		for _, s := range svcs {
			finding := ""
			if pctx != nil && pctx.Findings != nil {
				finding = pctx.Findings[s.key]
			}
			// Truncate finding to first sentence for density
			finding = firstSentence(finding)
			if finding == "" {
				finding = serviceDesc(s.key)
			}
			scoreStr := fmt.Sprintf("%.0f\\%%", s.score*100)
			if s.score >= 1.0 {
				scoreStr = fmt.Sprintf("%.0f", s.score)
			}
			b.WriteString(fmt.Sprintf("\\textcolor{%s}{\\textbf{%s}} & %s & %s \\\\\n",
				serviceColor(s.key), serviceLabel(s.key), scoreStr, EscapeLatex(finding)))
		}
		b.WriteString("\\bottomrule\n")
		b.WriteString("\\end{tabularx}\n\n")
	}

	// ─── System Overview figure (from coordinates + couplings) ───
	if doc != nil && len(doc.Coordinates) > 0 {
		b.WriteString(renderSystemOverviewTikZ(doc))
		b.WriteString(renderCouplingsList(doc))
	}

	// ─── PAGE 2: Workstreams + Key Deliverables ───
	b.WriteString("\\section{Workstreams}\n\n")

	if doc != nil {
		for _, coord := range doc.Coordinates {
			name := humanizeWorkstream(coord.DisplayName)
			b.WriteString(fmt.Sprintf("\\subsection{%s}\n", EscapeLatex(name)))

			// Use case descriptions (tier 3) — these are the meaty content
			for _, item := range coord.Items {
				if item.AssetType == "use_case" && item.Description != "" && item.Description != item.Title {
					b.WriteString(fmt.Sprintf("\\paragraph{%s} %s\n\n",
						EscapeLatex(item.Title), EscapeLatex(item.Description)))
				}
			}

			// Compact CLI + tooling list
			var cliCmds []string
			for _, t := range coord.Tools {
				if t.ToolType == planner.ToolCLI && t.Invocation != "" {
					cliCmds = append(cliCmds, t.Invocation)
				}
			}
			if len(cliCmds) > 0 {
				b.WriteString("\\textit{CLI:} ")
				for i, cmd := range cliCmds {
					if i > 0 {
						b.WriteString(", ")
					}
					b.WriteString(fmt.Sprintf("\\texttt{%s}", EscapeLatex(cmd)))
				}
				b.WriteString("\n\n")
			}

			// Feature count summary
			nF, nW := 0, 0
			for _, t := range coord.Tools {
				if t.ToolType == planner.ToolWebhook {
					nW++
				} else if t.ToolType == planner.ToolComposite {
					nF++
				}
			}
			if nF > 0 || nW > 0 {
				parts := []string{}
				if nF > 0 {
					parts = append(parts, fmt.Sprintf("%d features", nF))
				}
				if nW > 0 {
					parts = append(parts, fmt.Sprintf("%d webhooks", nW))
				}
				b.WriteString(fmt.Sprintf("\\textit{Includes %s.}\n\n", strings.Join(parts, ", ")))
			}
		}
	}

	// ─── Pipeline Architecture: Tier Distribution + Solver Dynamics ───
	if doc != nil && len(doc.Coordinates) > 0 {
		b.WriteString("\\subsection{Pipeline Architecture}\n\n")
		b.WriteString(renderTierDistributionTikZ(doc))
		b.WriteString(renderTrajectoryProse(traj))
	}

	// ─── PAGE 3: Deliverables table + Implementation path ───
	b.WriteString("\\section{Deliverables}\n\n")

	if doc != nil {
		// Tier 2+ items as a compact table
		b.WriteString("{\\scriptsize\n")
		b.WriteString("\\begin{tabular}{llp{2.5cm}}\n")
		b.WriteString("\\toprule\n")
		b.WriteString("\\textbf{Asset} & \\textbf{Type} & \\textbf{Description} \\\\\n")
		b.WriteString("\\midrule\n")
		for _, coord := range doc.Coordinates {
			for _, item := range coord.Items {
				if item.Tier < 2 {
					continue
				}
				desc := item.Description
				if desc == item.Title || desc == "" {
					desc = "---"
				}
				if len(desc) > 60 {
					desc = desc[:57] + "..."
				}
				typeLabel := strings.ReplaceAll(item.AssetType, "_", " ")
				b.WriteString(fmt.Sprintf("%s & %s & %s \\\\\n",
					EscapeLatex(truncStr(item.Title, 25)), EscapeLatex(typeLabel), EscapeLatex(desc)))
			}
		}
		b.WriteString("\\bottomrule\n")
		b.WriteString("\\end{tabular}\n}\n\n")
	}

	// Implementation path
	b.WriteString("\\section{Implementation}\n\n")
	b.WriteString("Onboarding begins immediately with the Haiphen CLI. ")
	b.WriteString("All workstreams are accessible from day one:\n\n")
	b.WriteString("\\begin{itemize}[nosep,leftmargin=*]\n")
	b.WriteString("\\item \\texttt{brew tap haiphenAI/tap \\&\\& brew install haiphen}\n")
	b.WriteString("\\item \\texttt{haiphen login}\n")
	b.WriteString("\\item \\texttt{haiphen broker init}\n")
	b.WriteString("\\end{itemize}\n\n")

	if doc != nil {
		b.WriteString("Once authenticated, the following commands activate each workstream:\n\n")
		b.WriteString("\\begin{itemize}[nosep,leftmargin=*]\n")
		seen := map[string]bool{}
		for _, coord := range doc.Coordinates {
			for _, t := range coord.Tools {
				if t.ToolType == planner.ToolCLI && t.Invocation != "" && !seen[t.Invocation] {
					seen[t.Invocation] = true
					b.WriteString(fmt.Sprintf("\\item \\texttt{%s}\n", EscapeLatex(t.Invocation)))
				}
			}
		}
		b.WriteString("\\end{itemize}\n\n")
	}

	b.WriteString("Your Haiphen account manager will schedule integration workshops to ")
	b.WriteString("connect live data feeds and configure webhook delivery.\n\n")

	// ─── Key Workstream Details (per-coordinate DAGs via MermaidToTikZ) ───
	// Full-width on a new page: \twocolumn[{...}] places content spanning both
	// columns at the top, with two-column text resuming beneath.
	if pctx != nil && len(pctx.MermaidDiagrams) > 0 && doc != nil {
		// Pick top coordinate by mass for detail DAG
		type coordMass struct {
			name string
			mass float64
		}
		var cms []coordMass
		for _, cr := range doc.Coordinates {
			display := cr.DisplayName
			if display == "" {
				display = cr.Name
			}
			cms = append(cms, coordMass{display, cr.Mass})
		}
		sort.Slice(cms, func(i, j int) bool { return cms[i].mass > cms[j].mass })

		// Find top coordinate with a Mermaid diagram
		for _, cm := range cms {
			code, ok := pctx.MermaidDiagrams[cm.name]
			if !ok {
				continue
			}
			filtered := filterMermaidTiers(code, 2) // tier 2+ only (Services, Products)
			tikz := MermaidToTikZ(filtered)
			if tikz == "" {
				continue
			}
			name := humanizeWorkstream(cm.name)
			b.WriteString("\\newpage\n")
			b.WriteString("\\twocolumn[{%\n")
			b.WriteString(fmt.Sprintf("\\subsection{Key Workstream: %s}\n", EscapeLatex(name)))
			b.WriteString("\\begin{center}\n")
			b.WriteString("\\resizebox{\\textwidth}{!}{\n")
			b.WriteString(tikz)
			b.WriteString("}\n")
			b.WriteString(fmt.Sprintf("\\captionof{figure}{Feature graph: %s (services \\& products).}\n", EscapeLatex(name)))
			b.WriteString("\\end{center}\n")
			b.WriteString("\\vspace{0.5em}\n")
			b.WriteString("}]\n\n")
			break // one DAG only
		}
	}

	// ─── PAGE 4: Branding ───
	b.WriteString("\\newpage\n\\onecolumn\n\\thispagestyle{empty}\n\\vspace*{\\fill}\n\\begin{center}\n\n")

	b.WriteString("\\IfFileExists{robot_haiphen.png}{%\n")
	b.WriteString("  \\includegraphics[height=2cm,keepaspectratio]{robot_haiphen}\\\\[12pt]\n")
	b.WriteString("}{%\n  \\rule{3cm}{3cm}\\\\[12pt]\n}\n\n")

	b.WriteString("{\\Large\\textbf{Haiphen Intelligence Platform}}\\\\[6pt]\n")
	b.WriteString("{\\large\\textcolor{haiphenBlue}{Securing Financial Infrastructure at Scale}}\\\\[20pt]\n\n")

	b.WriteString("\\begin{minipage}{0.7\\textwidth}\n\\small\\color{haiphenGray}\n")
	b.WriteString("This proposal was generated by the Haiphen Intelligence Platform based on\n")
	b.WriteString("the problem description provided during a client meeting. All analysis\n")
	b.WriteString("references Haiphen's service catalog and publicly available infrastructure\n")
	b.WriteString("data. No proprietary or privileged information was accessed.\n\n")
	b.WriteString("This document is provided for informational purposes only and does not\n")
	b.WriteString("constitute legal, financial, or professional advice.\n")
	b.WriteString("\\end{minipage}\\\\[24pt]\n\n")

	b.WriteString("\\href{https://haiphen.io/\\#mission}{\\textcolor{haiphenBlue}{Explore Our Mission \\& Services}}\\\\[6pt]\n")
	b.WriteString("\\href{mailto:jude@haiphen.io}{\\textcolor{haiphenBlue}{Contact: jude@haiphen.io}}\\\\[6pt]\n")
	b.WriteString("\\url{https://haiphen.io}\\\\[12pt]\n\n")

	b.WriteString("\\begin{minipage}{0.6\\textwidth}\n\\small\n\\textbf{Service Index}\\\\[4pt]\n")
	for _, key := range servicePipelineOrder {
		meta := getServiceMeta(key)
		if meta.Desc == "" {
			continue // skip services with no description (not yet catalogued)
		}
		b.WriteString(fmt.Sprintf("\\href{https://haiphen.io/\\#mission:svc-%s}{\\textcolor{%s}{\\textbf{%s}}} --- %s\\\\\n",
			key, meta.Color, meta.Label, meta.Desc))
	}
	b.WriteString("\\end{minipage}\n\n\\end{center}\n\\vspace*{\\fill}\n\n\\end{document}\n")
	return b.String()
}

// firstSentence returns the text up to the first period, or the full string.
func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, ". "); idx > 0 {
		return s[:idx+1]
	}
	if strings.HasSuffix(s, ".") {
		return s
	}
	return s
}

// firstTwoSentences returns the first two sentences from a text block.
func firstTwoSentences(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	count := 0
	for i := 0; i < len(s)-1; i++ {
		if s[i] == '.' && (s[i+1] == ' ' || s[i+1] == '\n') {
			count++
			if count == 2 {
				return strings.TrimSpace(s[:i+1])
			}
		}
	}
	// Fewer than 2 sentences — return first sentence
	return firstSentence(s)
}

// CoordinateToLaTeX renders one coordinate's features as a LaTeX itemize block.
func CoordinateToLaTeX(coord planner.CoordinateRequirement) string {
	var b strings.Builder

	b.WriteString(fmt.Sprintf("\\textbf{%s} (mass=%.3f, damping=%.3f)\n",
		EscapeLatex(coord.DisplayName), coord.Mass, coord.Damping))

	if len(coord.Items) > 0 {
		b.WriteString("\\begin{itemize}\n")
		for _, item := range coord.Items {
			b.WriteString(fmt.Sprintf("  \\item %s --- %s (score: %.2f)\n",
				EscapeLatex(item.Title), EscapeLatex(item.Description), item.Score))
		}
		b.WriteString("\\end{itemize}\n")
	}

	return b.String()
}

// renderSystemOverviewTikZ generates a full-width TikZ figure showing coordinates
// as nodes in a grid, color-coded by mass, with coupling edges.
// maxOverviewCoords is the maximum number of coordinates shown in the system overview.
// Beyond this, the TikZ grid exceeds page height. Top coordinates by mass are kept.
const maxOverviewCoords = 8

// maxOverviewEdges caps the number of coupling + tool edges to avoid spaghetti.
const maxOverviewEdges = 12

func renderSystemOverviewTikZ(doc *planner.RequirementsDoc) string {
	if doc == nil || len(doc.Coordinates) == 0 {
		return ""
	}

	// Select coordinates to display: top N by mass
	coords := make([]planner.CoordinateRequirement, len(doc.Coordinates))
	copy(coords, doc.Coordinates)
	totalCoords := len(coords)
	if len(coords) > maxOverviewCoords {
		sort.Slice(coords, func(i, j int) bool { return coords[i].Mass > coords[j].Mass })
		coords = coords[:maxOverviewCoords]
	}

	// Build name→display index map (for edge lookups)
	coordIdx := make(map[string]int)
	for i, cr := range coords {
		coordIdx[cr.Name] = i
	}

	var b strings.Builder
	b.WriteString("\\begin{figure*}[t]\n\\centering\n")
	b.WriteString("\\begin{tikzpicture}[node distance=2.5cm,\n")
	b.WriteString("  coordbox/.style={draw,rounded corners=3pt,minimum width=2.8cm,minimum height=1.2cm,font=\\small,align=center,thick}]\n")

	cols := 3
	if len(coords) > 6 {
		cols = 4 // wider grid for 7-8 coordinates
	}
	for i, cr := range coords {
		name := humanizeWorkstream(cr.DisplayName)
		if name == "" {
			name = cr.Name
		}
		row := i / cols
		col := i % cols
		x := float64(col) * 4.5
		y := float64(row) * -2.5

		// Color by mass
		fillColor := "haiphenBlue!15"
		if cr.Mass > 2.0 {
			fillColor = "haiphenRed!20"
		} else if cr.Mass > 1.5 {
			fillColor = "haiphenAmber!20"
		}

		nodeID := fmt.Sprintf("c%d", i)
		b.WriteString(fmt.Sprintf("  \\node[coordbox,fill=%s] (%s) at (%.1fcm,%.1fcm) {%s\\\\{\\tiny m=%.2f, %d items}};\n",
			fillColor, nodeID, x, y, EscapeLatex(truncStr(name, 18)), cr.Mass, len(cr.Items)))
	}

	// Coupling edges with shared object labels (capped)
	edgeCount := 0
	if len(doc.Couplings) > 0 {
		rendered := make(map[string]bool)
		for _, c := range doc.Couplings {
			if edgeCount >= maxOverviewEdges {
				break
			}
			if len(c.Coordinates) < 2 || len(c.SharedObjects) == 0 {
				continue
			}
			key := c.Coordinates[0] + "|" + c.Coordinates[1]
			if rendered[key] {
				continue
			}
			fromIdx, fromOK := coordIdx[c.Coordinates[0]]
			toIdx, toOK := coordIdx[c.Coordinates[1]]
			if !fromOK || !toOK {
				continue // one or both coordinates not in displayed set
			}
			rendered[key] = true
			label := strings.Join(c.SharedObjects, ", ")
			if len(label) > 30 {
				label = label[:27] + "..."
			}
			b.WriteString(fmt.Sprintf("  \\draw[<->,thick,haiphenPurple,dashed] (c%d) -- (c%d) node[midway,above,draw=none,font=\\tiny,text=haiphenGray] {%s};\n",
				fromIdx, toIdx, EscapeLatex(label)))
			edgeCount++
		}
	}

	// Cross-coordinate tool dependency edges (capped, sharing the edge budget)
	toolToCoord := make(map[string][]int)
	for i, cr := range coords {
		for _, t := range cr.Tools {
			toolToCoord[t.Name] = append(toolToCoord[t.Name], i)
		}
	}
	crossRendered := make(map[string]bool)
	for tool, idxs := range toolToCoord {
		if len(idxs) < 2 {
			continue
		}
		for a := 0; a < len(idxs); a++ {
			for bb := a + 1; bb < len(idxs); bb++ {
				if edgeCount >= maxOverviewEdges {
					break
				}
				key := fmt.Sprintf("%d|%d", idxs[a], idxs[bb])
				if crossRendered[key] {
					continue
				}
				crossRendered[key] = true
				b.WriteString(fmt.Sprintf("  \\draw[->,dotted,haiphenBlue] (c%d) -- (c%d) node[midway,below,draw=none,font=\\tiny,text=haiphenGray] {%s};\n",
					idxs[a], idxs[bb], EscapeLatex(truncStr(tool, 20))))
				edgeCount++
			}
		}
	}

	b.WriteString("\\end{tikzpicture}\n")
	caption := "System overview: coordinates (color = mass), dashed = couplings, dotted = shared tools"
	if totalCoords > maxOverviewCoords {
		caption += fmt.Sprintf(". Showing top %d of %d workstreams by mass", maxOverviewCoords, totalCoords)
	}
	b.WriteString(fmt.Sprintf("\\caption{%s.}\n", caption))
	b.WriteString("\\end{figure*}\n\n")
	return b.String()
}

// renderCouplingsList generates a compact bullet list of couplings with shared objects.
func renderCouplingsList(doc *planner.RequirementsDoc) string {
	if doc == nil || len(doc.Couplings) == 0 {
		return ""
	}

	// Build display name lookup
	nameMap := make(map[string]string)
	for _, cr := range doc.Coordinates {
		n := humanizeWorkstream(cr.DisplayName)
		if n == "" {
			n = cr.Name
		}
		nameMap[cr.Name] = n
	}

	var b strings.Builder
	b.WriteString("\\paragraph{Couplings}\n")
	b.WriteString("\\begin{itemize}[nosep,leftmargin=*]\n")
	rendered := make(map[string]bool)
	count := 0
	for _, c := range doc.Couplings {
		if len(c.Coordinates) < 2 || len(c.SharedObjects) == 0 {
			continue
		}
		key := c.Coordinates[0] + "|" + c.Coordinates[1]
		if rendered[key] {
			continue
		}
		rendered[key] = true
		from := nameMap[c.Coordinates[0]]
		if from == "" {
			from = c.Coordinates[0]
		}
		to := nameMap[c.Coordinates[1]]
		if to == "" {
			to = c.Coordinates[1]
		}
		objs := strings.Join(c.SharedObjects, ", ")
		b.WriteString(fmt.Sprintf("\\item \\textbf{%s} $\\leftrightarrow$ \\textbf{%s}: \\texttt{%s}\n",
			EscapeLatex(from), EscapeLatex(to), EscapeLatex(objs)))
		count++
	}
	b.WriteString("\\end{itemize}\n\n")
	if count == 0 {
		return ""
	}
	return b.String()
}

// renderTierDistributionTikZ generates a single-column pgfplots stacked bar chart
// showing the tier distribution per coordinate (top 5 by item count).
func renderTierDistributionTikZ(doc *planner.RequirementsDoc) string {
	if doc == nil || len(doc.Coordinates) == 0 {
		return ""
	}

	// Collect tier counts per coordinate
	type coordTiers struct {
		name   string
		tiers  [4]int // T0..T3
		total  int
	}
	var data []coordTiers
	for _, cr := range doc.Coordinates {
		ct := coordTiers{name: humanizeWorkstream(cr.DisplayName)}
		if ct.name == "" {
			ct.name = cr.Name
		}
		for _, item := range cr.Items {
			tier := item.Tier
			if tier < 0 {
				tier = 0
			}
			if tier > 3 {
				tier = 3
			}
			ct.tiers[tier]++
			ct.total++
		}
		data = append(data, ct)
	}

	// Sort by total descending, take top 5
	sort.Slice(data, func(i, j int) bool { return data[i].total > data[j].total })
	totalCoords := len(data)
	if len(data) > 5 {
		data = data[:5]
	}

	var b strings.Builder
	b.WriteString("\\begin{figure}[h]\n\\centering\n")
	b.WriteString("\\begin{tikzpicture}\n")
	b.WriteString("\\begin{axis}[\n")
	b.WriteString("  ybar stacked,\n")
	b.WriteString("  bar width=12pt,\n")
	b.WriteString("  width=\\columnwidth,\n")
	b.WriteString("  height=4cm,\n")
	b.WriteString("  ylabel={Items},\n")
	b.WriteString("  symbolic x coords={")
	// Pre-compute truncated labels (trim trailing spaces to avoid pgfplots mismatch)
	labels := make([]string, len(data))
	for i, d := range data {
		label := d.name
		if len(label) > 10 {
			label = label[:10]
		}
		labels[i] = strings.TrimSpace(label)
	}

	for i, label := range labels {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(EscapeLatex(label))
	}
	b.WriteString("},\n")
	b.WriteString("  xtick=data,\n")
	b.WriteString("  x tick label style={rotate=30,anchor=east,font=\\tiny},\n")
	b.WriteString("  legend style={at={(0.5,-0.35)},anchor=north,legend columns=4,font=\\tiny},\n")
	b.WriteString("  enlarge x limits=0.2,\n")
	b.WriteString("]\n")

	tierLabels := []string{"Primitives", "Components", "Services", "Products"}
	tierColors := []string{"haiphenGray!60", "haiphenBlue!60", "haiphenPurple!60", "haiphenTeal!60"}
	for tier := 0; tier < 4; tier++ {
		b.WriteString(fmt.Sprintf("\\addplot[fill=%s] coordinates {", tierColors[tier]))
		for i, d := range data {
			b.WriteString(fmt.Sprintf("(%s,%d) ", EscapeLatex(labels[i]), d.tiers[tier]))
		}
		b.WriteString("};\n")
	}

	b.WriteString("\\legend{")
	for i, tl := range tierLabels {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(tl)
	}
	b.WriteString("}\n")
	b.WriteString("\\end{axis}\n")
	b.WriteString("\\end{tikzpicture}\n")
	caption := "Tier distribution across workstreams (T0=primitives $\\to$ T3=products)"
	if totalCoords > 5 {
		caption += fmt.Sprintf(". Showing top 5 of %d workstreams by item count", totalCoords)
	}
	b.WriteString(fmt.Sprintf("\\caption{%s.}\n", caption))
	b.WriteString("\\end{figure}\n\n")
	return b.String()
}

// renderTrajectoryProse generates a short paragraph summarizing solver dynamics.
func renderTrajectoryProse(traj *planner.TrajectoryData) string {
	if traj == nil {
		return ""
	}

	var b strings.Builder
	b.WriteString("\\paragraph{Solver Dynamics}\n")

	convStr := "converged"
	if !traj.Converged {
		convStr = "did not converge"
	}
	b.WriteString(fmt.Sprintf("The BVP solver %s in %d iterations with classical action $S = %.4f$. ",
		convStr, traj.Iterations, traj.ClassicalAction))

	// Find peak force phase + coordinate
	peakForce := 0.0
	peakCoord := ""
	peakPhase := 0
	for _, ph := range traj.Phases {
		for name, f := range ph.Forces {
			if f > peakForce {
				peakForce = f
				peakCoord = name
				peakPhase = ph.Phase
			}
		}
	}
	if peakCoord != "" {
		b.WriteString(fmt.Sprintf("Peak force %.1f occurred in phase %d (%s). ",
			peakForce, peakPhase, EscapeLatex(humanizeWorkstream(peakCoord))))
	}

	// Count coordinates that reached completion (end value > 0.8)
	completed := 0
	for _, tc := range traj.Coordinates {
		if len(tc.Values) > 0 && tc.Values[len(tc.Values)-1] > 0.8 {
			completed++
		}
	}
	if len(traj.Coordinates) > 0 {
		b.WriteString(fmt.Sprintf("%d of %d coordinates reached $>$80\\%% completion.\n\n",
			completed, len(traj.Coordinates)))
	}
	return b.String()
}

// filterMermaidTiers strips out Mermaid subgraph blocks for tiers below minTier
// and removes edges referencing nodes defined in those tiers. This reduces density
// for large DAGs by showing only higher-tier features (Services, Products).
func filterMermaidTiers(mermaid string, minTier int) string {
	lines := strings.Split(mermaid, "\n")

	// First pass: identify which node IDs belong to excluded tiers
	excludedNodes := make(map[string]bool)
	nodeRe := regexp.MustCompile(`^\s+([A-Za-z0-9_]+)\s*[\[\({"]`)
	subgraphTierRe := regexp.MustCompile(`^\s*subgraph\s+\S+\s+\["(Primitives|Components|Services|Products)`)

	tierLevel := map[string]int{
		"Primitives": 0, "Components": 1, "Services": 2, "Products": 3,
	}

	inExcluded := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := subgraphTierRe.FindStringSubmatch(line); m != nil {
			tier := tierLevel[m[1]]
			inExcluded = tier < minTier
			continue
		}
		if trimmed == "end" {
			inExcluded = false
			continue
		}
		if inExcluded {
			if m := nodeRe.FindStringSubmatch(line); m != nil {
				excludedNodes[m[1]] = true
			}
		}
	}

	if len(excludedNodes) == 0 {
		return mermaid // nothing to filter
	}

	// Second pass: emit lines, skipping excluded subgraphs and edges to excluded nodes
	edgeNodeRe := regexp.MustCompile(`^\s+([A-Za-z0-9_]+)\s+[-=<]+.*[-=>]+\s*(?:\|[^|]*\|\s*)?([A-Za-z0-9_]+)`)
	var b strings.Builder
	inExcluded = false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if m := subgraphTierRe.FindStringSubmatch(line); m != nil {
			tier := tierLevel[m[1]]
			inExcluded = tier < minTier
			if inExcluded {
				continue
			}
		}
		if trimmed == "end" && inExcluded {
			inExcluded = false
			continue
		}
		if inExcluded {
			continue
		}
		// Skip edges involving excluded nodes
		if m := edgeNodeRe.FindStringSubmatch(line); m != nil {
			if excludedNodes[m[1]] || excludedNodes[m[2]] {
				continue
			}
		}
		// Skip style lines for excluded nodes
		if strings.Contains(trimmed, "style ") {
			parts := strings.Fields(trimmed)
			if len(parts) >= 2 && excludedNodes[parts[1]] {
				continue
			}
		}
		b.WriteString(line + "\n")
	}
	return strings.TrimSpace(b.String())
}

