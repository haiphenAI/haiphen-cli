package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/graph"
	"github.com/haiphen/haiphen-cli/internal/store"
)

// cmdGraphExtract adds `graph extract` — entity extraction from text/documents.
func cmdGraphExtract(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		file    string
		docType string
		asJSON  bool
	)

	cmd := &cobra.Command{
		Use:   "extract [text]",
		Short: "Extract entities (companies, persons, dates, events) from text",
		Long: `Run named entity recognition on text or document files.
Identifies companies, persons, monetary values, dates, and corporate events.

Example:
  haiphen graph extract "Apple acquired Beats Electronics for $3 billion"
  haiphen graph extract --file filing.txt --doc-type filing_10k`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var text string
			if file != "" {
				data, err := os.ReadFile(file)
				if err != nil {
					return fmt.Errorf("reading file: %w", err)
				}
				text = string(data)
			} else if len(args) > 0 {
				text = strings.Join(args, " ")
			} else {
				return fmt.Errorf("provide text as argument or --file")
			}

			dt := graph.DocType(docType)
			entitySet := graph.ExtractEntities(text, dt)

			if asJSON {
				out, _ := json.MarshalIndent(entitySet, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Extracted %d entities:\n\n", len(entitySet.Entities))
			for _, e := range entitySet.Entities {
				fmt.Printf("  %-10s  %-30s  confidence: %.2f  mentions: %d\n",
					e.Type, e.Name, e.Confidence, len(e.Mentions))
				if len(e.Aliases) > 0 {
					fmt.Printf("             aliases: %s\n", strings.Join(e.Aliases, ", "))
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&file, "file", "", "Input file path")
	cmd.Flags().StringVar(&docType, "doc-type", "news", "Document type: filing_10k, filing_10q, filing_8k, transcript, news")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdGraphMap adds `graph map` — relationship mapping from entities.
func cmdGraphMap(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		file    string
		docType string
		asJSON  bool
	)

	cmd := &cobra.Command{
		Use:   "map [text]",
		Short: "Map entity relationships from text",
		Long: `Extract entities and map relationships (ownership, directorship, supply chain, etc.).

Example:
  haiphen graph map "Tim Cook is CEO of Apple Inc, which supplies components to Samsung"
  haiphen graph map --file sec-filing.txt --doc-type filing_10k`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var text string
			if file != "" {
				data, err := os.ReadFile(file)
				if err != nil {
					return fmt.Errorf("reading file: %w", err)
				}
				text = string(data)
			} else if len(args) > 0 {
				text = strings.Join(args, " ")
			} else {
				return fmt.Errorf("provide text as argument or --file")
			}

			dt := graph.DocType(docType)
			entities := graph.ExtractEntities(text, dt)
			relSet := graph.MapRelationships(entities, text, dt)

			if asJSON {
				result := map[string]any{
					"entities":      entities,
					"relationships": relSet,
				}
				out, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Entities: %d  Relationships: %d\n\n", len(entities.Entities), len(relSet.Relationships))
			for _, r := range relSet.Relationships {
				fmt.Printf("  %s -[%s]-> %s  (confidence: %.2f)\n",
					r.FromEntity, r.Type, r.ToEntity, r.Confidence)
				if r.EvidenceSpan != "" {
					fmt.Printf("    evidence: %q\n", truncate(r.EvidenceSpan, 80))
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&file, "file", "", "Input file path")
	cmd.Flags().StringVar(&docType, "doc-type", "news", "Document type: filing_10k, filing_10q, filing_8k, transcript, news")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdGraphInterlock adds `graph interlock` — board interlock detection.
func cmdGraphInterlock(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		portfolio string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "interlock",
		Short: "Detect board interlocks across portfolio companies",
		Long: `Detect shared directors and officers across portfolio companies.
Identifies governance risk from overlapping board memberships.

Example: haiphen graph interlock --portfolio "AAPL,MSFT,GOOGL"`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if portfolio == "" {
				return fmt.Errorf("--portfolio is required (comma-separated company IDs)")
			}

			ids := strings.Split(portfolio, ",")
			for i := range ids {
				ids[i] = strings.TrimSpace(ids[i])
			}

			gs := graph.NewGraphStore()
			detector := graph.NewInterlockDetector(gs)
			interlocks := detector.DetectInterlocks(ids)

			if asJSON {
				out, _ := json.MarshalIndent(interlocks, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			if len(interlocks) == 0 {
				fmt.Println("No board interlocks detected.")
				return nil
			}

			fmt.Printf("Detected %d interlocks:\n\n", len(interlocks))
			for _, il := range interlocks {
				fmt.Printf("  %s  (significance: %.2f)\n", il.Person.Label, il.SignificanceScore)
				for _, entry := range il.Companies {
					fmt.Printf("    %s — %s\n", entry.Company.Label, strings.Join(entry.Roles, ", "))
				}
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&portfolio, "portfolio", "", "Comma-separated company entity IDs (required)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdGraphOwnership adds `graph ownership` — ownership chain traversal for UBO discovery.
func cmdGraphOwnership(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		targetID string
		maxDepth int
		minPct   float64
		asJSON   bool
	)

	cmd := &cobra.Command{
		Use:   "ownership-trace",
		Short: "Trace ownership chain to find Ultimate Beneficial Owner",
		Long: `Recursive ownership traversal via BFS to discover UBO.
Follows ownership edges, handles circular structures, and computes effective ownership percentages.

Example: haiphen graph ownership-trace --target-id "entity-123" --max-depth 5`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if targetID == "" {
				return fmt.Errorf("--target-id is required")
			}

			gs := graph.NewGraphStore()
			ocfg := graph.DefaultOwnershipConfig()
			ocfg.MaxDepth = maxDepth
			ocfg.MinOwnershipPct = minPct

			traversor := graph.NewOwnershipTraversor(gs, ocfg)
			chain := traversor.TraceOwnership(targetID)

			if asJSON {
				out, _ := json.MarshalIndent(chain, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Ownership Chain for: %s\n", chain.Target.Label)
			fmt.Println(strings.Repeat("-", 50))
			if chain.UBO != nil {
				fmt.Printf("UBO: %s (effective: %.1f%%)\n", chain.UBO.Label, chain.EffectivePct)
			}
			fmt.Printf("Confidence: %.2f  Cycles: %v\n\n", chain.Confidence, chain.CyclesDetected)

			for _, hop := range chain.Chain {
				fmt.Printf("  Hop %d: %s (%.1f%%)\n", hop.Hop, hop.Entity.Label, hop.OwnershipPct)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&targetID, "target-id", "", "Target entity ID (required)")
	cmd.Flags().IntVar(&maxDepth, "max-depth", 5, "Maximum traversal depth")
	cmd.Flags().Float64Var(&minPct, "min-pct", 5.0, "Minimum ownership percentage to traverse")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdGraphSignals adds `graph signals` — event signal generation from graph changes.
func cmdGraphSignals(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		file    string
		docType string
		asJSON  bool
	)

	cmd := &cobra.Command{
		Use:   "event-signals",
		Short: "Generate trading signals from corporate events in text",
		Long: `Detect corporate events (acquisitions, executive changes, etc.) and generate
trading signals with propagation analysis across the knowledge graph.

Example: haiphen graph event-signals --file news-article.txt`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var text string
			if file != "" {
				data, err := os.ReadFile(file)
				if err != nil {
					return fmt.Errorf("reading file: %w", err)
				}
				text = string(data)
			} else if len(args) > 0 {
				text = strings.Join(args, " ")
			} else {
				return fmt.Errorf("provide text as argument or --file")
			}

			dt := graph.DocType(docType)
			entities := graph.ExtractEntities(text, dt)

			gs := graph.NewGraphStore()
			scfg := graph.DefaultEventSignalConfig()
			gen := graph.NewEventSignalGenerator(gs, scfg)
			signals := gen.GenerateFromEntities(entities)

			if asJSON {
				out, _ := json.MarshalIndent(signals, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			if len(signals) == 0 {
				fmt.Println("No event signals detected.")
				return nil
			}

			fmt.Printf("Generated %d event signals:\n\n", len(signals))
			for _, sig := range signals {
				fmt.Printf("  [%s] %s  strength: %.2f\n",
					sig.EventType, sig.PrimaryEntity, sig.SignalStrength)
				if len(sig.AffectedEntities) > 0 {
					names := make([]string, 0, len(sig.AffectedEntities))
					for _, ae := range sig.AffectedEntities {
						names = append(names, fmt.Sprintf("%s(%.0f%%)", ae.Entity, ae.Strength*100))
					}
					fmt.Printf("    affected: %s\n", strings.Join(names, ", "))
				}
				if sig.Evidence != "" {
					fmt.Printf("    evidence: %q\n", truncate(sig.Evidence, 80))
				}
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&file, "file", "", "Input file path")
	cmd.Flags().StringVar(&docType, "doc-type", "news", "Document type: filing_10k, filing_10q, filing_8k, transcript, news")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// truncate shortens a string to max length, appending "..." if truncated.
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}

// registerGraphSubcommands wires advanced graph subcommands into the graph parent.
func registerGraphSubcommands(graphCmd *cobra.Command, cfg *config.Config, st store.Store) {
	graphCmd.AddCommand(
		cmdGraphExtract(cfg, st),
		cmdGraphMap(cfg, st),
		cmdGraphInterlock(cfg, st),
		cmdGraphOwnership(cfg, st),
		cmdGraphSignals(cfg, st),
	)
}
