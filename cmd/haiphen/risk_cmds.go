package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/risk"
	"github.com/haiphen/haiphen-cli/internal/store"
)

// cmdRiskVaR adds `risk var` — Value-at-Risk computation.
func cmdRiskVaR(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		positions  string
		returns    string
		confidence float64
		method     string
		horizon    int
		mcPaths    int
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "var",
		Short: "Compute Value-at-Risk and Conditional VaR",
		Long: `Calculate portfolio VaR using parametric, historical, or Monte Carlo methods.
Outputs VaR, CVaR, marginal VaR, and component VaR per position.

Example:
  haiphen risk var --positions '[{"symbol":"AAPL","weight":0.6,"volatility":0.25,"current_value":100000}]' \
    --returns '[{"asset":"AAPL","returns":[0.01,-0.02,0.015]}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var pos []risk.Position
			if err := json.Unmarshal([]byte(positions), &pos); err != nil {
				return fmt.Errorf("--positions must be valid JSON: %w", err)
			}

			var ret []risk.ReturnSeries
			if returns != "" {
				if err := json.Unmarshal([]byte(returns), &ret); err != nil {
					return fmt.Errorf("--returns must be valid JSON: %w", err)
				}
			}

			vcfg := risk.DefaultVaRConfig()
			vcfg.Confidence = confidence
			vcfg.HorizonDays = horizon
			vcfg.MCPaths = mcPaths

			switch strings.ToLower(method) {
			case "parametric":
				vcfg.Method = risk.VaRParametric
			case "historical":
				vcfg.Method = risk.VaRHistorical
			case "montecarlo", "monte-carlo":
				vcfg.Method = risk.VaRMonteCarlo
			}

			report, err := risk.ComputeVaR(pos, ret, vcfg, nil)
			if err != nil {
				return err
			}

			if asJSON {
				out, _ := json.MarshalIndent(report, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Value-at-Risk Report\n")
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Portfolio Value: $%.2f\n", report.PortfolioValue)
			fmt.Printf("  Confidence:      %.1f%%\n", report.Confidence*100)
			fmt.Printf("  Horizon:         %d day(s)\n", report.HorizonDays)
			fmt.Printf("  Method:          %s\n", report.Method)
			fmt.Printf("\n  VaR:   $%.2f (%.2f%%)\n", report.VaR, report.VaRPct*100)
			fmt.Printf("  CVaR:  $%.2f (%.2f%%)\n", report.CVaR, report.CVaRPct*100)

			if len(report.MarginalVaR) > 0 {
				fmt.Printf("\nMarginal VaR:\n")
				for sym, val := range report.MarginalVaR {
					fmt.Printf("  %-10s $%.2f\n", sym, val)
				}
			}
			if len(report.ComponentVaR) > 0 {
				fmt.Printf("\nComponent VaR:\n")
				for sym, val := range report.ComponentVaR {
					fmt.Printf("  %-10s $%.2f\n", sym, val)
				}
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&positions, "positions", "", "Positions JSON array (required)")
	cmd.Flags().StringVar(&returns, "returns", "", "Return series JSON array")
	cmd.Flags().Float64Var(&confidence, "confidence", 0.95, "Confidence level (0-1)")
	cmd.Flags().StringVar(&method, "method", "parametric", "VaR method: parametric, historical, montecarlo")
	cmd.Flags().IntVar(&horizon, "horizon", 1, "Horizon in days")
	cmd.Flags().IntVar(&mcPaths, "mc-paths", 10000, "Monte Carlo simulation paths")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdRiskMonteCarlo adds `risk monte-carlo` — Monte Carlo portfolio simulation.
func cmdRiskMonteCarlo(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		positions    string
		numPaths     int
		horizon      int
		distribution string
		asJSON       bool
	)

	cmd := &cobra.Command{
		Use:   "monte-carlo",
		Short: "Run Monte Carlo portfolio simulation",
		Long: `Simulate correlated price paths using Geometric Brownian Motion or Student-T.
Generates terminal value distribution and portfolio statistics.

Example:
  haiphen risk monte-carlo --positions '[{"symbol":"AAPL","weight":0.5,"volatility":0.25,"expected_return":0.1,"current_value":50000}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var pos []risk.Position
			if err := json.Unmarshal([]byte(positions), &pos); err != nil {
				return fmt.Errorf("--positions must be valid JSON: %w", err)
			}

			scfg := risk.DefaultSimConfig()
			scfg.NumPaths = numPaths
			scfg.HorizonDays = horizon

			switch strings.ToLower(distribution) {
			case "gbm":
				scfg.Distribution = risk.DistGBM
			case "student-t", "studentt":
				scfg.Distribution = risk.DistStudentT
			}

			result, err := risk.RunMonteCarlo(pos, scfg, nil)
			if err != nil {
				return err
			}

			if asJSON {
				out, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Monte Carlo Simulation\n")
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Paths:        %d\n", scfg.NumPaths)
			fmt.Printf("  Horizon:      %d days\n", scfg.HorizonDays)
			fmt.Printf("  Distribution: %s\n", distribution)
			fmt.Printf("\nStatistics:\n")
			fmt.Printf("  Mean:     %.4f\n", result.Statistics.Mean)
			fmt.Printf("  StdDev:   %.4f\n", result.Statistics.StdDev)
			fmt.Printf("  Skewness: %.4f\n", result.Statistics.Skewness)
			fmt.Printf("  Kurtosis: %.4f\n", result.Statistics.Kurtosis)
			fmt.Printf("  Min:      %.4f\n", result.Statistics.Min)
			fmt.Printf("  Max:      %.4f\n", result.Statistics.Max)
			fmt.Printf("  Median:   %.4f\n", result.Statistics.Median)
			return nil
		},
	}

	cmd.Flags().StringVar(&positions, "positions", "", "Positions JSON array (required)")
	cmd.Flags().IntVar(&numPaths, "paths", 10000, "Number of simulation paths")
	cmd.Flags().IntVar(&horizon, "horizon", 21, "Horizon in trading days")
	cmd.Flags().StringVar(&distribution, "distribution", "gbm", "Distribution: gbm, student-t")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdRiskStress adds `risk stress` — stress test scenarios.
