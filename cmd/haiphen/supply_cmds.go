package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/store"
	"github.com/haiphen/haiphen-cli/internal/supply"
)

// cmdSupplyDependencies adds `supply dependencies` — vendor dependency mapping.
func cmdSupplyDependencies(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		vendors string
		deps    string
		asJSON  bool
	)

	cmd := &cobra.Command{
		Use:   "dependencies",
		Short: "Map supplier dependency graph and identify critical paths",
		Long: `Build a vendor dependency DAG and analyze critical paths, single points of failure,
and risk scores per vendor.

Example:
  haiphen supply dependencies \
    --vendors '[{"name":"AWS","category":"cloud","criticality":5,"substitutes":2,"replacement_days":90,"status":"active"}]' \
    --deps '[{"from":"App","to":"AWS","type":"requires"}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var vList []supply.Vendor
			if err := json.Unmarshal([]byte(vendors), &vList); err != nil {
				return fmt.Errorf("--vendors must be valid JSON: %w", err)
			}

			var dList []supply.Dependency
			if deps != "" {
				if err := json.Unmarshal([]byte(deps), &dList); err != nil {
					return fmt.Errorf("--deps must be valid JSON: %w", err)
				}
			}

			g := supply.NewDependencyGraph()
			for _, v := range vList {
				if err := g.AddVendor(v); err != nil {
					return fmt.Errorf("adding vendor %s: %w", v.Name, err)
				}
			}
			for _, d := range dList {
				if err := g.AddDependency(d); err != nil {
					return fmt.Errorf("adding dependency %s->%s: %w", d.From, d.To, err)
				}
			}

			risks := g.AllRiskScores()

			if asJSON {
				result := map[string]any{
					"vendors":      vList,
					"dependencies": dList,
					"risk_scores":  risks,
				}
				out, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Vendor Dependency Analysis\n")
			fmt.Println(strings.Repeat("-", 60))
			fmt.Printf("  Vendors: %d  Dependencies: %d\n\n", len(vList), len(dList))

			fmt.Println("Risk Assessment:")
			for _, r := range risks {
				fmt.Printf("  %-20s  Risk: %5.1f  Criticality: %d  Substitutes: %d  Dependents: %d\n",
					r.Vendor, r.RiskScore, r.Criticality, r.Substitutes, r.Dependents)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&vendors, "vendors", "", "Vendors JSON array (required)")
	cmd.Flags().StringVar(&deps, "deps", "", "Dependencies JSON array")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSupplyConcentration adds `supply concentration` — HHI and SPOF analysis.
func cmdSupplyConcentration(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		exposures string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "concentration",
		Short: "Analyze counterparty concentration risk (HHI, SPOF)",
		Long: `Compute Herfindahl-Hirschman Index and identify single points of failure.
Generates redistribution plans for high-concentration scenarios.

Example:
  haiphen supply concentration --exposures '[{"counterparty":"Vendor A","volume_pct":60,"asset_value":1000000}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var exps []supply.Exposure
			if err := json.Unmarshal([]byte(exposures), &exps); err != nil {
				return fmt.Errorf("--exposures must be valid JSON: %w", err)
			}

			analyzer := supply.NewConcentrationAnalyzer()
			report, err := analyzer.Analyze(exps)
			if err != nil {
				return err
			}

			if asJSON {
				out, _ := json.MarshalIndent(report, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Concentration Analysis\n")
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  HHI:              %.0f (normalized: %.0f)\n", report.HHI, report.NormalizedHHI)
			fmt.Printf("  Risk Level:       %s\n", report.RiskLevel)
			fmt.Printf("  Counterparties:   %d\n", report.CounterpartyCount)
			fmt.Printf("  Top Counterparty: %s\n", report.TopCounterparty)
			fmt.Printf("  Max Exposure:     %.1f%%\n", report.MaxExposurePct)

			if len(report.SPOFList) > 0 {
				fmt.Printf("\nSingle Points of Failure:\n")
				for _, spof := range report.SPOFList {
					fmt.Printf("  %s (%.1f%%) — %s\n", spof.Counterparty, spof.VolumePct, spof.Reason)
				}
			}

			if len(report.RedistributionPlan) > 0 {
				fmt.Printf("\nRedistribution Plan:\n")
				for _, step := range report.RedistributionPlan {
					fmt.Printf("  %s -> %s  %.1f%%  (%.0f days)\n",
						step.FromCounterparty, step.ToCounterparty, step.VolumePct, step.EstDelayDays)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&exposures, "exposures", "", "Exposures JSON array (required)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSupplyCredit adds `supply credit` — credit monitoring and alert generation.
func cmdSupplyCredit(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		snapshots string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "credit",
		Short: "Monitor counterparty credit ratings and CDS spreads",
		Long: `Track credit snapshot sequences per counterparty and generate alerts
for downgrades, CDS widening, and operational issues.

Example:
  haiphen supply credit --snapshots '[{"counterparty":"Bank A","agency":"sp","rating":"A","cds_spread":80,"on_watch_list":false,"timestamp":"2024-01-15T00:00:00Z"}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var snaps []supply.CreditSnapshot
			if err := json.Unmarshal([]byte(snapshots), &snaps); err != nil {
				return fmt.Errorf("--snapshots must be valid JSON: %w", err)
			}

			monitor := supply.NewCreditMonitor()
			var allAlerts []supply.CreditAlert
			for _, s := range snaps {
				alerts := monitor.IngestCreditSnapshot(s)
				allAlerts = append(allAlerts, alerts...)
			}
			alerts := allAlerts

			if asJSON {
				result := map[string]any{
					"snapshots": snaps,
					"alerts":    alerts,
				}
				out, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Credit Monitor (%d snapshots processed)\n", len(snaps))
			fmt.Println(strings.Repeat("-", 50))

			if len(alerts) == 0 {
				fmt.Println("  No alerts generated.")
				return nil
			}

			fmt.Printf("  Alerts (%d):\n\n", len(alerts))
			for _, a := range alerts {
				fmt.Printf("  [%s] %s — %s\n", a.Severity, a.Counterparty, a.EventType)
				fmt.Printf("    %s -> %s\n", a.OldValue, a.NewValue)
				if a.Detail != "" {
					fmt.Printf("    %s\n", a.Detail)
				}
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&snapshots, "snapshots", "", "Credit snapshots JSON array (required)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSupplyDefault adds `supply default` — counterparty default scenario modeling.
func cmdSupplyDefault(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		exposures string
		triggers  string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "default",
		Short: "Model counterparty default probability and cascade impact",
		Long: `Simulate default scenarios using Merton model for probability estimation.
Accounts for netting, collateral, and cross-default cascades.

Example:
  haiphen supply default --exposures '[{"counterparty":"Bank A","gross_exposure":1000000,"netting_eligible":200000,"collateral_held":100000,"recovery_rate":0.4,"asset_value":5000000,"debt_face_value":3000000,"asset_volatility":0.3,"time_horizon_years":1}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var exps []supply.CounterpartyExposure
			if err := json.Unmarshal([]byte(exposures), &exps); err != nil {
				return fmt.Errorf("--exposures must be valid JSON: %w", err)
			}

			var trigs []supply.CrossDefaultTrigger
			if triggers != "" {
				if err := json.Unmarshal([]byte(triggers), &trigs); err != nil {
					return fmt.Errorf("--triggers must be valid JSON: %w", err)
				}
			}

			modeler := supply.NewDefaultModeler()
			var cpNames []string
			for _, exp := range exps {
				modeler.AddExposure(exp)
				cpNames = append(cpNames, exp.Counterparty)
			}
			for _, t := range trigs {
				if err := modeler.AddCrossDefault(t); err != nil {
					return fmt.Errorf("adding cross-default: %w", err)
				}
			}
			result, err := modeler.StressTest(cpNames)
			if err != nil {
				return err
			}

			if asJSON {
				out, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Default Scenario Analysis\n")
			fmt.Println(strings.Repeat("-", 60))
			fmt.Printf("  Scenario:    %s\n", result.Scenario)
			fmt.Printf("  Defaulted:   %s\n", strings.Join(result.DefaultedParties, ", "))
			fmt.Printf("  Gross Loss:  $%.2f\n", result.TotalGrossLoss)
			fmt.Printf("  Net Loss:    $%.2f\n", result.TotalNetLoss)
			fmt.Printf("  Cascade:     $%.2f\n", result.TotalCascade)
			fmt.Printf("  Bounded:     $%.2f\n\n", result.BoundedLoss)

			for _, imp := range result.Impacts {
				fmt.Printf("  %s\n", imp.Counterparty)
				fmt.Printf("    Gross: $%.2f  Netting: -$%.2f  Collateral: -$%.2f  Net: $%.2f\n",
					imp.GrossExposure, imp.NettingBenefit, imp.CollateralOffset, imp.NetLoss)
				fmt.Printf("    Default Prob: %.4f  Expected Loss: $%.2f\n",
					imp.DefaultProbability, imp.ExpectedLoss)
				if len(imp.CascadeImpacts) > 0 {
					for _, ci := range imp.CascadeImpacts {
						fmt.Printf("    -> %s (%s): $%.2f\n", ci.AffectedParty, ci.TriggerType, ci.AdditionalExposure)
					}
				}
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&exposures, "exposures", "", "Counterparty exposures JSON array (required)")
	cmd.Flags().StringVar(&triggers, "triggers", "", "Cross-default triggers JSON array")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSupplyDiversify adds `supply diversify` — counterparty diversification optimization.
func cmdSupplyDiversify(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		profiles  string
		targetHHI float64
		maxSingle float64
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "diversify",
		Short: "Optimize counterparty diversification to reduce concentration",
		Long: `Generate a diversification plan with actionable recommendations.
Includes migration timeline, cost estimates, and quality impact analysis.

Example:
  haiphen supply diversify --profiles '[{"name":"Vendor A","current_pct":60,"credit_quality":80,"operational_cap":90,"cost_basis_bps":10,"is_candidate":true,"max_capacity_pct":80}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var profs []supply.CounterpartyProfile
			if err := json.Unmarshal([]byte(profiles), &profs); err != nil {
				return fmt.Errorf("--profiles must be valid JSON: %w", err)
			}

			constraints := supply.DefaultDiversificationConstraints()
			if targetHHI > 0 {
				constraints.TargetHHI = targetHHI
			}
			if maxSingle > 0 {
				constraints.MaxSinglePct = maxSingle
			}

			optimizer := supply.NewDiversificationOptimizerWithDeps(nil, nil, constraints)
			plan, err := optimizer.Optimize(profs)
			if err != nil {
				return err
			}

			if asJSON {
				out, _ := json.MarshalIndent(plan, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Diversification Plan\n")
			fmt.Println(strings.Repeat("-", 60))
			fmt.Printf("  Current HHI:   %.0f\n", plan.CurrentHHI)
			fmt.Printf("  Target HHI:    %.0f\n", plan.TargetHHI)
			fmt.Printf("  Projected HHI: %.0f (reduction: %.0f)\n", plan.ProjectedHHI, plan.HHIReduction)
			fmt.Printf("  Quality:       %s\n", plan.QualityImpact)
			fmt.Printf("  Constraints:   %v\n", plan.ConstraintsMet)
			fmt.Printf("  Est. Cost:     $%.0f over %d weeks\n\n", plan.EstimatedCostUSD, plan.EstimatedWeeks)

			if len(plan.Recommendations) > 0 {
				fmt.Println("Recommendations:")
				for _, r := range plan.Recommendations {
					fmt.Printf("  [%s] %s: %.1f%% -> %.1f%% (%+.1f%%)\n",
						r.Action, r.Counterparty, r.CurrentPct, r.TargetPct, r.DeltaPct)
					fmt.Printf("    %s\n\n", r.Rationale)
				}
			}

			if len(plan.MigrationTimeline) > 0 {
				fmt.Println("Migration Timeline:")
				for _, step := range plan.MigrationTimeline {
					fmt.Printf("  Phase %d (week %d, %d days): %s — $%.0f\n",
						step.Phase, step.WeeksToStart, step.DurationDays, step.Description, step.EstCostUSD)
				}
			}

			if len(plan.ConstraintWarnings) > 0 {
				fmt.Println("\nWarnings:")
				for _, w := range plan.ConstraintWarnings {
					fmt.Printf("  - %s\n", w)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&profiles, "profiles", "", "Counterparty profiles JSON array (required)")
	cmd.Flags().Float64Var(&targetHHI, "target-hhi", 0, "Target HHI (default 2500)")
	cmd.Flags().Float64Var(&maxSingle, "max-single-pct", 0, "Max single counterparty percentage")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdSupplyScore adds `supply score` — multi-factor counterparty risk scoring.
func cmdSupplyScore(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		counterparties string
		asJSON         bool
	)

	cmd := &cobra.Command{
		Use:   "score",
		Short: "Score counterparty risk using multi-factor model",
		Long: `Compute composite risk scores (0-100) from credit, operational, financial,
and regulatory factors. Classifies into tiers: low_risk, moderate, high_risk.

Example:
  haiphen supply score --counterparties '[{"name":"Bank A","credit_rating":"A","cds_spread":80,"settlement_fail_rate":0.01,"uptime_pct":99.9,"capital_ratio":0.15}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var cps []supply.Counterparty
			if err := json.Unmarshal([]byte(counterparties), &cps); err != nil {
				return fmt.Errorf("--counterparties must be valid JSON: %w", err)
			}

			scorer := supply.NewScorer()
			scores := make([]supply.RiskScore, len(cps))
			for i, cp := range cps {
				scores[i] = scorer.Score(cp)
			}

			if asJSON {
				out, _ := json.MarshalIndent(scores, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Counterparty Risk Scores\n")
			fmt.Println(strings.Repeat("-", 60))
			for _, s := range scores {
				fmt.Printf("\n  %s\n", s.Counterparty)
				fmt.Printf("    Composite: %.1f/100  Tier: %s  Trend: %s\n",
					s.Composite, s.Tier, s.Trend)
				for _, f := range s.Factors {
					fmt.Printf("    %-15s  Score: %5.1f  Weight: %.2f  %s\n",
						f.Name, f.Score, f.Weight, f.Evidence)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&counterparties, "counterparties", "", "Counterparties JSON array (required)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// registerSupplySubcommands wires advanced supply subcommands into the supply parent.
func registerSupplySubcommands(supplyCmd *cobra.Command, cfg *config.Config, st store.Store) {
	supplyCmd.AddCommand(
		cmdSupplyDependencies(cfg, st),
		cmdSupplyConcentration(cfg, st),
		cmdSupplyCredit(cfg, st),
		cmdSupplyDefault(cfg, st),
		cmdSupplyDiversify(cfg, st),
		cmdSupplyScore(cfg, st),
	)
}
