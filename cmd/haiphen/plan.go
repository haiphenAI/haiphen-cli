package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/haiphen/haiphen-cli/internal/config"
	"github.com/haiphen/haiphen-cli/internal/planner"
	"github.com/haiphen/haiphen-cli/internal/store"
)

func cmdPlan(cfg *config.Config, st store.Store) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Development planning — extract coordinates from use cases",
	}

	cmd.AddCommand(
		cmdPlanExtract(cfg, st),
		cmdPlanSolve(cfg, st),
		cmdPlanReport(cfg, st),
		cmdPlanInterview(cfg, st),
		cmdPlanFeedback(cfg, st),
		cmdPlanRegress(cfg, st),
	)
	return cmd
}

// ---- plan extract ----

func cmdPlanExtract(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		inputFile     string
		inlineText    string
		outputFile    string
		asJSON        bool
		problemName   string
		discoveryMode string
	)

	cmd := &cobra.Command{
		Use:   "extract",
		Short: "Extract coordinates from use case text → ProblemSpec JSON",
		Long: `Parse use case text into (Input, Action, Output) triples, chain them
into an information flow DAG, build a Service×Action×Object tensor,
run Tucker decomposition for latent coordinates, score nodes for
priority/blast-radius/concentration, and output a ProblemSpec JSON
compatible with the Lagrangian solver.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			// Read input text
			var text string
			switch {
			case inlineText != "":
				text = inlineText
			case inputFile != "":
				data, err := os.ReadFile(inputFile)
				if err != nil {
					return fmt.Errorf("read input file: %w", err)
				}
				text = string(data)
			case inputFile == "" && inlineText == "":
				return fmt.Errorf("provide --input <file> or --text <string>")
			}

			if strings.TrimSpace(text) == "" {
				return fmt.Errorf("input text is empty")
			}

			// Configure
			planCfg := planner.DefaultPlanConfig()
			if problemName != "" {
				planCfg.Name = problemName
			} else if inputFile != "" {
				planCfg.Name = strings.TrimSuffix(filepath.Base(inputFile), filepath.Ext(inputFile))
			}

			// Discovery mode
			switch strings.ToLower(discoveryMode) {
			case "service":
				planCfg.DiscoveryMode = planner.ModeService
			case "tucker":
				planCfg.DiscoveryMode = planner.ModeTucker
			case "auto", "":
				planCfg.DiscoveryMode = planner.ModeAuto
			default:
				return fmt.Errorf("invalid --discovery-mode %q: must be service, tucker, or auto", discoveryMode)
			}

			// Run pipeline
			result := planner.RunPipeline(text, planCfg)

			// Output
			specJSON, err := json.MarshalIndent(result.ProblemSpec, "", "  ")
			if err != nil {
				return fmt.Errorf("marshal ProblemSpec: %w", err)
			}

			if outputFile != "" {
				if err := os.WriteFile(outputFile, specJSON, 0644); err != nil {
					return fmt.Errorf("write output: %w", err)
				}
				fmt.Fprintf(os.Stderr, "ProblemSpec written to %s\n", outputFile)
			}

			if asJSON || outputFile == "" {
				fmt.Println(string(specJSON))
			}

			// Print summary to stderr
			coords := result.Coordinates
			mode := "service"
			if len(result.DiscoveredCoordinates) > 0 {
				mode = "tucker"
			}
			fmt.Fprintf(os.Stderr, "\nExtracted %d coordinates (%s mode) from %d triples:\n", len(coords), mode, len(result.Scores))
			for _, c := range coords {
				fmt.Fprintf(os.Stderr, "  %-20s mass=%.2f  damping=%.2f  [%s]\n",
					c.Name, c.Mass, c.Damping, strings.Join(c.Tags, ", "))
			}

			if result.Tensor != nil {
				fmt.Fprintf(os.Stderr, "\nTensor: %d×%d×%d (density=%.2f%%)\n",
					result.Tensor.DimS, result.Tensor.DimA, result.Tensor.DimO,
					result.Tensor.Density()*100)
			}

			if deps, ok := result.ProblemSpec["dependencies"]; ok {
				if ds, ok := deps.([]map[string]any); ok {
					fmt.Fprintf(os.Stderr, "Dependencies: %d\n", len(ds))
				}
			}
			if coup, ok := result.ProblemSpec["couplings"]; ok {
				if cs, ok := coup.([]map[string]any); ok {
					fmt.Fprintf(os.Stderr, "Couplings: %d\n", len(cs))
				}
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&inputFile, "input", "", "Input use case text file")
	cmd.Flags().StringVar(&inlineText, "text", "", "Inline use case text")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output ProblemSpec JSON file")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print ProblemSpec JSON to stdout")
	cmd.Flags().StringVar(&problemName, "name", "", "Problem name (default: input filename)")
	cmd.Flags().StringVar(&discoveryMode, "discovery-mode", "auto", "Coordinate discovery mode: service, tucker, auto")
	return cmd
}

// ---- plan solve ----

func cmdPlanSolve(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		specFile   string
		outputFile string
		plotFile   string
		solverDir  string
	)

	cmd := &cobra.Command{
		Use:   "solve",
		Short: "Solve a ProblemSpec → trajectory via Lagrangian solver",
		Long: `Calls the Python Lagrangian solver (direct transcription with SLSQP)
on a ProblemSpec JSON file and outputs the phased trajectory.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if specFile == "" {
				return fmt.Errorf("provide --spec <file>")
			}

			// Find solver
			solverPath := findSolverCLI(solverDir)
			if solverPath == "" {
				return fmt.Errorf("cannot find Lagrangian solver cli.py\n" +
					"  Set --solver-dir or ensure experiments/lagrangian-planner/ exists")
			}

			// Build command
			cmdArgs := []string{solverPath, "solve", specFile}
			if outputFile != "" {
				cmdArgs = append(cmdArgs, "--output", outputFile)
			}
			if plotFile != "" {
				cmdArgs = append(cmdArgs, "--plot", plotFile)
			}

			solverCmd := exec.CommandContext(cmd.Context(), "python3", cmdArgs...)
			solverCmd.Stdout = os.Stdout
			solverCmd.Stderr = os.Stderr

			if err := solverCmd.Run(); err != nil {
				return fmt.Errorf("solver failed: %w", err)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&specFile, "spec", "", "ProblemSpec JSON file (required)")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output trajectory JSON file")
	cmd.Flags().StringVar(&plotFile, "plot", "", "Save trajectory plot to file")
	cmd.Flags().StringVar(&solverDir, "solver-dir", "", "Path to Lagrangian solver directory")
	return cmd
}