func cmdRiskStress(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		positions string
		scenario  string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "stress",
		Short: "Execute stress test scenarios against portfolio",
		Long: `Run predefined or custom stress scenarios (GFC2008, COVID2020, RateShock2022, SVB2023).
Computes per-position impacts, worst-case loss, and recovery estimates.

Example:
  haiphen risk stress --positions '[{"symbol":"AAPL","current_value":100000,"asset_class":"equity","sector":"technology"}]'
  haiphen risk stress --positions '...' --scenario GFC2008`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var pos []risk.Position
			if err := json.Unmarshal([]byte(positions), &pos); err != nil {
				return fmt.Errorf("--positions must be valid JSON: %w", err)
			}

			if scenario != "" {
				// Run single scenario.
				scenarios := risk.AllPredefinedScenarios()
				var matched *risk.StressScenarioDef
				for i, s := range scenarios {
					if strings.EqualFold(s.Name, scenario) {
						matched = &scenarios[i]
						break
					}
				}
				if matched == nil {
					names := make([]string, len(scenarios))
					for i, s := range scenarios {
						names[i] = s.Name
					}
					return fmt.Errorf("unknown scenario %q; available: %s", scenario, strings.Join(names, ", "))
				}

				result := risk.RunStressScenario(pos, *matched)

				if asJSON {
					out, _ := json.MarshalIndent(result, "", "  ")
					fmt.Println(string(out))
					return nil
				}

				printStressResult(result)
				return nil
			}

			// Run all predefined scenarios.
			suite := risk.RunAllStressTests(pos)

			if asJSON {
				out, _ := json.MarshalIndent(suite, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Stress Test Suite (%d scenarios)\n", len(suite.Scenarios))
			fmt.Println(strings.Repeat("-", 60))
			fmt.Printf("Worst scenario: %s (loss: $%.2f, %.2f%%)\n\n",
				suite.WorstScenario, suite.WorstLoss, suite.WorstLossPct*100)

			for _, r := range suite.Scenarios {
				fmt.Printf("  %-20s  Impact: $%10.2f (%+.2f%%)\n",
					r.Scenario, r.PortfolioImpact, r.PortfolioImpPct*100)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&positions, "positions", "", "Positions JSON array (required)")
	cmd.Flags().StringVar(&scenario, "scenario", "", "Specific scenario: GFC2008, COVID2020, RateShock2022, SVB2023 (default: all)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

func printStressResult(r risk.StressTestResult) {
	fmt.Printf("Stress Test: %s\n", r.Scenario)
	fmt.Println(strings.Repeat("-", 50))
	fmt.Printf("  %s\n", r.Description)
	fmt.Printf("  Portfolio Impact: $%.2f (%+.2f%%)\n", r.PortfolioImpact, r.PortfolioImpPct*100)
	fmt.Printf("  Worst-Case Loss:  $%.2f\n", r.WorstCaseLoss)
	if r.RecoveryEstimate != "" {
		fmt.Printf("  Recovery:         %s\n", r.RecoveryEstimate)
	}

	if len(r.PerPosition) > 0 {
		fmt.Printf("\nPer-Position Impact:\n")
		for _, p := range r.PerPosition {
			fmt.Printf("  %-10s  $%10.2f -> $%10.2f  (%+.2f%%)\n",
				p.Symbol, p.ValueBefore, p.ValueAfter, p.ImpactPct*100)
		}
	}
}

// cmdRiskCorrelation adds `risk correlation` — correlation matrix modeling.
func cmdRiskCorrelation(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		returns string
		method  string
		lambda  float64
		asJSON  bool
	)

	cmd := &cobra.Command{
		Use:   "correlation",
		Short: "Build asset correlation matrix (EWMA or DCC-GARCH)",
		Long: `Compute pairwise asset correlations using EWMA or DCC-GARCH models.
Detects correlation regime (normal, transition, crisis) and outputs eigenvalue analysis.

Example:
  haiphen risk correlation --returns '[{"asset":"AAPL","returns":[0.01,-0.02,0.015]},{"asset":"MSFT","returns":[0.008,-0.01,0.012]}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var series []risk.ReturnSeries
			if err := json.Unmarshal([]byte(returns), &series); err != nil {
				return fmt.Errorf("--returns must be valid JSON: %w", err)
			}

			var model *risk.CorrelationModel
			var err error

			switch strings.ToLower(method) {
			case "ewma":
				ecfg := risk.DefaultEWMAConfig()
				if lambda > 0 {
					ecfg.Lambda = lambda
				}
				model, err = risk.EWMACorrelation(series, ecfg)
			case "dcc-garch", "dcc":
				dcfg := risk.DefaultDCCConfig()
				model, err = risk.DCCGARCHCorrelation(series, dcfg)
			default:
				return fmt.Errorf("unknown method %q; use ewma or dcc-garch", method)
			}
			if err != nil {
				return err
			}

			if asJSON {
				out, _ := json.MarshalIndent(model, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Correlation Model (%s)\n", model.Method)
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Regime:           %s\n", model.Regime)
			fmt.Printf("  Half-Life:        %d periods\n", model.HalfLife)
			fmt.Printf("  Condition Number: %.2f\n", model.ConditionNumber)
			fmt.Printf("\nCorrelation Matrix (%dx%d):\n", len(model.Matrix), len(model.Matrix))

			// Print header.
			fmt.Printf("  %10s", "")
			for i := range model.Matrix {
				fmt.Printf("  %8s", series[i].Asset)
			}
			fmt.Println()

			for i, row := range model.Matrix {
				fmt.Printf("  %10s", series[i].Asset)
				for _, val := range row {
					fmt.Printf("  %8.4f", val)
				}
				fmt.Println()
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&returns, "returns", "", "Return series JSON array (required)")
	cmd.Flags().StringVar(&method, "method", "ewma", "Method: ewma, dcc-garch")
	cmd.Flags().Float64Var(&lambda, "lambda", 0, "EWMA decay factor (default 0.94)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdRiskLimits adds `risk limits` — risk limit monitoring.
func cmdRiskLimits(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		limits    string
		positions string
		asJSON    bool
	)

	cmd := &cobra.Command{
		Use:   "limits",
		Short: "Monitor risk limits and detect breaches",
		Long: `Check positions against risk limits (VaR, concentration, sector exposure, gross/net).
Reports utilization percentages and triggers alerts on breaches.

Example:
  haiphen risk limits --limits '[{"type":0,"name":"Portfolio VaR","threshold":50000,"warning_pct":0.8}]' \
    --positions '[{"symbol":"AAPL","current_value":100000}]'`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			var lims []risk.RiskLimit
			if err := json.Unmarshal([]byte(limits), &lims); err != nil {
				return fmt.Errorf("--limits must be valid JSON: %w", err)
			}

			var pos []risk.Position
			if err := json.Unmarshal([]byte(positions), &pos); err != nil {
				return fmt.Errorf("--positions must be valid JSON: %w", err)
			}

			mon := risk.NewRiskLimitMonitor(lims)
			result := mon.UpdatePositions(pos, nil)

			if asJSON {
				out, _ := json.MarshalIndent(result, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Risk Limit Monitor\n")
			fmt.Println(strings.Repeat("-", 60))

			alerts := mon.GetAlerts()
			if len(alerts) > 0 {
				fmt.Printf("\nAlerts (%d):\n", len(alerts))
				for _, a := range alerts {
					fmt.Printf("  [%d] %s\n", a.Type, a.Message)
				}
			} else {
				fmt.Println("  All limits within thresholds.")
			}

			fmt.Printf("\nLimits:\n")
			for _, l := range mon.GetLimits() {
				fmt.Printf("  %-25s  Current: %10.2f  Threshold: %10.2f\n",
					l.Name, l.CurrentValue, l.Threshold)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&limits, "limits", "", "Risk limits JSON array (required)")
	cmd.Flags().StringVar(&positions, "positions", "", "Positions JSON array (required)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// cmdRiskDrawdown adds `risk drawdown` — drawdown protection monitoring.
func cmdRiskDrawdown(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		initialValue float64
		currentValue float64
		asJSON       bool
	)

	cmd := &cobra.Command{
		Use:   "drawdown",
		Short: "Check portfolio drawdown thresholds",
		Long: `Monitor peak-to-trough drawdown with multi-tier protection.
Default tiers: 5% (alert), 8% (reduce position size 50%), 10% (halt new entries).

Example: haiphen risk drawdown --initial 100000 --current 92000`,
		Annotations: map[string]string{"tier": "pro"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if initialValue <= 0 {
				return fmt.Errorf("--initial is required (positive value)")
			}
			if currentValue <= 0 {
				return fmt.Errorf("--current is required (positive value)")
			}

			dcfg := risk.DefaultDrawdownConfig()
			dp := risk.NewDrawdownProtector(initialValue, dcfg)
			status := dp.Update(currentValue)

			if asJSON {
				out, _ := json.MarshalIndent(status, "", "  ")
				fmt.Println(string(out))
				return nil
			}

			fmt.Printf("Drawdown Analysis\n")
			fmt.Println(strings.Repeat("-", 50))
			fmt.Printf("  Peak:         $%.2f\n", status.PeakValue)
			fmt.Printf("  Current:      $%.2f\n", status.CurrentValue)
			fmt.Printf("  Trough:       $%.2f\n", status.TroughValue)
			fmt.Printf("  Current DD:   %.2f%%\n", status.CurrentDDPct*100)
			fmt.Printf("  Max DD:       %.2f%%\n", status.MaxDDPct*100)
			fmt.Printf("  Halted:       %v\n", status.IsHalted)

			if status.ActiveReduction > 0 {
				fmt.Printf("  Size Mult:    %.2fx\n", status.ActiveReduction)
			}

			actions := dp.GetAllActions()
			if len(actions) > 0 {
				fmt.Printf("\nTriggered Actions:\n")
				for _, a := range actions {
					fmt.Printf("  [%s] at %.2f%% — %s\n",
						a.ActionStr, a.ThresholdPct*100, a.Message)
				}
			}

			fmt.Printf("\nNew Entry Allowed: %v\n", dp.IsNewEntryAllowed())
			fmt.Printf("Size Multiplier:   %.2fx\n", dp.GetSizeMultiplier())
			return nil
		},
	}

	cmd.Flags().Float64Var(&initialValue, "initial", 0, "Initial portfolio value (required)")
	cmd.Flags().Float64Var(&currentValue, "current", 0, "Current portfolio value (required)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output as JSON")
	return cmd
}

// registerRiskSubcommands wires advanced risk subcommands into the risk parent.
func registerRiskSubcommands(riskCmd *cobra.Command, cfg *config.Config, st store.Store) {
	riskCmd.AddCommand(
		cmdRiskVaR(cfg, st),
		cmdRiskMonteCarlo(cfg, st),
		cmdRiskStress(cfg, st),
		cmdRiskCorrelation(cfg, st),
		cmdRiskLimits(cfg, st),
		cmdRiskDrawdown(cfg, st),
	)
}
