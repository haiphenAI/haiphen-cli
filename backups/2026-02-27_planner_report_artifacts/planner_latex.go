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
	EntityName    string
	Problem       string
	Solution      string
	Services      map[string]float64 // service key → score
	Findings      map[string]string  // service key → finding description
	EntityContext string             // crawled text snippet for abstract/intro enrichment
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

// serviceLabel returns the human-friendly label for a service key.
func serviceLabel(key string) string {
	labels := map[string]string{
		"secure": "Secure", "network": "Network", "graph": "Graph",
		"risk": "Risk", "causal": "Causal", "supply": "Supply",
		"platform": "Platform", "prospect": "Prospect",
	}
	if l, ok := labels[key]; ok {
		return l
	}
	if len(key) > 0 {
		return strings.ToUpper(key[:1]) + key[1:]
	}
	return key
}

// serviceColor returns the LaTeX color for a service key.
func serviceColor(key string) string {
	colors := map[string]string{
		"secure": "haiphenRed", "network": "haiphenBlue", "graph": "haiphenPurple",
		"risk": "haiphenAmber", "causal": "haiphenTeal", "supply": "haiphenBlue",
		"platform": "haiphenBlue", "prospect": "haiphenPurple",
	}
	if c, ok := colors[key]; ok {
		return c
	}
	return "haiphenBlue"
}

// serviceDesc returns a short description for a service key.
func serviceDesc(key string) string {
	descs := map[string]string{
		"secure":   "CVE matching \\& vulnerability assessment",
		"network":  "Protocol analysis \\& traffic inspection",
		"graph":    "Entity intelligence \\& relationship mapping",
		"risk":     "Monte Carlo risk simulation \\& VaR",
		"causal":   "DAG builder \\& root-cause inference",
		"supply":   "Counterparty risk scoring",
		"platform": "Brokerage integration \\& trade execution",
		"prospect": "Automated infrastructure research",
	}
	if d, ok := descs[key]; ok {
		return d
	}
	return ""
}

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
\usetikzlibrary{positioning}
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
		allSvcKeys := []string{"secure", "network", "causal", "risk", "graph", "supply"}
		prevNode := ""
		nodeIdx := 0
		for _, key := range allSvcKeys {
			// Only show services that were matched
			matched := false
			score := 0.0
			for _, s := range svcs {
				if s.key == key {
					matched = true
					score = s.score
					break
				}
			}
			if !matched {
				continue
			}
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
				serviceColor(key), pos, nodeID, serviceLabel(key), scoreStr))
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

	// ─── PAGE 4: Branding ───
	b.WriteString("\\newpage\n\\onecolumn\n\\thispagestyle{empty}\n\\vspace*{\\fill}\n\\begin{center}\n\n")

	b.WriteString("\\IfFileExists{robot_haiphen.png}{%\n")
	b.WriteString("  \\includegraphics[width=3cm]{robot_haiphen}\\\\[12pt]\n")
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
	for _, key := range []string{"secure", "network", "graph", "risk", "causal", "supply"} {
		b.WriteString(fmt.Sprintf("\\href{https://haiphen.io/\\#mission:svc-%s}{\\textcolor{%s}{\\textbf{%s}}} --- %s\\\\\n",
			key, serviceColor(key), serviceLabel(key), serviceDesc(key)))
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