// ---- plan report ----

func cmdPlanReport(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		trajectoryFile string
		outputFile     string
	)

	cmd := &cobra.Command{
		Use:   "report",
		Short: "Convert trajectory → phased development requirements",
		Long: `Reads a trajectory JSON from the solver and converts its phases into
human-readable development requirements, one section per phase.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if trajectoryFile == "" {
				return fmt.Errorf("provide --trajectory <file>")
			}

			data, err := os.ReadFile(trajectoryFile)
			if err != nil {
				return fmt.Errorf("read trajectory: %w", err)
			}

			var traj trajectoryOutput
			if err := json.Unmarshal(data, &traj); err != nil {
				return fmt.Errorf("decode trajectory: %w", err)
			}

			report := generateReport(traj)

			if outputFile != "" {
				if err := os.WriteFile(outputFile, []byte(report), 0644); err != nil {
					return fmt.Errorf("write report: %w", err)
				}
				fmt.Fprintf(os.Stderr, "Report written to %s\n", outputFile)
			} else {
				fmt.Print(report)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&trajectoryFile, "trajectory", "", "Trajectory JSON file (required)")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output requirements markdown file")
	return cmd
}

// ---- plan interview ----

func cmdPlanInterview(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		codebase   string
		language   string
		outputFile string
		solve      bool
		solverDir  string
	)

	cmd := &cobra.Command{
		Use:   "interview",
		Short: "Interactive interview → ProblemSpec via Python engine",
		Long: `Launches the Python interview REPL which asks about your codebase,
extracts use cases interactively, and writes a ProblemSpec JSON.
Optionally chains into the solver if --solve is given.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			solverPath := findSolverCLI(solverDir)
			if solverPath == "" {
				return fmt.Errorf("cannot find Lagrangian solver cli.py\n" +
					"  Set --solver-dir or ensure experiments/lagrangian-planner/ exists")
			}

			cmdArgs := []string{solverPath, "interview"}
			if codebase != "" {
				cmdArgs = append(cmdArgs, "--codebase", codebase)
			}
			if language != "" {
				cmdArgs = append(cmdArgs, "--language", language)
			}
			if outputFile != "" {
				cmdArgs = append(cmdArgs, "--output", outputFile)
			}

			interviewCmd := exec.CommandContext(cmd.Context(), "python3", cmdArgs...)
			interviewCmd.Stdin = os.Stdin
			interviewCmd.Stdout = os.Stdout
			interviewCmd.Stderr = os.Stderr

			if err := interviewCmd.Run(); err != nil {
				return fmt.Errorf("interview failed: %w", err)
			}

			// Chain into solve if requested
			if solve && outputFile != "" {
				fmt.Fprintf(os.Stderr, "\nChaining into solver...\n")
				solveCmdArgs := []string{solverPath, "solve", outputFile}
				solveCmd := exec.CommandContext(cmd.Context(), "python3", solveCmdArgs...)
				solveCmd.Stdout = os.Stdout
				solveCmd.Stderr = os.Stderr

				if err := solveCmd.Run(); err != nil {
					return fmt.Errorf("solve after interview failed: %w", err)
				}
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&codebase, "codebase", "", "Path to codebase for context")
	cmd.Flags().StringVar(&language, "language", "", "Programming language hint")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output ProblemSpec JSON file")
	cmd.Flags().BoolVar(&solve, "solve", false, "Chain into solver after interview")
	cmd.Flags().StringVar(&solverDir, "solver-dir", "", "Path to Lagrangian solver directory")
	return cmd
}

