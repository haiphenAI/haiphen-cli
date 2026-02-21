package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/causal"
	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/store"
)

// cmdCausalDAG adds `causal dag` — construct a causal DAG from events.
func cmdCausalDAG(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		events        string
		maxLagUS      int64
		minConfidence float64
		asJSON        bool
	)

	cmd := &cobra.Command{
		Use:   "dag",
		Short: "Construct causal DAG from events",
		Long: `Build a directed acyclic graph of causal relationships from event data.
Uses temporal ordering, Granger causality tests, and domain rules.

Example:
  haiphen causal dag --events '[{"id":"e1","timestamp_ns":1000000,"source":"exchange","event_type":"order"}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var evts []causal.Event
			if err := json.Unmarshal([]byte(events), &evts); err != nil {
				return fmt.Errorf("--events must be valid JSON: %w", err)
			}

			dcfg := causal.DefaultConfig()
			if maxLagUS > 0 {
				dcfg.MaxLagUS = maxLagUS
			}
			if minConfidence > 0 {
				dcfg.MinConfidence = minConfidence
			}

			constructor := causal.NewDAGConstructor(dcfg)
			dag := constructor.Construct(evts)

			if asJSON {
				out, _ := json.MarshalIndent(dag, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Causal DAG\n")
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Nodes: %d  Edges: %d  Root candidates: %d\n\n",
				len(dag.Nodes), len(dag.Edges), len(dag.RootCandidates))

			if len(dag.RootCandidates) > 0 {
				fmt.Println("Root candidates:")
				for _, id := range dag.RootCandidates {
					if node, ok := dag.Nodes[id]; ok {
						fmt.Printf("  %s (%s from %s)\n", id, node.Event.EventType, node.Event.Source)
					}
				}
			}

			if len(dag.Edges) > 0 {
				fmt.Printf("\nEdges (showing first %d):\n", min(20, len(dag.Edges)))
				for i, e := range dag.Edges {
					if i >= 20 {
						fmt.Printf("  ... (%d more edges)\n", len(dag.Edges)-20)
						break
					}
					fmt.Printf("  %s -> %s  [%s] confidence: %.2f  lag: %dµs\n",
						e.FromID, e.ToID, e.Type, e.Confidence, e.LagUS)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&events, "events", "", "Events JSON array (required)")
	cmd.Flags().Int64Var(&maxLagUS, "max-lag-us", 0, "Maximum lag in microseconds (default 10000)")
	cmd.Flags().Float64Var(&minConfidence, "min-confidence", 0, "Minimum edge confidence (default 0.5)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdCausalRootCause adds `causal root-cause` — root cause analysis from a DAG.
func cmdCausalRootCause(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		events       string
		incidentID   string
		maxCandidates int
		asJSON       bool
	)

	cmd := &cobra.Command{
		Use:   "root-cause",
		Short: "Run root cause analysis on event data",
		Long: `Build a causal DAG from events and perform backward traversal to identify root causes.
Ranks candidates by confidence, path depth, and domain/temporal scoring.

Example:
  haiphen causal root-cause --events '[...]' --incident e5`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var evts []causal.Event
			if err := json.Unmarshal([]byte(events), &evts); err != nil {
				return fmt.Errorf("--events must be valid JSON: %w", err)
			}

			dcfg := causal.DefaultConfig()
			constructor := causal.NewDAGConstructor(dcfg)
			dag := constructor.Construct(evts)

			rcCfg := causal.DefaultRootCauseConfig()
			if maxCandidates > 0 {
				rcCfg.MaxCandidates = maxCandidates
			}

			engine := causal.NewRootCauseEngine(dag, rcCfg)
			report := engine.Analyze(incidentID)

			if asJSON {
				out, _ := json.MarshalIndent(report, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Root Cause Analysis\n")
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Incident: %s (%s)\n", report.IncidentID, report.IncidentType)
			fmt.Printf("  Candidates: %d\n\n", len(report.Causes))

			for i, c := range report.Causes {
				fmt.Printf("  #%d  %s (%s from %s)\n", i+1, c.EventID, c.EventType, c.Source)
				fmt.Printf("      Confidence: %.2f  Path: %d hops  Rare: %v\n",
					c.Confidence, c.PathLength, c.IsRare)
				fmt.Printf("      %s\n", c.Explanation)
				fmt.Println()
			}

			if len(report.ContributingFactors) > 0 {
				fmt.Println("Contributing Factors:")
				for _, f := range report.ContributingFactors {
					fmt.Printf("  %s (%s) — %s\n", f.EventID, f.EventType, f.Description)
				}
			}

			if report.CausalChainSummary != "" {
				fmt.Printf("\nSummary: %s\n", report.CausalChainSummary)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&events, "events", "", "Events JSON array (required)")
	cmd.Flags().StringVar(&incidentID, "incident", "", "Incident event ID (required)")
	cmd.Flags().IntVar(&maxCandidates, "max-candidates", 0, "Maximum root cause candidates (default 10)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdCausalCascade adds `causal cascade` — cross-asset cascade detection.
func cmdCausalCascade(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		prices string
		asJSON bool
	)

	cmd := &cobra.Command{
		Use:   "cascade-detect",
		Short: "Detect cross-asset cascading failures from price data",
		Long: `Analyze price movements across asset classes to detect contagion patterns.
Identifies correlation spikes, lead-lag relationships, and matches known cascade signatures.

Example:
  haiphen causal cascade-detect --prices '[{"symbol":"SPY","price":450.0,"volume":1000000,"timestamp_ns":1000,"asset_class":"equity"}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var updates []causal.PriceUpdate
			if err := json.Unmarshal([]byte(prices), &updates); err != nil {
				return fmt.Errorf("--prices must be valid JSON: %w", err)
			}

			ccfg := causal.DefaultCascadeConfig()
			detector := causal.NewCascadeDetector(ccfg, nil)
			alerts := detector.Detect(updates)

			if asJSON {
				out, _ := json.MarshalIndent(alerts, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			if len(alerts) == 0 {
				fmt.Println("No cascade patterns detected.")
				return nil
			}

			fmt.Printf("Cascade Alerts (%d)\n", len(alerts))
			fmt.Println(strings.Repeat("-", 50))
			for _, a := range alerts {
				fmt.Printf("  [%s] %s cascade\n", a.Severity, a.Type)
				fmt.Printf("    Trigger: %s (%s)\n", a.TriggerAsset, a.TriggerClass)
				fmt.Printf("    Affected: %s\n", strings.Join(a.AffectedAssets, ", "))
				fmt.Printf("    Correlation: %.4f  Lead time: %.1fs\n", a.CrossCorrelation, a.LeadTimeS)
				if a.MatchedSignature != "" {
					fmt.Printf("    Matched: %s (similarity: %.2f)\n", a.MatchedSignature, a.SimilarityToHistoric)
				}
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&prices, "prices", "", "Price updates JSON array (required)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdCausalCounterfactual adds `causal counterfactual` — what-if execution analysis.
func cmdCausalCounterfactual(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		executions string
		scenarios  string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "counterfactual",
		Short: "Run counterfactual (what-if) execution analysis",
		Long: `Simulate alternative execution paths to evaluate venue, timing, and sizing decisions.
Computes P&L delta in basis points with confidence intervals.

Example:
  haiphen causal counterfactual \
    --executions '[{"order_id":"o1","symbol":"AAPL","side":"buy","quantity":100,"fill_price":150.0,"venue":"NYSE","timestamp_ns":1000}]' \
    --scenarios '[{"name":"Alt Venue","type":"venue","alt_venue":"BATS"}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var execs []causal.Execution
			if err := json.Unmarshal([]byte(executions), &execs); err != nil {
				return fmt.Errorf("--executions must be valid JSON: %w", err)
			}

			var scens []causal.Scenario
			if err := json.Unmarshal([]byte(scenarios), &scens); err != nil {
				return fmt.Errorf("--scenarios must be valid JSON: %w", err)
			}

			// Build a minimal DAG from execution events for the counterfactual engine.
			dcfg := causal.DefaultConfig()
			dag := causal.NewDAGConstructor(dcfg).Construct(nil)

			ccfg := causal.DefaultCounterfactualConfig()
			engine := causal.NewCounterfactualEngine(dag, ccfg)
			report := engine.Simulate(execs, nil, scens)

			if asJSON {
				out, _ := json.MarshalIndent(report, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Counterfactual Analysis\n")
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Actual P&L: $%.2f\n\n", report.ActualPnL)

			for _, alt := range report.Alternatives {
				fmt.Printf("  %s (%s)\n", alt.Scenario.Name, alt.Explanation)
				fmt.Printf("    Simulated P&L: $%.2f  Delta: %+.1f bps  Confidence: %.0f%%\n\n",
					alt.SimulatedPnL, alt.DeltaBPS, alt.Confidence*100)
			}

			if report.BestExecution != nil {
				fmt.Printf("Best execution:  %s (%+.1f bps)\n", report.BestExecution.Scenario.Name, report.BestExecution.DeltaBPS)
			}
			if report.WorstExecution != nil {
				fmt.Printf("Worst execution: %s (%+.1f bps)\n", report.WorstExecution.Scenario.Name, report.WorstExecution.DeltaBPS)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&executions, "executions", "", "Executions JSON array (required)")
	cmd.Flags().StringVar(&scenarios, "scenarios", "", "Scenarios JSON array (required)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdCausalTimeline adds `causal timeline` — incident timeline generation.
func cmdCausalTimeline(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		events    string
		incident  string
		format    string
		maxEvents int
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "timeline-build",
		Short: "Build regulatory-format incident timeline from events",
		Long: `Construct an ordered timeline from causal event data.
Supports SEC, FINRA, MiFID II, and JSON output formats.

Example:
  haiphen causal timeline-build --events '[...]' --incident e5 --format sec`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var evts []causal.Event
			if err := json.Unmarshal([]byte(events), &evts); err != nil {
				return fmt.Errorf("--events must be valid JSON: %w", err)
			}

			dcfg := causal.DefaultConfig()
			constructor := causal.NewDAGConstructor(dcfg)
			dag := constructor.Construct(evts)

			tcfg := causal.DefaultTimelineConfig()
			if maxEvents > 0 {
				tcfg.MaxEvents = maxEvents
			}
			tcfg.Format = causal.RegulatoryFormat(format)

			builder := causal.NewTimelineBuilder(dag, tcfg)
			timeline := builder.Build(incident, nil)

			if asJSON {
				out, _ := json.MarshalIndent(timeline, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Incident Timeline: %s\n", timeline.IncidentID)
			fmt.Println(strings.Repeat("-", 60))
			fmt.Printf("  Duration: %dms  Events: %d  Format: %s\n",
				timeline.DurationMS, len(timeline.Events), timeline.RegulatoryFormat)
			if timeline.Summary != "" {
				fmt.Printf("  Summary: %s\n", timeline.Summary)
			}
			if len(timeline.RootCauses) > 0 {
				fmt.Printf("  Root causes: %s\n", strings.Join(timeline.RootCauses, ", "))
			}
			fmt.Println()

			for _, ev := range timeline.Events {
				fmt.Printf("  %3d  %s  [%s] %s\n",
					ev.Sequence, ev.Timestamp, ev.EventType, ev.Description)
				if ev.CausalNote != "" {
					fmt.Printf("       %s\n", ev.CausalNote)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&events, "events", "", "Events JSON array (required)")
	cmd.Flags().StringVar(&incident, "incident", "", "Incident event ID")
	cmd.Flags().StringVar(&format, "format", "json", "Output format: json, sec, finra, mifid_ii")
	cmd.Flags().IntVar(&maxEvents, "max-events", 0, "Maximum events in timeline (default 1000)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdCausalPropagation adds `causal propagation` — real-time propagation risk monitoring.
func cmdCausalPropagation(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		prices    string
		positions string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "propagation",
		Short: "Monitor real-time correlation regime and cascade risk",
		Long: `Track rolling correlations across instruments to detect regime shifts
(normal → transition → crisis) and cascade risk scores.

Example:
  haiphen causal propagation --prices '[{"symbol":"SPY","price":450.0,"volume":1e6,"timestamp_ns":1000,"asset_class":"equity"}]' \
    --positions '[{"symbol":"SPY","quantity":100,"market_val":45000,"asset_class":"equity"}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var updates []causal.PriceUpdate
			if err := json.Unmarshal([]byte(prices), &updates); err != nil {
				return fmt.Errorf("--prices must be valid JSON: %w", err)
			}

			var pos []causal.Position
			if positions != "" {
				if err := json.Unmarshal([]byte(positions), &pos); err != nil {
					return fmt.Errorf("--positions must be valid JSON: %w", err)
				}
			}

			pcfg := causal.DefaultPropagationConfig()
			mon := causal.NewPropagationMonitor(pcfg, nil)
			if len(pos) > 0 {
				mon.SetPositions(pos)
			}
			status := mon.IngestBatch(updates)

			if asJSON {
				out, _ := json.MarshalIndent(status, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Propagation Monitor\n")
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Regime:          %s\n", status.Regime)
			fmt.Printf("  Correlation:     %.4f\n", status.CorrelationLevel)
			fmt.Printf("  Cascade Risk:    %.0f/100\n", status.CascadeRiskScore)
			fmt.Printf("  Spike Detected:  %v\n", status.SpikeDetected)
			if status.SpikeDetected {
				fmt.Printf("  Spike Instruments: %d\n", status.SpikeInstruments)
			}
			fmt.Printf("  Portfolio Exposure: $%.2f\n", status.PortfolioExposure)

			if len(status.HighCorrPairs) > 0 {
				fmt.Printf("\nHigh Correlation Pairs:\n")
				for _, p := range status.HighCorrPairs {
					fmt.Printf("  %s / %s  %.4f\n", p.SymbolA, p.SymbolB, p.Correlation)
				}
			}

			if len(status.MatchedPatterns) > 0 {
				fmt.Printf("\nMatched Patterns:\n")
				for _, mp := range status.MatchedPatterns {
					fmt.Printf("  %s (similarity: %.2f, lead: %.1fs)\n",
						mp.SignatureName, mp.Similarity, mp.LeadTimeS)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&prices, "prices", "", "Price updates JSON array (required)")
	cmd.Flags().StringVar(&positions, "positions", "", "Portfolio positions JSON array")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// registerCausalSubcommands wires advanced causal subcommands into the causal parent.
func registerCausalSubcommands(causalCmd *cobra.Command, cfg *config.Config, st store.Store) {
	causalCmd.AddCommand(
		cmdCausalDAG(cfg, st),
		cmdCausalRootCause(cfg, st),
		cmdCausalCascade(cfg, st),
		cmdCausalCounterfactual(cfg, st),
		cmdCausalTimeline(cfg, st),
		cmdCausalPropagation(cfg, st),
	)
}
