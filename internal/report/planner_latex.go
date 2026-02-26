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
	EntityName string
	Problem    string
	Solution   string
	Services   map[string]float64 // service key → score
	Findings   map[string]string  // service key → finding description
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

// RenderPlanReport generates a professional, client-meeting-ready LaTeX document.
// The report is narrative-driven: problem playback → solution expansion → build phases
// with CLI tooling highlighted → tangible deliverables → summary.
func RenderPlanReport(entityName string, doc *planner.RequirementsDoc, traj *planner.TrajectoryData, ctx ...*PlanReportContext) string {
	var b strings.Builder
	date := time.Now().Format("2006-01-02")

	// Extract context if provided
	var pctx *PlanReportContext
	if len(ctx) > 0 && ctx[0] != nil {
		pctx = ctx[0]
	}

	problem := ""
	solution := ""
	if pctx != nil {
		problem = pctx.Problem
		solution = pctx.Solution
		if entityName == "" || entityName == "Report" {
			entityName = pctx.EntityName
		}
	}

	// ─── Preamble ───
	b.WriteString(`\documentclass[11pt]{article}
\usepackage[margin=1in,top=1.2in,bottom=1in]{geometry}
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
\usepackage[T1]{fontenc}
\usepackage{lmodern}

\definecolor{haiphenBlue}{HTML}{5A9BD4}
\definecolor{haiphenTeal}{HTML}{10B981}
\definecolor{haiphenPurple}{HTML}{8B5CF6}
\definecolor{haiphenAmber}{HTML}{F59E0B}
\definecolor{haiphenRed}{HTML}{EF4444}
\definecolor{haiphenBg}{HTML}{F8FAFC}
\definecolor{haiphenGray}{HTML}{64748B}
\definecolor{cmdBg}{HTML}{1E293B}
\definecolor{cmdText}{HTML}{E2E8F0}

\pagestyle{fancy}
\fancyhf{}
\fancyhead[L]{\small\textcolor{haiphenBlue}{\textbf{Haiphen Intelligence Platform}}}
\fancyhead[R]{\small\textcolor{haiphenGray}{Confidential --- ` + EscapeLatex(entityName) + `}}
\fancyfoot[C]{\small Page \thepage\ of \pageref{LastPage}}
\renewcommand{\headrulewidth}{0.4pt}
\renewcommand{\footrulewidth}{0pt}

\hypersetup{colorlinks=true,linkcolor=haiphenBlue,urlcolor=haiphenBlue}

% CLI command box (plain LaTeX)
\newsavebox{\cliboxcontent}
\newenvironment{clibox}{%
  \begin{lrbox}{\cliboxcontent}\begin{minipage}{\dimexpr\textwidth-12pt}%
  \ttfamily\small\color{cmdText}%
}{%
  \end{minipage}\end{lrbox}%
  \par\vspace{4pt}\noindent\colorbox{cmdBg}{\usebox{\cliboxcontent}}\par\vspace{4pt}%
}

`)
	b.WriteString("\\begin{document}\n\n")

	// ─── COVER PAGE ───
	b.WriteString("\\thispagestyle{empty}\n")
	b.WriteString("\\vspace*{2cm}\n")
	b.WriteString("\\begin{center}\n\n")

	b.WriteString("\\IfFileExists{robot_haiphen.png}{%\n")
	b.WriteString("  \\includegraphics[width=2.5cm]{robot_haiphen}\\\\[16pt]\n")
	b.WriteString("}{%\n")
	b.WriteString("  \\vspace{2.5cm}\\\\[16pt]\n")
	b.WriteString("}\n\n")

	b.WriteString("{\\LARGE\\textbf{Implementation Proposal}}\\\\[8pt]\n")
	b.WriteString(fmt.Sprintf("{\\Large\\textcolor{haiphenBlue}{%s}}\\\\[12pt]\n", EscapeLatex(entityName)))
	b.WriteString("\\rule{0.6\\textwidth}{0.5pt}\\\\[12pt]\n")
	b.WriteString(fmt.Sprintf("{\\normalsize Prepared by the Haiphen Intelligence Platform}\\\\[4pt]\n"))
	b.WriteString(fmt.Sprintf("{\\normalsize %s}\\\\[4pt]\n", date))
	b.WriteString("{\\small\\textcolor{haiphenGray}{Confidential}}\\\\[30pt]\n\n")

	// Cover summary stats
	if doc != nil {
		nCLI, nAPI, nWebhook, nFeature, nUseCase := 0, 0, 0, 0, 0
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
		b.WriteString("\\begin{tabular}{cccc}\n")
		b.WriteString(fmt.Sprintf("{\\Large\\textbf{%d}} & {\\Large\\textbf{%d}} & {\\Large\\textbf{%d}} & {\\Large\\textbf{%d}} \\\\\n",
			len(doc.Coordinates), nCLI+nAPI, nFeature, nUseCase))
		b.WriteString("Workstreams & CLI/API Tools & Features & Use Cases \\\\\n")
		b.WriteString("\\end{tabular}\\\\[20pt]\n\n")
	}

	b.WriteString("\\end{center}\n")
	b.WriteString("\\newpage\n\n")

	b.WriteString("\\tableofcontents\n\\newpage\n\n")

	// ─── SECTION 1: EXECUTIVE SUMMARY ───
	b.WriteString("\\section{Executive Summary}\n\n")

	if problem != "" {
		b.WriteString("\\subsection{The Challenge}\n\n")
		b.WriteString(fmt.Sprintf("%s\n\n", EscapeLatex(problem)))
	}

	if solution != "" {
		b.WriteString("\\subsection{Proposed Solution}\n\n")
		b.WriteString(fmt.Sprintf("%s\n\n", EscapeLatex(solution)))
	}

	// Matched services overview
	if pctx != nil && len(pctx.Services) > 0 {
		b.WriteString("\\subsection{Platform Capabilities Engaged}\n\n")
		b.WriteString(fmt.Sprintf("The Haiphen platform matched %d services to address this challenge. ", len(pctx.Services)))
		b.WriteString("Each service contributes a distinct analytical capability:\n\n")

		// Sort services by score descending
		type svcEntry struct {
			key   string
			score float64
		}
		var svcs []svcEntry
		for k, v := range pctx.Services {
			svcs = append(svcs, svcEntry{k, v})
		}
		sort.Slice(svcs, func(i, j int) bool { return svcs[i].score > svcs[j].score })

		b.WriteString("\\begin{tabularx}{\\textwidth}{llX}\n")
		b.WriteString("\\toprule\n")
		b.WriteString("\\textbf{Service} & \\textbf{Relevance} & \\textbf{Application} \\\\\n")
		b.WriteString("\\midrule\n")
		for _, s := range svcs {
			finding := ""
			if pctx.Findings != nil {
				finding = pctx.Findings[s.key]
			}
			if finding == "" {
				finding = serviceDesc(s.key)
			}
			b.WriteString(fmt.Sprintf("\\textcolor{%s}{\\textbf{%s}} & %.0f\\%% & %s \\\\\n",
				serviceColor(s.key), serviceLabel(s.key), s.score*100, EscapeLatex(finding)))
		}
		b.WriteString("\\bottomrule\n")
		b.WriteString("\\end{tabularx}\n\n")
	}

	if doc != nil && len(doc.Coordinates) > 0 {
		b.WriteString("\\subsection{Scope}\n\n")
		b.WriteString(fmt.Sprintf("This proposal covers %d implementation workstreams comprising %d deliverables:\n\n",
			len(doc.Coordinates), doc.Provenance.RequirementCount))
		b.WriteString("\\begin{enumerate}[nosep]\n")
		for _, coord := range doc.Coordinates {
			name := humanizeWorkstream(coord.DisplayName)
			nItems := len(coord.Items)
			nTools := len(coord.Tools)
			b.WriteString(fmt.Sprintf("  \\item \\textbf{%s} --- %d requirements, %d tools\n",
				EscapeLatex(name), nItems, nTools))
		}
		b.WriteString("\\end{enumerate}\n\n")
	}

	// ─── SECTION 2: SOLUTION ARCHITECTURE ───
	if doc != nil && len(doc.Coordinates) > 0 {
		b.WriteString("\\section{Solution Architecture}\n\n")

		for i, coord := range doc.Coordinates {
			name := humanizeWorkstream(coord.DisplayName)
			b.WriteString(fmt.Sprintf("\\subsection{%s}\n\n", EscapeLatex(name)))

			// Collect use-case items (tier 3) as the description of this workstream
			var useCases []planner.RequirementItem
			for _, item := range coord.Items {
				if item.AssetType == "use_case" && item.Description != "" && item.Description != item.Title {
					useCases = append(useCases, item)
				}
			}

			if len(useCases) > 0 {
				for _, uc := range useCases {
					b.WriteString(fmt.Sprintf("\\textbf{%s.} %s\n\n",
						EscapeLatex(uc.Title), EscapeLatex(uc.Description)))
					if uc.Solution != "" {
						b.WriteString(fmt.Sprintf("\\textit{%s}\n\n", EscapeLatex(uc.Solution)))
					}
				}
			}

			// CLI tools for this workstream
			var cliTools []planner.ToolSpec
			var apiTools []planner.ToolSpec
			var webhookTools []planner.ToolSpec
			for _, t := range coord.Tools {
				switch t.ToolType {
				case planner.ToolCLI:
					cliTools = append(cliTools, t)
				case planner.ToolAPI:
					apiTools = append(apiTools, t)
				case planner.ToolWebhook:
					webhookTools = append(webhookTools, t)
				}
			}

			if len(cliTools) > 0 {
				b.WriteString("\\paragraph{CLI Tooling}\n")
				b.WriteString("The following commands power this workstream:\n\n")
				b.WriteString("\\begin{clibox}\n")
				for j, t := range cliTools {
					b.WriteString(fmt.Sprintf("\\$ %s", EscapeLatex(t.Invocation)))
					if j < len(cliTools)-1 {
						b.WriteString(" \\\\\n")
					} else {
						b.WriteString("\n")
					}
				}
				b.WriteString("\\end{clibox}\n\n")
			}

			if len(apiTools) > 0 {
				b.WriteString("\\paragraph{API Endpoints}\n")
				b.WriteString("\\begin{itemize}[nosep,leftmargin=*]\n")
				for _, t := range apiTools {
					desc := t.Description
					if desc == "" || desc == t.Name {
						desc = t.Invocation
					}
					b.WriteString(fmt.Sprintf("  \\item \\texttt{%s}\n", EscapeLatex(t.Name)))
				}
				b.WriteString("\\end{itemize}\n\n")
			}

			if len(webhookTools) > 0 {
				b.WriteString("\\paragraph{Event Webhooks}\n")
				b.WriteString("Real-time event streams delivered to your infrastructure:\n\n")
				b.WriteString("\\begin{itemize}[nosep,leftmargin=*]\n")
				for _, t := range webhookTools {
					b.WriteString(fmt.Sprintf("  \\item \\texttt{%s}\n", EscapeLatex(t.Name)))
				}
				b.WriteString("\\end{itemize}\n\n")
			}

			if i < len(doc.Coordinates)-1 {
				b.WriteString("\\medskip\n")
			}
		}
	}

	// ─── SECTION 3: BUILD PLAN (phased by tier) ───
	if doc != nil {
		b.WriteString("\\section{Build Plan}\n\n")
		b.WriteString("Implementation follows a tiered progression. Each phase builds on the previous, ")
		b.WriteString("with CLI commands available at every stage to verify progress and begin using the platform immediately.\n\n")

		// Collect items by tier across all coordinates
		tierItems := map[int][]struct {
			item      planner.RequirementItem
			workstream string
		}{}
		for _, coord := range doc.Coordinates {
			wsName := humanizeWorkstream(coord.DisplayName)
			for _, item := range coord.Items {
				tierItems[item.Tier] = append(tierItems[item.Tier], struct {
					item      planner.RequirementItem
					workstream string
				}{item, wsName})
			}
		}

		phaseNames := map[int]string{
			0: "Setup \\& Onboarding",
			1: "Integration \\& Connectivity",
			2: "Feature Activation",
			3: "Use Case Delivery",
		}
		phaseDescs := map[int]string{
			0: "Install the Haiphen CLI, authenticate, and connect your infrastructure. These are the foundation commands that every subsequent phase depends on.",
			1: "Establish live data connections --- API endpoints, webhook subscriptions, and deployment pipelines. Once complete, data flows into the platform automatically.",
			2: "Activate platform features that process your data streams into actionable intelligence. These are the capabilities that run continuously once enabled.",
			3: "Full use-case delivery --- the end-to-end workflows that solve the original challenge. Each use case composes the features and integrations from previous phases.",
		}

		for tier := 0; tier <= 3; tier++ {
			items, ok := tierItems[tier]
			if !ok || len(items) == 0 {
				continue
			}

			b.WriteString(fmt.Sprintf("\\subsection{Phase %d: %s}\n\n", tier+1, phaseNames[tier]))
			b.WriteString(fmt.Sprintf("%s\n\n", phaseDescs[tier]))

			// Group CLI-invocable items separately
			var cliItems, otherItems []struct {
				item      planner.RequirementItem
				workstream string
			}
			for _, entry := range items {
				if entry.item.Invocation != "" && (entry.item.AssetType == "cli_command" || entry.item.AssetType == "cloud_deploy") {
					cliItems = append(cliItems, entry)
				} else {
					otherItems = append(otherItems, entry)
				}
			}

			if len(cliItems) > 0 {
				b.WriteString("\\begin{clibox}\n")
				for j, entry := range cliItems {
					b.WriteString(fmt.Sprintf("\\$ %s", EscapeLatex(entry.item.Invocation)))
					if j < len(cliItems)-1 {
						b.WriteString(" \\\\\n")
					} else {
						b.WriteString("\n")
					}
				}
				b.WriteString("\\end{clibox}\n\n")
			}

			if len(otherItems) > 0 {
				b.WriteString("\\begin{itemize}[nosep,leftmargin=*]\n")
				for _, entry := range otherItems {
					desc := entry.item.Description
					if desc == "" || desc == entry.item.Title {
						desc = entry.item.Title
					}
					b.WriteString(fmt.Sprintf("  \\item \\textbf{%s}", EscapeLatex(entry.item.Title)))
					if desc != entry.item.Title {
						b.WriteString(fmt.Sprintf(" --- %s", EscapeLatex(desc)))
					}
					b.WriteString(fmt.Sprintf(" \\hfill\\textcolor{haiphenGray}{\\scriptsize %s}\n",
						EscapeLatex(humanizeWorkstream(entry.workstream))))
				}
				b.WriteString("\\end{itemize}\n\n")
			}
		}
	}

	// ─── SECTION 4: DELIVERABLES ───
	if doc != nil {
		b.WriteString("\\section{Deliverables}\n\n")
		b.WriteString("The following table enumerates every tangible asset produced by this implementation.\n\n")

		// Collect all items with meaningful descriptions
		type deliverable struct {
			title      string
			desc       string
			assetType  string
			workstream string
			tier       int
		}
		var deliverables []deliverable
		for _, coord := range doc.Coordinates {
			wsName := humanizeWorkstream(coord.DisplayName)
			for _, item := range coord.Items {
				if item.Tier < 2 {
					continue // Tier 0/1 are setup, already covered in Build Plan
				}
				desc := item.Description
				if desc == item.Title {
					desc = ""
				}
				deliverables = append(deliverables, deliverable{
					title:      item.Title,
					desc:       desc,
					assetType:  item.AssetType,
					workstream: wsName,
					tier:       item.Tier,
				})
			}
		}

		if len(deliverables) > 0 {
			assetLabel := func(t string) string {
				labels := map[string]string{
					"feature": "Feature", "step": "Workflow Step", "use_case": "Use Case",
					"cli_command": "CLI Command", "api_endpoint": "API Endpoint",
					"webhook_event": "Webhook", "cloud_deploy": "Deployment",
				}
				if l, ok := labels[t]; ok {
					return l
				}
				return strings.ReplaceAll(t, "_", " ")
			}

			b.WriteString("{\\small\n")
			b.WriteString("\\begin{tabularx}{\\textwidth}{lllX}\n")
			b.WriteString("\\toprule\n")
			b.WriteString("\\textbf{Deliverable} & \\textbf{Type} & \\textbf{Workstream} & \\textbf{Description} \\\\\n")
			b.WriteString("\\midrule\n")
			for _, d := range deliverables {
				desc := d.desc
				if len(desc) > 80 {
					desc = desc[:77] + "..."
				}
				b.WriteString(fmt.Sprintf("%s & %s & %s & %s \\\\\n",
					EscapeLatex(d.title),
					EscapeLatex(assetLabel(d.assetType)),
					EscapeLatex(d.workstream),
					EscapeLatex(desc)))
			}
			b.WriteString("\\bottomrule\n")
			b.WriteString("\\end{tabularx}\n}\n\n")
		}
	}

	// ─── SECTION 5: SUMMARY & NEXT STEPS ───
	b.WriteString("\\section{Summary \\& Next Steps}\n\n")

	// Playback
	if problem != "" || solution != "" {
		b.WriteString("\\noindent\\fcolorbox{haiphenBlue}{haiphenBg}{\\parbox{\\dimexpr\\textwidth-2\\fboxsep-2\\fboxrule}{%\n")
		b.WriteString("\\textbf{Engagement Summary}\\par\\smallskip\n")
		if problem != "" {
			b.WriteString(fmt.Sprintf("\\textbf{Challenge:} %s\\par\\smallskip\n", EscapeLatex(problem)))
		}
		if solution != "" {
			b.WriteString(fmt.Sprintf("\\textbf{Solution:} %s\\par\\smallskip\n", EscapeLatex(solution)))
		}
		if doc != nil {
			var wsNames []string
			for _, c := range doc.Coordinates {
				wsNames = append(wsNames, humanizeWorkstream(c.DisplayName))
			}
			b.WriteString(fmt.Sprintf("\\textbf{Scope:} %d workstreams (%s) comprising %d deliverables.\n",
				len(doc.Coordinates), EscapeLatex(strings.Join(wsNames, ", ")), doc.Provenance.RequirementCount))
		}
		b.WriteString("}}\\\\[10pt]\n\n")
	}

	b.WriteString("\\subsection{Getting Started}\n\n")
	b.WriteString("Begin with the Phase 1 setup commands to onboard onto the Haiphen platform:\n\n")
	b.WriteString("\\begin{clibox}\n")
	b.WriteString("\\$ brew tap haiphenAI/tap \\&\\& brew install haiphen \\\\\n")
	b.WriteString("\\$ haiphen login \\\\\n")
	b.WriteString("\\$ haiphen broker init\n")
	b.WriteString("\\end{clibox}\n\n")
	b.WriteString("Your Haiphen account manager will schedule a follow-up to walk through Phase 2 integration ")
	b.WriteString("and begin tailoring the platform to your specific infrastructure.\n\n")

	// ─── BRANDING & DISCLAIMER PAGE ───
	b.WriteString("\\newpage\n")
	b.WriteString("\\thispagestyle{empty}\n")
	b.WriteString("\\vspace*{\\fill}\n")
	b.WriteString("\\begin{center}\n\n")

	b.WriteString("\\IfFileExists{robot_haiphen.png}{%\n")
	b.WriteString("  \\includegraphics[width=3cm]{robot_haiphen}\\\\[12pt]\n")
	b.WriteString("}{%\n")
	b.WriteString("  \\vspace{3cm}\\\\[12pt]\n")
	b.WriteString("}\n\n")

	b.WriteString("{\\Large\\textbf{Haiphen Intelligence Platform}}\\\\[6pt]\n")
	b.WriteString("{\\large\\textcolor{haiphenBlue}{Securing Financial Infrastructure at Scale}}\\\\[20pt]\n\n")

	b.WriteString("\\begin{minipage}{0.7\\textwidth}\n")
	b.WriteString("\\small\\color{haiphenGray}\n")
	b.WriteString("This proposal was generated by the Haiphen Intelligence Platform.\n")
	b.WriteString("All analysis is based on the problem description provided during the meeting\n")
	b.WriteString("and Haiphen's service catalog. No proprietary or privileged information\n")
	b.WriteString("was accessed during this assessment.\n\n")
	b.WriteString("This document is provided for informational purposes only and does not\n")
	b.WriteString("constitute legal, financial, or professional advice. Implementation timelines\n")
	b.WriteString("and deliverables are subject to scoping and mutual agreement.\n")
	b.WriteString("\\end{minipage}\\\\[24pt]\n\n")

	b.WriteString("\\href{https://haiphen.io/\\#mission}{\\textcolor{haiphenBlue}{Explore Our Mission \\& Services}}\\\\[6pt]\n")
	b.WriteString("\\href{mailto:jude@haiphen.io}{\\textcolor{haiphenBlue}{Contact: jude@haiphen.io}}\\\\[6pt]\n")
	b.WriteString("\\url{https://haiphen.io}\\\\[12pt]\n\n")

	b.WriteString("\\begin{minipage}{0.6\\textwidth}\n")
	b.WriteString("\\small\n")
	b.WriteString("\\textbf{Service Index}\\\\[4pt]\n")
	svcKeys := []string{"secure", "network", "graph", "risk", "causal", "supply"}
	for _, key := range svcKeys {
		b.WriteString(fmt.Sprintf("\\href{https://haiphen.io/\\#mission:svc-%s}{\\textcolor{%s}{\\textbf{%s}}} --- %s\\\\\n",
			key, serviceColor(key), serviceLabel(key), serviceDesc(key)))
	}
	b.WriteString("\\end{minipage}\n\n")

	b.WriteString("\\end{center}\n")
	b.WriteString("\\vspace*{\\fill}\n\n")

	b.WriteString("\\end{document}\n")
	return b.String()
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