// ---- plan feedback ----

func cmdPlanFeedback(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		specFile    string
		resultsFile string
		outputFile  string
		solverDir   string
	)

	cmd := &cobra.Command{
		Use:   "feedback",
		Short: "Run feedback analysis on solver results",
		Long: `Calls the Python feedback loop which compares solver trajectory
against test results and produces a feedback report with convergence
metrics and suggested adjustments.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if specFile == "" {
				return fmt.Errorf("provide --spec <file>")
			}

			solverPath := findSolverCLI(solverDir)
			if solverPath == "" {
				return fmt.Errorf("cannot find Lagrangian solver cli.py\n" +
					"  Set --solver-dir or ensure experiments/lagrangian-planner/ exists")
			}

			cmdArgs := []string{solverPath, "feedback", specFile}
			if resultsFile != "" {
				cmdArgs = append(cmdArgs, "--results", resultsFile)
			}
			if outputFile != "" {
				cmdArgs = append(cmdArgs, "--output", outputFile)
			}

			feedbackCmd := exec.CommandContext(cmd.Context(), "python3", cmdArgs...)
			var stdout bytes.Buffer
			feedbackCmd.Stdout = &stdout
			feedbackCmd.Stderr = os.Stderr

			if err := feedbackCmd.Run(); err != nil {
				return fmt.Errorf("feedback failed: %w", err)
			}

			// Parse and display feedback report
			var report map[string]any
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
				// Not JSON — just print raw output
				fmt.Print(stdout.String())
				return nil
			}

			// Pretty-print
			reportJSON, _ := json.MarshalIndent(report, "", "  ")
			fmt.Println(string(reportJSON))

			// Print convergence summary
			if maxSigma, ok := report["max_sigma"]; ok {
				fmt.Fprintf(os.Stderr, "\nmax_sigma: %v\n", maxSigma)
			}
			if converged, ok := report["converged"]; ok {
				fmt.Fprintf(os.Stderr, "converged: %v\n", converged)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&specFile, "spec", "", "ProblemSpec JSON file (required)")
	cmd.Flags().StringVar(&resultsFile, "results", "", "Test results JSON file")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output feedback JSON file")
	cmd.Flags().StringVar(&solverDir, "solver-dir", "", "Path to Lagrangian solver directory")
	return cmd
}

// ---- plan regress ----

func cmdPlanRegress(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		inputFile     string
		inlineText    string
		codebase      string
		language      string
		outputDir     string
		maxIterations int
		solverDir     string
	)

	cmd := &cobra.Command{
		Use:   "regress",
		Short: "Regression loop: extract → solve → feedback → refine",
		Long: `Iteratively refines coordinates by running the full pipeline in a loop:
  1. Go: RunPipeline(text) → ProblemSpec (with Tucker coordinates)
  2. Python: solve → trajectory
  3. Python: feedback → convergence report
  4. Go: CheckConvergence → done or adjust ranks and repeat

Each iteration writes to output-dir/iteration_N/.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			// Read input text
			var text string
			switch {
			case inlineText != "":
				text = inlineText
			case inputFile != "":
				data, err := os.ReadFile(inputFile)
				if err != nil {
					return fmt.Errorf("read input: %w", err)
				}
				text = string(data)
			default:
				return fmt.Errorf("provide --input <file> or --text <string>")
			}

			if strings.TrimSpace(text) == "" {
				return fmt.Errorf("input text is empty")
			}

			// Find solver
			solverPath := findSolverCLI(solverDir)
			if solverPath == "" {
				return fmt.Errorf("cannot find Lagrangian solver cli.py\n" +
					"  Set --solver-dir or ensure experiments/lagrangian-planner/ exists")
			}

			// Set up output directory
			if outputDir == "" {
				outputDir = "regress_output"
			}
			if err := os.MkdirAll(outputDir, 0755); err != nil {
				return fmt.Errorf("create output dir: %w", err)
			}

			// Configure
			planCfg := planner.DefaultPlanConfig()
			planCfg.DiscoveryMode = planner.ModeTucker
			if inputFile != "" {
				planCfg.Name = strings.TrimSuffix(filepath.Base(inputFile), filepath.Ext(inputFile))
			}
			_ = codebase // reserved for future use
			_ = language // reserved for future use

			rc := planner.DefaultRegressionConfig()
			if maxIterations > 0 {
				rc.MaxIterations = maxIterations
			}

			state := &planner.RegressionState{}

			for iter := 0; iter < rc.MaxIterations; iter++ {
				state.Iteration = iter
				iterDir := filepath.Join(outputDir, fmt.Sprintf("iteration_%d", iter))
				if err := os.MkdirAll(iterDir, 0755); err != nil {
					return fmt.Errorf("create iteration dir: %w", err)
				}

				fmt.Fprintf(os.Stderr, "\n=== Iteration %d ===\n", iter)

				// Step 1: Go pipeline → ProblemSpec
				result := planner.RunPipeline(text, planCfg)

				specFile := filepath.Join(iterDir, "spec.json")
				specJSON, err := json.MarshalIndent(result.ProblemSpec, "", "  ")
				if err != nil {
					return fmt.Errorf("marshal spec: %w", err)
				}
				if err := os.WriteFile(specFile, specJSON, 0644); err != nil {
					return fmt.Errorf("write spec: %w", err)
				}

				fmt.Fprintf(os.Stderr, "  Extracted %d coordinates\n", len(result.Coordinates))

				// Step 2: Python solve
				trajFile := filepath.Join(iterDir, "trajectory.json")
				solveArgs := []string{solverPath, "solve", specFile, "--output", trajFile}
				solveCmd := exec.CommandContext(cmd.Context(), "python3", solveArgs...)
				solveCmd.Stderr = os.Stderr
				if err := solveCmd.Run(); err != nil {
					return fmt.Errorf("solve iteration %d: %w", iter, err)
				}

				// Step 2b: Synthesize test results from trajectory
				resultsFile := filepath.Join(iterDir, "results.json")
				if err := synthesizeTestResults(trajFile, resultsFile); err != nil {
					fmt.Fprintf(os.Stderr, "  synthesize results failed (non-fatal): %v\n", err)
					continue
				}

				// Step 3: Python feedback
				fbFile := filepath.Join(iterDir, "feedback.json")
				fbArgs := []string{solverPath, "feedback", specFile, "--results", resultsFile, "--output", fbFile}
				fbCmd := exec.CommandContext(cmd.Context(), "python3", fbArgs...)
				var fbOut bytes.Buffer
				fbCmd.Stdout = &fbOut
				fbCmd.Stderr = os.Stderr
				if err := fbCmd.Run(); err != nil {
					fmt.Fprintf(os.Stderr, "  feedback iteration %d failed (non-fatal): %v\n", iter, err)
					continue
				}

				// Parse feedback
				var fbReport map[string]any
				if err := json.Unmarshal(fbOut.Bytes(), &fbReport); err != nil {
					fmt.Fprintf(os.Stderr, "  feedback parse failed (non-fatal): %v\n", err)
					continue
				}

				// Write feedback file
				fbJSON, _ := json.MarshalIndent(fbReport, "", "  ")
				_ = os.WriteFile(fbFile, fbJSON, 0644)

				if ms, ok := fbReport["max_sigma"]; ok {
					fmt.Fprintf(os.Stderr, "  max_sigma: %v\n", ms)
				}

				// Step 4: Check convergence
				numCoords := len(result.Coordinates)
				if planner.CheckConvergence(state, fbReport, rc, numCoords) {
					fmt.Fprintf(os.Stderr, "\nConverged at iteration %d: %s\n", iter, state.Reason)

					// Write final summary
					summaryFile := filepath.Join(outputDir, "summary.json")
					summary := map[string]any{
						"converged":  true,
						"iterations": iter + 1,
						"reason":     state.Reason,
						"final_spec": specFile,
						"final_traj": trajFile,
					}
					summaryJSON, _ := json.MarshalIndent(summary, "", "  ")
					_ = os.WriteFile(summaryFile, summaryJSON, 0644)

					fmt.Fprintf(os.Stderr, "Final outputs in %s\n", iterDir)
					return nil
				}

				// Step 5: Suggest rank adjustment for next iteration
				if result.RankAnalysis != nil {
					dims := [3]int{0, 0, 0}
					if result.Tensor != nil {
						dims = [3]int{result.Tensor.DimS, result.Tensor.DimA, result.Tensor.DimO}
					}
					newRanks := planner.SuggestRankAdjustment(
						result.RankAnalysis.Ranks,
						result.RankAnalysis.Spectra,
						rc.RankStepSize,
						dims,
					)
					fmt.Fprintf(os.Stderr, "  Rank adjustment: %v → %v\n", result.RankAnalysis.Ranks, newRanks)
					state.PrevRanks = newRanks
				}
			}

			fmt.Fprintf(os.Stderr, "\nDid not converge after %d iterations\n", rc.MaxIterations)
			return nil
		},
	}

	cmd.Flags().StringVar(&inputFile, "input", "", "Input use case text file")
	cmd.Flags().StringVar(&inlineText, "text", "", "Inline use case text")
	cmd.Flags().StringVar(&codebase, "codebase", "", "Path to codebase for context")
	cmd.Flags().StringVar(&language, "language", "", "Programming language hint")
	cmd.Flags().StringVar(&outputDir, "output-dir", "", "Output directory for iterations (default: regress_output)")
	cmd.Flags().IntVar(&maxIterations, "max-iterations", 10, "Maximum regression iterations")
	cmd.Flags().StringVar(&solverDir, "solver-dir", "", "Path to Lagrangian solver directory")
	return cmd
}

// ---- Test result synthesis ----

// synthesizeTestResults reads a trajectory JSON and creates a test results JSON
// suitable for the Python feedback command. Each coordinate's final trajectory
// value becomes an observation; coordinates reaching >= 80% of their target are
// marked as passed.
func synthesizeTestResults(trajFile, resultsFile string) error {
	data, err := os.ReadFile(trajFile)
	if err != nil {
		return fmt.Errorf("read trajectory: %w", err)
	}

	var traj trajectoryOutput
	if err := json.Unmarshal(data, &traj); err != nil {
		return fmt.Errorf("decode trajectory: %w", err)
	}

	var results []map[string]any
	for _, coord := range traj.Coordinates {
		// Use the last value in the trajectory as the observation
		observation := 0.0
		if len(coord.Values) > 0 {
			observation = coord.Values[len(coord.Values)-1]
		}

		// Consider "passed" if observation reaches >= 80% of target (assume target ≈ 0.9)
		passed := observation >= 0.72 // 0.9 * 0.8
		noise := 0.05
		if !passed {
			noise = 0.20
		}

		results = append(results, map[string]any{
			"coordinate":  coord.Name,
			"passed":      passed,
			"observation": observation,
			"noise":       noise,
		})
	}

	out, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal results: %w", err)
	}
	return os.WriteFile(resultsFile, out, 0644)
}

// ---- Solver lookup ----

func findSolverCLI(override string) string {
	if override != "" {
		p := filepath.Join(override, "cli.py")
		if _, err := os.Stat(p); err == nil {
			return p
		}
		return ""
	}

	// Search common locations
	candidates := []string{
		"experiments/lagrangian-planner/cli.py",
		"../experiments/lagrangian-planner/cli.py",
		filepath.Join(os.Getenv("HOME"), "Desktop/optionsTrading/experiments/lagrangian-planner/cli.py"),
		filepath.Join(os.Getenv("HOME"), "Desktop/haiphen-aboutme/haiphen-cli/experiments/lagrangian-planner/cli.py"),
	}

	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// ---- Trajectory parsing + report generation ----

type trajectoryOutput struct {
	Name        string            `json:"name"`
	Action      float64           `json:"action"`
	Converged   bool              `json:"converged"`
	Iterations  int               `json:"iterations"`
	Coordinates []trajectoryCoord `json:"coordinates"`
	Phases      []trajectoryPhase `json:"phases"`
}

type trajectoryCoord struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
}

type trajectoryPhase struct {
	Phase       int       `json:"phase"`
	Time        []float64 `json:"time"`
	ActiveCoords []struct {
		Name  string  `json:"name"`
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Delta float64 `json:"delta"`
	} `json:"active_coords"`
	Forces map[string]float64 `json:"forces"`
}

func generateReport(traj trajectoryOutput) string {
	var buf bytes.Buffer

	fmt.Fprintf(&buf, "# Development Requirements: %s\n\n", traj.Name)

	if traj.Converged {
		fmt.Fprintf(&buf, "**Status**: Solver converged (action=%.4f, %d iterations)\n\n", traj.Action, traj.Iterations)
	} else {
		fmt.Fprintf(&buf, "**Status**: Solver did NOT converge — review trajectory carefully\n\n")
	}

	fmt.Fprintf(&buf, "---\n\n")

	for _, phase := range traj.Phases {
		fmt.Fprintf(&buf, "## Phase %d", phase.Phase)
		if len(phase.Time) == 2 {
			fmt.Fprintf(&buf, " (t=%.2f → %.2f)", phase.Time[0], phase.Time[1])
		}
		fmt.Fprintf(&buf, "\n\n")

		// Focus: top 3 coordinates by delta
		if len(phase.ActiveCoords) > 0 {
			var focus []string
			for i, a := range phase.ActiveCoords {
				if i >= 3 {
					break
				}
				focus = append(focus, a.Name)
			}
			fmt.Fprintf(&buf, "**Focus**: %s\n\n", strings.Join(focus, ", "))

			fmt.Fprintf(&buf, "| Coordinate | From | To | Delta | Force |\n")
			fmt.Fprintf(&buf, "|------------|------|----|-------|-------|\n")
			for _, a := range phase.ActiveCoords {
				force := phase.Forces[a.Name]
				fmt.Fprintf(&buf, "| %s | %.0f%% | %.0f%% | +%.0f%% | %.1f |\n",
					a.Name, a.Start*100, a.End*100, a.Delta*100, force)
			}
			fmt.Fprintf(&buf, "\n")
		}

		fmt.Fprintf(&buf, "### Work Items\n\n")
		for _, a := range phase.ActiveCoords {
			if a.Delta > 0.05 {
				fmt.Fprintf(&buf, "- [ ] Advance **%s** from %.0f%% to %.0f%%\n",
					a.Name, a.Start*100, a.End*100)
			}
		}
		fmt.Fprintf(&buf, "\n---\n\n")
	}

	return buf.String()
}
