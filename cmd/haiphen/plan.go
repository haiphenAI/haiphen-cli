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
		cmdPlanRequirements(cfg, st),
		cmdPlanInterview(cfg, st),
		cmdPlanFeedback(cfg, st),
		cmdPlanRegress(cfg, st),
		cmdPlanAudit(cfg, st),
	)
	return cmd
}

// ---- plan extract ----

func cmdPlanExtract(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		inputFile        string
		inlineText       string
		outputFile       string
		asJSON           bool
		problemName      string
		discoveryMode    string
		format           string // "text" (default) or "mission"
		lens             string // "tech" (default) or "finance"
		noEnrichment     bool
		noStructured     bool
		noBasisDiscovery bool
		noSpread         bool
		congruenceLoop   int
		qualityMetrics   bool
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

			// Opt-out flags: enrichment and basis discovery are ON by default
			if noEnrichment {
				planCfg.Enrichment.Enabled = false
			}
			if noStructured {
				planCfg.StructuredExtraction.Enabled = false
			}
			if noBasisDiscovery {
				planCfg.BasisDiscovery.Enabled = false
			}
			if noSpread {
				planCfg.TensorSpread.Enabled = false
			}

			var result *planner.PlanResult

			switch format {
			case "mission":
				// Mission.js structured ingestion
				if inputFile == "" {
					return fmt.Errorf("--format mission requires --input <path/to/mission.js>")
				}
				services, err := planner.ParseMissionFile(inputFile)
				if err != nil {
					return fmt.Errorf("parse mission file: %w", err)
				}
				if lens != "tech" && lens != "finance" {
					return fmt.Errorf("invalid --lens %q: must be tech or finance", lens)
				}

				if congruenceLoop > 0 {
					// Congruence correction loop
					cc := planner.DefaultCongruenceConfig()
					cc.MaxIterations = congruenceLoop
					schema := planner.DefaultAggregationSchema()
					if lens == "finance" {
						schema = planner.FinanceAggregationSchema()
					}
					_, report, correctedCfg, cErr := planner.RunCongruenceLoop(services, lens, planCfg, schema, cc)
					if cErr != nil {
						return fmt.Errorf("congruence loop: %w", cErr)
					}
					// Use corrected config for final pipeline run
					planCfg = correctedCfg

					// Write congruence report sidecar
					if outputFile != "" {
						congFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_congruence.json"
						if congData, jErr := json.MarshalIndent(report, "", "  "); jErr == nil {
							if wErr := os.WriteFile(congFile, congData, 0644); wErr == nil {
								fmt.Fprintf(os.Stderr, "Congruence report written to %s\n", congFile)
							}
						}
					}

					fmt.Fprintf(os.Stderr, "\nCongruence loop: %d iterations, overall=%.4f, converged=%v\n",
						report.Iteration+1, report.Overall, report.Converged)
					for _, m := range report.Metrics {
						fmt.Fprintf(os.Stderr, "  %-25s score=%.4f target=%.4f gap=%.4f\n",
							m.Name, m.Score, m.Target, m.Gap)
					}
				}

				result = planner.RunMissionPipeline(services, lens, planCfg)

			case "manifest":
				// Universal problem manifest ingestion
				if inputFile == "" {
					return fmt.Errorf("--format manifest requires --input <path/to/manifest.json>")
				}
				manifest, err := planner.ParseManifestFile(inputFile)
				if err != nil {
					return fmt.Errorf("parse manifest: %w", err)
				}
				// Apply CLI config overrides to manifest
				if manifest.Config == nil {
					manifest.Config = &planCfg
				}
				if problemName != "" {
					manifest.Name = problemName
				}
				var mErr error
				result, mErr = planner.RunManifestPipeline(manifest)
				if mErr != nil {
					return fmt.Errorf("manifest pipeline: %w", mErr)
				}

			default:
				// Text-based extraction (default)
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
				default:
					return fmt.Errorf("provide --input <file> or --text <string>")
				}

				if strings.TrimSpace(text) == "" {
					return fmt.Errorf("input text is empty")
				}

				result = planner.RunPipeline(text, planCfg)
			}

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

			// Write feature registry sidecar if available
			if outputFile != "" && result.CoordinateFeatures != nil {
				featuresFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_features.json"
				if featData, fErr := json.MarshalIndent(coordinateFeaturesToJSON(result.CoordinateFeatures), "", "  "); fErr == nil {
					if wErr := os.WriteFile(featuresFile, featData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Feature registry written to %s\n", featuresFile)
					}
				}
			}

			// Write use case metadata sidecar if available
			if outputFile != "" && result.UseCaseMetadata != nil && len(result.UseCaseMetadata) > 0 {
				metaFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_metadata.json"
				if metaData, mErr := json.MarshalIndent(result.UseCaseMetadata, "", "  "); mErr == nil {
					if wErr := os.WriteFile(metaFile, metaData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Use case metadata written to %s\n", metaFile)
					}
				}
			}

			// Write graph metrics sidecar if available
			if outputFile != "" && result.FeatureGraphs != nil && len(result.FeatureGraphs) > 0 {
				graphFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_graph.json"
				graphData := featureGraphsToJSON(result.FeatureGraphs)
				if gData, gErr := json.MarshalIndent(graphData, "", "  "); gErr == nil {
					if wErr := os.WriteFile(graphFile, gData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Graph metrics written to %s\n", graphFile)
					}
				}
			}

			// Write basis discovery sidecar if available
			if outputFile != "" && result.DiscoveredBasis != nil {
				basisFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_basis.json"
				if basisData, bErr := json.MarshalIndent(result.DiscoveredBasis, "", "  "); bErr == nil {
					if wErr := os.WriteFile(basisFile, basisData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Basis discovery written to %s (%d verb clusters, %d object clusters)\n",
							basisFile, len(result.DiscoveredBasis.VerbClusters), len(result.DiscoveredBasis.ObjectClusters))
					}
				}
			}

			// Write trajectory sidecar if available
			if outputFile != "" && result.Trajectory != nil {
				trajFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_trajectory.json"
				td := planner.TrajectoryResultToData(result.Trajectory, result.Coordinates)
				if trajData, tErr := json.MarshalIndent(td, "", "  "); tErr == nil {
					if wErr := os.WriteFile(trajFile, trajData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Trajectory written to %s (converged=%v, action=%.4f)\n",
							trajFile, result.Trajectory.Converged, result.Trajectory.ClassicalAction)
					}
				}
			}

			// Write quality metrics sidecar if requested
			if outputFile != "" && qualityMetrics && result.Tensor != nil {
				var spectra *planner.SpectrumResult
				if result.RankAnalysis != nil && result.RankAnalysis.Spectra != nil {
					spectra = &planner.SpectrumResult{SingularValues: result.RankAnalysis.Spectra}
				}
				var tucker *planner.TuckerResult
				// Try to get Tucker result for reconstruction
				if result.Tensor != nil && result.RankAnalysis != nil {
					tucker, _ = result.Tensor.DecomposeWithRanks(result.RankAnalysis.Ranks)
				}

				var verbEmb planner.VerbEmbedding = planner.NewPrecomputedVerbEmbeddings()
				var objSim planner.ObjectSimilarity = planner.NewNgramObjectSimilarity(3, nil)

				qr := planner.ComputeQualityMetrics(result.Tensor, tucker, result.Triples, result.DiscoveredBasis, verbEmb, objSim, spectra)
				result.QualityReport = qr

				qualFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_quality.json"
				if qData, qErr := json.MarshalIndent(qr, "", "  "); qErr == nil {
					if wErr := os.WriteFile(qualFile, qData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Quality metrics written to %s\n", qualFile)
						fmt.Fprintf(os.Stderr, "  Reconstruction error: %.4f\n", qr.ReconstructionError)
						fmt.Fprintf(os.Stderr, "  Triple diversity:     %.4f\n", qr.TripleDiversity)
						fmt.Fprintf(os.Stderr, "  Effective rank:       %.4f\n", qr.EffectiveRank)
						fmt.Fprintf(os.Stderr, "  Tensor density:       %.4f\n", qr.TensorDensity)
					}
				}
			}

			// Write requirements doc + feedback sidecars if features are available
			if outputFile != "" && result.CoordinateFeatures != nil {
				reqFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_requirements.json"
				schema := planner.DefaultAggregationSchema()
				if lens == "finance" {
					schema = planner.FinanceAggregationSchema()
				}
				reqDoc := planner.BuildRequirementsDoc(result, schema)
				if reqData, rErr := json.MarshalIndent(reqDoc, "", "  "); rErr == nil {
					if wErr := os.WriteFile(reqFile, reqData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Requirements doc written to %s\n", reqFile)
					}
				}

				// Write feedback sidecar
				fb := planner.BuildFeedbackReport(reqDoc, result.UseCaseMetadata)
				feedbackFile := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_feedback.json"
				if fbData, fbErr := json.MarshalIndent(fb, "", "  "); fbErr == nil {
					if wErr := os.WriteFile(feedbackFile, fbData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Feedback: %d/%d items need enrichment (fidelity %.0f%%)\n",
							fb.IncompleteItems, fb.TotalItems, fb.OverallFidelity*100)
					}
				}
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

	cmd.Flags().StringVar(&inputFile, "input", "", "Input file: text, mission.js (--format mission), or manifest.json (--format manifest)")
	cmd.Flags().StringVar(&inlineText, "text", "", "Inline use case text")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output ProblemSpec JSON file")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print ProblemSpec JSON to stdout")
	cmd.Flags().StringVar(&problemName, "name", "", "Problem name (default: input filename)")
	cmd.Flags().StringVar(&discoveryMode, "discovery-mode", "auto", "Coordinate discovery mode: service, tucker, auto")
	cmd.Flags().StringVar(&format, "format", "text", "Input format: text, mission, or manifest")
	cmd.Flags().StringVar(&lens, "lens", "tech", "Lens for mission format: tech or finance")
	cmd.Flags().BoolVar(&noEnrichment, "no-enrichment", false, "Disable TF-IDF + embedding enrichment pipeline (enabled by default)")
	cmd.Flags().BoolVar(&noStructured, "no-structured", false, "Disable structured use-case-first extraction (enabled by default)")
	cmd.Flags().BoolVar(&noBasisDiscovery, "no-basis-discovery", false, "Disable data-driven verb/object basis discovery (enabled by default)")
	cmd.Flags().BoolVar(&noSpread, "no-spread", false, "Disable tensor confidence spreading (enabled by default)")
	cmd.Flags().IntVar(&congruenceLoop, "congruence-loop", 0, "Run congruence correction loop for N iterations (0=disabled)")
	cmd.Flags().BoolVar(&qualityMetrics, "quality-metrics", false, "Compute and write quality metrics sidecar (_quality.json)")
	return cmd
}

// ---- plan solve ----

func cmdPlanSolve(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		specFile   string
		outputFile string
	)

	cmd := &cobra.Command{
		Use:   "solve",
		Short: "Solve a ProblemSpec → trajectory via Go-native BVP solver",
		Long: `Solves the dissipative equations of motion (m q̈ + b q̇ = -∂V/∂q)
using Newton's method on the discretized BVP. No Python dependency required.

Reads a ProblemSpec JSON file and outputs the phased trajectory.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if specFile == "" {
				return fmt.Errorf("provide --spec <file>")
			}

			data, err := os.ReadFile(specFile)
			if err != nil {
				return fmt.Errorf("read spec: %w", err)
			}

			// Parse spec to extract coordinates, dependencies, and solver config
			var spec struct {
				Coordinates  []planner.CoordinateSpec `json:"coordinates"`
				Dependencies []planner.DependencySpec `json:"dependencies"`
				Couplings    []planner.CouplingSpec   `json:"couplings"`
				SolverConfig struct {
					NumSteps         int     `json:"num_steps"`
					NumPhases        int     `json:"num_phases"`
					T                float64 `json:"T"`
					GoalStrength     float64 `json:"goal_strength"`
					WallStrength     float64 `json:"wall_strength"`
					BarrierSharpness float64 `json:"barrier_sharpness"`
				} `json:"solver_config"`
			}
			if err := json.Unmarshal(data, &spec); err != nil {
				return fmt.Errorf("decode spec: %w", err)
			}

			solverCfg := planner.SolverConfig{
				NumSteps:         spec.SolverConfig.NumSteps,
				NumPhases:        spec.SolverConfig.NumPhases,
				T:                spec.SolverConfig.T,
				GoalStrength:     spec.SolverConfig.GoalStrength,
				WallStrength:     spec.SolverConfig.WallStrength,
				BarrierSharpness: spec.SolverConfig.BarrierSharpness,
				MaxNewtonIter:    100,
				NewtonTol:        1e-8,
			}

			result := planner.SolveTrajectory(spec.Coordinates, spec.Dependencies, spec.Couplings, solverCfg)

			// Convert to TrajectoryData for backward-compatible output
			td := planner.TrajectoryResultToData(result, spec.Coordinates)

			out, err := json.MarshalIndent(td, "", "  ")
			if err != nil {
				return fmt.Errorf("marshal trajectory: %w", err)
			}

			if outputFile != "" {
				if err := os.WriteFile(outputFile, out, 0644); err != nil {
					return fmt.Errorf("write output: %w", err)
				}
				fmt.Fprintf(os.Stderr, "Trajectory written to %s (converged=%v, iters=%d, action=%.4f)\n",
					outputFile, result.Converged, result.Iterations, result.ClassicalAction)
			} else {
				fmt.Println(string(out))
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&specFile, "spec", "", "ProblemSpec JSON file (required)")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output trajectory JSON file")
	return cmd
}

// ---- plan report ----

func cmdPlanReport(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		trajectoryFile string
		specFile       string
		outputFile     string
	)

	cmd := &cobra.Command{
		Use:   "report",
		Short: "Convert trajectory → phased development requirements",
		Long: `Reads a trajectory JSON from the solver and a ProblemSpec JSON,
then generates agent-executable development requirements with concrete tasks
derived from the original use-case triples.`,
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

			// Load spec for coordinate context (source triples, deps, couplings)
			var spec specContext
			if specFile != "" {
				specData, err := os.ReadFile(specFile)
				if err != nil {
					return fmt.Errorf("read spec: %w", err)
				}
				if err := json.Unmarshal(specData, &spec); err != nil {
					return fmt.Errorf("decode spec: %w", err)
				}
			}

			// Load feature registry sidecar if present
			var coordFeatures map[string]*planner.CoordinateFeatures
			if specFile != "" {
				featuresFile := strings.TrimSuffix(specFile, filepath.Ext(specFile)) + "_features.json"
				if featData, fErr := os.ReadFile(featuresFile); fErr == nil {
					coordFeatures = coordinateFeaturesFromJSON(featData)
					if coordFeatures != nil {
						fmt.Fprintf(os.Stderr, "Loaded feature registry from %s\n", featuresFile)
					}
				}
			}

			// Load graph sidecar if present — rebuild feature graphs from coordFeatures
			var featureGraphs map[string]*planner.FeatureGraph
			if specFile != "" && coordFeatures != nil {
				graphFile := strings.TrimSuffix(specFile, filepath.Ext(specFile)) + "_graph.json"
				if _, gErr := os.ReadFile(graphFile); gErr == nil {
					// Graph sidecar exists — rebuild graphs from coordFeatures
					featureGraphs = make(map[string]*planner.FeatureGraph)
					for name, cf := range coordFeatures {
						if len(cf.Scored) > 0 {
							featureGraphs[name] = planner.BuildFeatureGraph(cf)
						}
					}
					fmt.Fprintf(os.Stderr, "Rebuilt feature graphs from %s\n", graphFile)
				}
			}

			report := generateReport(traj, spec, coordFeatures, featureGraphs)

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
	cmd.Flags().StringVar(&specFile, "spec", "", "ProblemSpec JSON (adds source triples, deps, couplings)")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output requirements markdown file")
	return cmd
}

// ---- plan requirements ----

func cmdPlanRequirements(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		specFile       string
		trajectoryFile string
		outputFile     string
		schemaName     string
		schemaOnly     bool
		formatFlag     string
		splitDir       string
		delegation     bool
	)

	cmd := &cobra.Command{
		Use:   "requirements",
		Short: "Generate structured requirements doc with full provenance",
		Long: `Reads a ProblemSpec JSON (with optional trajectory and feature/graph sidecars)
and produces a structured RequirementsDoc JSON with:

  - Aggregation levels (effective field theory): triple → tensor → coordinate → graph → tool → requirement
  - Full provenance chain: every requirement traces back to specific triples and Tucker weights
  - Tool specifications: features mapped to executable tool schemas (CLI, API, webhook, deploy)
  - Tunable schemas: --schema default|finance|minimal adjusts pruning thresholds per use case
  - Phase integration: when --trajectory is provided, maps solver phases to requirement items

The output schema is designed for downstream consumption by agent SDKs and CI/CD pipelines.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			// Delegation implies split; default schema to delegation when not explicit
			if delegation {
				if splitDir == "" {
					splitDir = "delegation_output"
				}
				if !cmd.Flags().Changed("schema") {
					schemaName = "delegation"
				}
			}

			schema := planner.LookupSchema(schemaName)

			// Schema-only mode: just output the schema definition
			if schemaOnly {
				levels := planner.SchemaLevels(schema)
				out := map[string]any{
					"schema": schema,
					"levels": levels,
				}
				data, err := json.MarshalIndent(out, "", "  ")
				if err != nil {
					return fmt.Errorf("marshal schema: %w", err)
				}
				fmt.Println(string(data))
				return nil
			}

			if specFile == "" {
				return fmt.Errorf("provide --spec <file> (or use --schema-only to inspect the schema)")
			}

			// Load spec
			specData, err := os.ReadFile(specFile)
			if err != nil {
				return fmt.Errorf("read spec: %w", err)
			}

			// Build a minimal PlanResult from the spec + sidecars
			result, err := loadPlanResultFromSpec(specFile, specData)
			if err != nil {
				return fmt.Errorf("load plan result: %w", err)
			}

			// Build requirements doc
			doc := planner.BuildRequirementsDoc(result, schema)

			// Inject trajectory if provided
			if trajectoryFile != "" {
				trajData, tErr := os.ReadFile(trajectoryFile)
				if tErr != nil {
					return fmt.Errorf("read trajectory: %w", tErr)
				}
				var traj planner.TrajectoryData
				if tErr := json.Unmarshal(trajData, &traj); tErr != nil {
					return fmt.Errorf("decode trajectory: %w", tErr)
				}
				planner.InjectTrajectory(doc, traj)
				doc.Metadata.TotalAction = traj.Action
			}

			// Determine output format
			isMD := formatFlag == "md" || splitDir != ""

			// Split mode: write full output folder
			if splitDir != "" {
				if err := os.MkdirAll(splitDir, 0755); err != nil {
					return fmt.Errorf("create split dir: %w", err)
				}

				// Write requirements.md (master)
				masterMD := planner.FormatRequirementsMarkdown(doc)
				reqPath := filepath.Join(splitDir, "requirements.md")
				if err := os.WriteFile(reqPath, []byte(masterMD), 0644); err != nil {
					return fmt.Errorf("write requirements.md: %w", err)
				}
				fmt.Fprintf(os.Stderr, "Written: %s\n", reqPath)

				// Write architecture.md (Mermaid diagrams + feature inventory)
				archMD := planner.FormatArchitectureMarkdown(doc, result.FeatureGraphs)
				archPath := filepath.Join(splitDir, "architecture.md")
				if err := os.WriteFile(archPath, []byte(archMD), 0644); err != nil {
					return fmt.Errorf("write architecture.md: %w", err)
				}
				fmt.Fprintf(os.Stderr, "Written: %s\n", archPath)

				// Write per-coordinate workstream files (or delegation briefs)
				for i, cr := range doc.Coordinates {
					var coordMD string
					if delegation {
						coordMD = planner.FormatDelegationBrief(doc, i, doc.Couplings)
					} else {
						coordMD = planner.FormatCoordinateMarkdown(doc, i)
					}
					coordPath := filepath.Join(splitDir, cr.Name+".md")
					if err := os.WriteFile(coordPath, []byte(coordMD), 0644); err != nil {
						return fmt.Errorf("write %s: %w", coordPath, err)
					}
					fmt.Fprintf(os.Stderr, "Written: %s\n", coordPath)
				}

				// Write JSON sidecars into the folder
				if docJSON, jErr := json.MarshalIndent(doc, "", "  "); jErr == nil {
					jsonPath := filepath.Join(splitDir, "requirements.json")
					if wErr := os.WriteFile(jsonPath, docJSON, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Written: %s\n", jsonPath)
					}
				}

				// Copy features sidecar if available
				if result.CoordinateFeatures != nil {
					featData, fErr := json.MarshalIndent(coordinateFeaturesToJSON(result.CoordinateFeatures), "", "  ")
					if fErr == nil {
						featPath := filepath.Join(splitDir, "features.json")
						if wErr := os.WriteFile(featPath, featData, 0644); wErr == nil {
							fmt.Fprintf(os.Stderr, "Written: %s\n", featPath)
						}
					}
				}

				// Copy graph sidecar if available
				if result.FeatureGraphs != nil && len(result.FeatureGraphs) > 0 {
					graphData := featureGraphsToJSON(result.FeatureGraphs)
					if gData, gErr := json.MarshalIndent(graphData, "", "  "); gErr == nil {
						graphPath := filepath.Join(splitDir, "graph.json")
						if wErr := os.WriteFile(graphPath, gData, 0644); wErr == nil {
							fmt.Fprintf(os.Stderr, "Written: %s\n", graphPath)
						}
					}
				}

				// Write feedback sidecar
				fb := planner.BuildFeedbackReport(doc, result.UseCaseMetadata)
				if fbData, fbErr := json.MarshalIndent(fb, "", "  "); fbErr == nil {
					fbPath := filepath.Join(splitDir, "feedback.json")
					if wErr := os.WriteFile(fbPath, fbData, 0644); wErr == nil {
						fmt.Fprintf(os.Stderr, "Written: %s\n", fbPath)
						fmt.Fprintf(os.Stderr, "Feedback: %d/%d items need enrichment (fidelity %.0f%%)\n",
							fb.IncompleteItems, fb.TotalItems, fb.OverallFidelity*100)
					}
				}

				fmt.Fprintf(os.Stderr, "\nSplit %d workstreams + architecture + sidecars to %s\n", len(doc.Coordinates), splitDir)
			} else if isMD {
				// Single markdown output
				mdOutput := planner.FormatRequirementsMarkdown(doc)
				if outputFile != "" {
					if err := os.WriteFile(outputFile, []byte(mdOutput), 0644); err != nil {
						return fmt.Errorf("write output: %w", err)
					}
					fmt.Fprintf(os.Stderr, "Requirements markdown written to %s\n", outputFile)

					// Also write architecture.md alongside
					archMD := planner.FormatArchitectureMarkdown(doc, result.FeatureGraphs)
					archPath := strings.TrimSuffix(outputFile, filepath.Ext(outputFile)) + "_architecture.md"
					if err := os.WriteFile(archPath, []byte(archMD), 0644); err == nil {
						fmt.Fprintf(os.Stderr, "Architecture written to %s\n", archPath)
					}
				} else {
					fmt.Print(mdOutput)
				}
			} else {
				// JSON output (default)
				docJSON, err := json.MarshalIndent(doc, "", "  ")
				if err != nil {
					return fmt.Errorf("marshal requirements: %w", err)
				}

				if outputFile != "" {
					if err := os.WriteFile(outputFile, docJSON, 0644); err != nil {
						return fmt.Errorf("write output: %w", err)
					}
					fmt.Fprintf(os.Stderr, "Requirements doc written to %s\n", outputFile)
				} else {
					fmt.Println(string(docJSON))
				}
			}

			// Print summary
			complete, gaps := planner.VerifyProvenance(doc)
			fmt.Fprintf(os.Stderr, "\nSchema: %s (v%s)\n", schema.Name, schema.Version)
			fmt.Fprintf(os.Stderr, "Coordinates: %d\n", len(doc.Coordinates))
			fmt.Fprintf(os.Stderr, "Requirements: %d\n", doc.Provenance.RequirementCount)
			fmt.Fprintf(os.Stderr, "Tools: %d\n", doc.Provenance.ToolCount)
			fmt.Fprintf(os.Stderr, "Provenance: %d complete, %d with gaps\n", complete, gaps)
			fmt.Fprintf(os.Stderr, "Signal fidelity: %.1f%%\n", doc.Provenance.SignalFidelity*100)
			if len(doc.Phases) > 0 {
				fmt.Fprintf(os.Stderr, "Phases: %d (action=%.4f)\n", len(doc.Phases), doc.Metadata.TotalAction)
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&specFile, "spec", "", "ProblemSpec JSON file")
	cmd.Flags().StringVar(&trajectoryFile, "trajectory", "", "Trajectory JSON file (adds phase data)")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output requirements file (JSON or markdown)")
	cmd.Flags().StringVar(&schemaName, "schema", "default", "Aggregation schema: default, finance, minimal")
	cmd.Flags().BoolVar(&schemaOnly, "schema-only", false, "Output schema definition and exit")
	cmd.Flags().StringVar(&formatFlag, "format", "json", "Output format: json or md")
	cmd.Flags().StringVar(&splitDir, "split", "", "Write per-coordinate .md files to directory (implies --format md)")
	cmd.Flags().BoolVar(&delegation, "delegation", false, "Write delegation briefs instead of workstream files (implies --split)")
	return cmd
}

// loadPlanResultFromSpec reconstructs a PlanResult from a spec JSON file
// and its associated sidecars (_features.json, _graph.json).
func loadPlanResultFromSpec(specFile string, specData []byte) (*planner.PlanResult, error) {
	// Parse spec JSON
	var spec struct {
		Name        string `json:"name"`
		Coordinates []struct {
			Name    string   `json:"name"`
			Mass    float64  `json:"mass"`
			Damping float64  `json:"damping"`
			Input   string   `json:"input"`
			Output  string   `json:"output"`
			Tags    []string `json:"tags"`
		} `json:"coordinates"`
		CoordinateContext []struct {
			Name          string `json:"name"`
			LatentIndex   int    `json:"latent_index"`
			SourceTriples []struct {
				Service      string  `json:"service"`
				Action       string  `json:"action"`
				Input        string  `json:"input"`
				Output       string  `json:"output"`
				Weight       float64 `json:"weight"`
				UseCaseTitle string  `json:"usecase_title"`
			} `json:"source_triples"`
		} `json:"coordinate_context"`
		Couplings []struct {
			Type          string   `json:"type"`
			Strength      float64  `json:"strength"`
			Description   string   `json:"description"`
			Coordinates   []string `json:"coordinates"`
			SharedObjects []string `json:"shared_objects"`
			Blocked       string   `json:"blocked"`
			Blocker       string   `json:"blocker"`
		} `json:"couplings"`
	}
	if err := json.Unmarshal(specData, &spec); err != nil {
		return nil, err
	}

	// Build result
	result := &planner.PlanResult{
		ProblemSpec: map[string]any{"name": spec.Name},
	}

	// Reconstruct couplings
	for _, c := range spec.Couplings {
		result.Couplings = append(result.Couplings, planner.CouplingSpec{
			Type:          c.Type,
			Strength:      c.Strength,
			Description:   c.Description,
			Coordinates:   c.Coordinates,
			SharedObjects: c.SharedObjects,
			Blocked:       c.Blocked,
			Blocker:       c.Blocker,
		})
	}

	for _, c := range spec.Coordinates {
		result.Coordinates = append(result.Coordinates, planner.CoordinateSpec{
			Name:    c.Name,
			Mass:    c.Mass,
			Damping: c.Damping,
			Input:   c.Input,
			Output:  c.Output,
			Tags:    c.Tags,
		})
	}

	// Reconstruct DiscoveredCoordinates from coordinate_context
	for _, ctx := range spec.CoordinateContext {
		dc := planner.DiscoveredCoordinate{
			LatentIndex: ctx.LatentIndex,
		}
		// Find matching coord spec
		for _, c := range result.Coordinates {
			if c.Name == ctx.Name {
				dc.CoordinateSpec = c
				break
			}
		}
		for _, st := range ctx.SourceTriples {
			dc.SourceTriples = append(dc.SourceTriples, planner.SourceTriple{
				Service:      st.Service,
				Action:       st.Action,
				Input:        st.Input,
				Output:       st.Output,
				Weight:       st.Weight,
				UseCaseTitle: st.UseCaseTitle,
			})
		}
		result.DiscoveredCoordinates = append(result.DiscoveredCoordinates, dc)
	}

	// Load feature registry sidecar
	basePath := strings.TrimSuffix(specFile, filepath.Ext(specFile))
	featuresFile := basePath + "_features.json"
	if featData, err := os.ReadFile(featuresFile); err == nil {
		coordFeatures := coordinateFeaturesFromJSON(featData)
		if coordFeatures != nil {
			result.CoordinateFeatures = coordFeatures
			fmt.Fprintf(os.Stderr, "Loaded features from %s\n", featuresFile)
		}
	}

	// Load use case metadata sidecar
	metaFile := basePath + "_metadata.json"
	if metaData, err := os.ReadFile(metaFile); err == nil {
		var ucMeta map[string]*planner.UseCaseMeta
		if jErr := json.Unmarshal(metaData, &ucMeta); jErr == nil && len(ucMeta) > 0 {
			result.UseCaseMetadata = ucMeta
			fmt.Fprintf(os.Stderr, "Loaded use case metadata from %s (%d entries)\n", metaFile, len(ucMeta))
		}
	}

	// Load graph sidecar — rebuild graphs from coordFeatures
	graphFile := basePath + "_graph.json"
	if _, err := os.ReadFile(graphFile); err == nil && result.CoordinateFeatures != nil {
		result.FeatureGraphs = make(map[string]*planner.FeatureGraph)
		for name, cf := range result.CoordinateFeatures {
			if len(cf.Scored) > 0 {
				result.FeatureGraphs[name] = planner.BuildFeatureGraph(cf)
			}
		}
		// Note: uses default config — congruence loop call sites provide tuned config
		fmt.Fprintf(os.Stderr, "Rebuilt graphs from %s\n", graphFile)
	}

	// Load trajectory sidecar
	trajFile := basePath + "_trajectory.json"
	if trajData, err := os.ReadFile(trajFile); err == nil {
		var td planner.TrajectoryData
		if jErr := json.Unmarshal(trajData, &td); jErr == nil {
			// Convert TrajectoryData back to TrajectoryResult for BuildRequirementsDoc
			tr := &planner.TrajectoryResult{
				ClassicalAction: td.ClassicalAction,
				EOMResidual:     td.EOMResidual,
				Converged:       td.Converged,
				Iterations:      td.Iterations,
				Phases:          td.Phases,
			}
			for _, tc := range td.Coordinates {
				tr.Q = append(tr.Q, tc.Values)
			}
			result.Trajectory = tr
			fmt.Fprintf(os.Stderr, "Loaded trajectory from %s (converged=%v, phases=%d)\n",
				trajFile, tr.Converged, len(tr.Phases))
		}
	}

	return result, nil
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
		inputFile        string
		inlineText       string
		codebase         string
		language         string
		outputDir        string
		maxIterations    int
		solverDir        string
		noEnrichment     bool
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
			if noEnrichment {
				planCfg.Enrichment.Enabled = false
			}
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

			// Shared feedback history — Python appends to this JSONL across iterations
			fbHistoryFile := filepath.Join(outputDir, "feedback_history.jsonl")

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
				if err := synthesizeTestResults(trajFile, specFile, resultsFile); err != nil {
					fmt.Fprintf(os.Stderr, "  synthesize results failed (non-fatal): %v\n", err)
					continue
				}

				// Step 3: Python feedback (appends JSONL to shared history file)
				fbArgs := []string{solverPath, "feedback", specFile, "--results", resultsFile, "--output", fbHistoryFile}
				fbCmd := exec.CommandContext(cmd.Context(), "python3", fbArgs...)
				fbCmd.Stdout = os.Stderr // human-readable output goes to stderr
				fbCmd.Stderr = os.Stderr
				if err := fbCmd.Run(); err != nil {
					fmt.Fprintf(os.Stderr, "  feedback iteration %d failed (non-fatal): %v\n", iter, err)
					continue
				}

				// Parse last line of feedback JSONL (most recent iteration)
				fbData, err := os.ReadFile(fbHistoryFile)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  feedback file read failed (non-fatal): %v\n", err)
					continue
				}
				// JSONL: take the last non-empty line
				fbLines := strings.Split(strings.TrimSpace(string(fbData)), "\n")
				lastLine := fbLines[len(fbLines)-1]

				var fbRaw map[string]any
				if err := json.Unmarshal([]byte(lastLine), &fbRaw); err != nil {
					fmt.Fprintf(os.Stderr, "  feedback parse failed (non-fatal): %v\n", err)
					continue
				}

				// Translate Python keys to what CheckConvergence expects:
				//   action_after → action
				//   sigma_after (array) → max_sigma (scalar max)
				fbReport := make(map[string]any)
				if v, ok := fbRaw["action_after"]; ok {
					fbReport["action"] = v
				}
				if arr, ok := fbRaw["sigma_after"].([]any); ok {
					maxSigma := 0.0
					for _, s := range arr {
						if sv, ok := s.(float64); ok && sv > maxSigma {
							maxSigma = sv
						}
					}
					fbReport["max_sigma"] = maxSigma
					fmt.Fprintf(os.Stderr, "  max_sigma: %.4f  (from %d coordinates)\n", maxSigma, len(arr))
				}
				fbReport["convergence_status"] = fbRaw["convergence_status"]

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

				// Step 5: Suggest rank adjustment and apply to next iteration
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
					if newRanks != result.RankAnalysis.Ranks {
						fmt.Fprintf(os.Stderr, "  Rank adjustment: %v → %v\n", result.RankAnalysis.Ranks, newRanks)
						planCfg.RankOverride = &newRanks
					} else {
						fmt.Fprintf(os.Stderr, "  Ranks stable: %v\n", newRanks)
					}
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
	cmd.Flags().BoolVar(&noEnrichment, "no-enrichment", false, "Disable TF-IDF + embedding enrichment pipeline (enabled by default)")
	return cmd
}

// ---- Test result synthesis ----

// synthesizeTestResults reads a trajectory JSON and spec JSON, and creates test
// results JSON for the Python feedback command. Each coordinate's final trajectory
// value becomes an observation; coordinates reaching >= 80% of their target are
// marked as passed.
func synthesizeTestResults(trajFile, specFile, resultsFile string) error {
	trajData, err := os.ReadFile(trajFile)
	if err != nil {
		return fmt.Errorf("read trajectory: %w", err)
	}

	// Parse trajectory — coordinates may lack names, so also read spec
	var traj struct {
		Coordinates []struct {
			Index  int       `json:"index"`
			Values []float64 `json:"values"`
		} `json:"coordinates"`
	}
	if err := json.Unmarshal(trajData, &traj); err != nil {
		return fmt.Errorf("decode trajectory: %w", err)
	}

	// Read coordinate names from spec (they're in order)
	specData, err := os.ReadFile(specFile)
	if err != nil {
		return fmt.Errorf("read spec: %w", err)
	}
	var spec struct {
		Coordinates []struct {
			Name  string  `json:"name"`
			Final float64 `json:"final"`
		} `json:"coordinates"`
	}
	if err := json.Unmarshal(specData, &spec); err != nil {
		return fmt.Errorf("decode spec: %w", err)
	}

	var results []map[string]any
	for i, coord := range traj.Coordinates {
		// Use the last value in the trajectory as the observation
		observation := 0.0
		if len(coord.Values) > 0 {
			observation = coord.Values[len(coord.Values)-1]
		}

		// Get name and target from spec
		name := fmt.Sprintf("coord_%d", i)
		target := 0.9
		if i < len(spec.Coordinates) {
			name = spec.Coordinates[i].Name
			if spec.Coordinates[i].Final > 0 {
				target = spec.Coordinates[i].Final
			}
		}

		// Consider "passed" if observation reaches >= 80% of target
		passed := observation >= target*0.8
		noise := 0.05
		if !passed {
			noise = 0.20
		}

		results = append(results, map[string]any{
			"coordinate":  name,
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
	Phase        int       `json:"phase"`
	Time         []float64 `json:"time"`
	ActiveCoords []struct {
		Name  string  `json:"name"`
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Delta float64 `json:"delta"`
	} `json:"active_coords"`
	Forces map[string]float64 `json:"forces"`
}

// specContext holds enriched data from the ProblemSpec for report generation.
type specContext struct {
	Name         string              `json:"name"`
	Dependencies []specDependency    `json:"dependencies"`
	Couplings    []specCoupling      `json:"couplings"`
	CoordContext []coordContext       `json:"coordinate_context"`
	Coordinates  []specCoordinate    `json:"coordinates"`
}

type specDependency struct {
	From      string  `json:"from"`
	To        string  `json:"to"`
	Hard      bool    `json:"hard"`
	Strength  float64 `json:"strength"`
	Rationale string  `json:"rationale"`
}

type specCoupling struct {
	Type        string   `json:"type"`
	Coordinates []string `json:"coordinates"`
	Strength    float64  `json:"strength"`
	Description string   `json:"description"`
}

type specCoordinate struct {
	Name    string   `json:"name"`
	Input   string   `json:"input"`
	Output  string   `json:"output"`
	Tags    []string `json:"tags"`
	Mass    float64  `json:"mass"`
	Damping float64  `json:"damping"`
}

type coordContext struct {
	Name          string              `json:"name"`
	Tags          []string            `json:"tags"`
	Input         string              `json:"input"`
	Output        string              `json:"output"`
	SourceTriples []sourceTripleEntry `json:"source_triples"`
}

type sourceTripleEntry struct {
	Service      string          `json:"service"`
	Action       string          `json:"action"`
	Input        string          `json:"input"`
	Output       string          `json:"output"`
	Weight       float64         `json:"weight"`
	UseCaseTitle string          `json:"usecase_title,omitempty"`
	UseCase      *useCaseContext `json:"use_case,omitempty"`
}

type useCaseContext struct {
	Title    string   `json:"title"`
	Problem  string   `json:"problem"`
	Solution string   `json:"solution"`
	CLI      string   `json:"cli,omitempty"`
	API      string   `json:"api,omitempty"`
	Webhooks []string `json:"webhooks,omitempty"`
}

func generateReport(traj trajectoryOutput, spec specContext, coordFeatures map[string]*planner.CoordinateFeatures, featureGraphs map[string]*planner.FeatureGraph) string {
	var buf bytes.Buffer

	// Build lookup maps from spec
	ctxByName := make(map[string]*coordContext)
	for i := range spec.CoordContext {
		ctxByName[spec.CoordContext[i].Name] = &spec.CoordContext[i]
	}
	coordByName := make(map[string]*specCoordinate)
	for i := range spec.Coordinates {
		coordByName[spec.Coordinates[i].Name] = &spec.Coordinates[i]
	}
	// Dependencies keyed by "to" coordinate (what must wait)
	depsTo := make(map[string][]specDependency)
	for _, d := range spec.Dependencies {
		depsTo[d.To] = append(depsTo[d.To], d)
	}
	// Couplings keyed by coordinate name
	couplingsByCoord := make(map[string][]specCoupling)
	for _, c := range spec.Couplings {
		for _, name := range c.Coordinates {
			couplingsByCoord[name] = append(couplingsByCoord[name], c)
		}
	}

	hasContext := len(spec.CoordContext) > 0

	// ---- Header ----
	fmt.Fprintf(&buf, "# Development Requirements: %s\n\n", traj.Name)

	if traj.Converged {
		fmt.Fprintf(&buf, "**Status**: Solver converged (action=%.4f, %d iterations)\n\n", traj.Action, traj.Iterations)
	} else {
		fmt.Fprintf(&buf, "**Status**: Solver did NOT converge — review trajectory carefully\n\n")
	}

	// ---- Global summary ----
	if hasContext {
		fmt.Fprintf(&buf, "## Overview\n\n")
		fmt.Fprintf(&buf, "This plan decomposes the system into **%d latent workstreams** discovered by Tucker decomposition.\n", len(spec.CoordContext))
		fmt.Fprintf(&buf, "Each workstream groups related use-case triples by their structural coupling in the action-service-object tensor.\n\n")

		if len(spec.Dependencies) > 0 {
			fmt.Fprintf(&buf, "### Dependencies\n\n")
			for _, d := range spec.Dependencies {
				hardStr := ""
				if d.Hard {
					hardStr = " **(hard)**"
				}
				fmt.Fprintf(&buf, "- **%s** must complete before **%s**%s (strength=%.1f)\n", d.From, d.To, hardStr, d.Strength)
			}
			fmt.Fprintf(&buf, "\n")
		}

		if len(spec.Couplings) > 0 {
			fmt.Fprintf(&buf, "### Synergies\n\n")
			fmt.Fprintf(&buf, "The following workstream pairs share tensor structure and should be developed with awareness of each other:\n\n")
			for _, c := range spec.Couplings {
				if len(c.Coordinates) == 2 {
					fmt.Fprintf(&buf, "- **%s** ↔ **%s** (strength=%.1f)\n", c.Coordinates[0], c.Coordinates[1], c.Strength)
				}
			}
			fmt.Fprintf(&buf, "\n")
		}
	}

	fmt.Fprintf(&buf, "---\n\n")

	// ---- Phases ----
	tasksShown := make(map[string]bool) // track which coords already had full task listing
	for _, phase := range traj.Phases {
		fmt.Fprintf(&buf, "## Phase %d", phase.Phase)
		if len(phase.Time) == 2 {
			fmt.Fprintf(&buf, " (t=%.2f → %.2f)", phase.Time[0], phase.Time[1])
		}
		fmt.Fprintf(&buf, "\n\n")

		if len(phase.ActiveCoords) == 0 {
			// Stabilization phase
			fmt.Fprintf(&buf, "**Stabilization** — all workstreams at target. Focus on integration testing, hardening, and documentation.\n\n")
			if len(phase.Forces) > 0 {
				fmt.Fprintf(&buf, "Residual forces (monitor for drift):\n\n")
				for name, f := range phase.Forces {
					fmt.Fprintf(&buf, "- %s: %.1f\n", name, f)
				}
				fmt.Fprintf(&buf, "\n")
			}
			fmt.Fprintf(&buf, "---\n\n")
			continue
		}

		// Focus: top 3 coordinates by delta
		var focus []string
		for i, a := range phase.ActiveCoords {
			if i >= 3 {
				break
			}
			focus = append(focus, a.Name)
		}
		fmt.Fprintf(&buf, "**Focus**: %s\n\n", strings.Join(focus, ", "))

		// Progress table
		fmt.Fprintf(&buf, "| Workstream | From | To | Delta | Force |\n")
		fmt.Fprintf(&buf, "|------------|------|----|-------|-------|\n")
		for _, a := range phase.ActiveCoords {
			force := phase.Forces[a.Name]
			fmt.Fprintf(&buf, "| %s | %.0f%% | %.0f%% | +%.0f%% | %.1f |\n",
				a.Name, a.Start*100, a.End*100, a.Delta*100, force)
		}
		fmt.Fprintf(&buf, "\n")

		// Per-coordinate detailed work items
		for _, a := range phase.ActiveCoords {
			if a.Delta < 0.05 {
				continue
			}

			// Use display name from feature registry if available
			displayName := a.Name
			if coordFeatures != nil {
				if cf, ok := coordFeatures[a.Name]; ok && cf.DisplayName != "" {
					displayName = cf.DisplayName
				}
			}

			fmt.Fprintf(&buf, "### %s (%.0f%% → %.0f%%)\n\n", displayName, a.Start*100, a.End*100)

			// Coordinate metadata from spec
			if coord, ok := coordByName[a.Name]; ok {
				if coord.Input != "" || coord.Output != "" {
					fmt.Fprintf(&buf, "**I/O**: ")
					if coord.Input != "" {
						fmt.Fprintf(&buf, "reads `%s`", coord.Input)
					}
					if coord.Input != "" && coord.Output != "" {
						fmt.Fprintf(&buf, " → ")
					}
					if coord.Output != "" {
						fmt.Fprintf(&buf, "produces `%s`", coord.Output)
					}
					fmt.Fprintf(&buf, "\n")
				}
				if len(coord.Tags) > 0 {
					fmt.Fprintf(&buf, "**Actions**: %s\n", strings.Join(coord.Tags, ", "))
				}
				fmt.Fprintf(&buf, "\n")
			}

			// Dependency info
			if deps, ok := depsTo[a.Name]; ok {
				for _, d := range deps {
					fmt.Fprintf(&buf, "> Blocked by **%s** — ensure that workstream reaches target first.\n\n", d.From)
				}
			}

			if tasksShown[a.Name] {
				// Continuation phase — reference back, don't repeat
				fmt.Fprintf(&buf, "Continue and refine tasks from Phase 1. Target: %.0f%% completion.\n\n", a.End*100)
			} else if coordFeatures != nil {
				// Feature registry path — transactable scored output
				if cf, ok := coordFeatures[a.Name]; ok && len(cf.Scored) > 0 {
					if featureGraphs != nil {
						if fg, ok := featureGraphs[a.Name]; ok {
							buf.WriteString(planner.FormatHierarchicalReport(cf, fg))
						} else {
							buf.WriteString(planner.FormatFeatureReport(cf))
						}
					} else {
						buf.WriteString(planner.FormatFeatureReport(cf))
					}
				} else {
					fmt.Fprintf(&buf, "- [ ] Advance **%s** from %.0f%% to %.0f%%\n\n",
						a.Name, a.Start*100, a.End*100)
				}
				tasksShown[a.Name] = true
			} else if ctx, ok := ctxByName[a.Name]; ok && len(ctx.SourceTriples) > 0 {
				// First appearance — show full task list (legacy path)
				// Check if any source triple has enriched use case metadata
				hasEnriched := false
				for _, st := range ctx.SourceTriples {
					if st.UseCase != nil {
						hasEnriched = true
						break
					}
				}

				if hasEnriched {
					// Enriched rendering — group by use case title, show problem/solution/CLI/API
					rendered := make(map[string]bool)
					for _, st := range ctx.SourceTriples {
						if st.UseCase == nil {
							fmt.Fprintf(&buf, "- [ ] %s\n", formatTripleAsTask(st))
							continue
						}
						if rendered[st.UseCase.Title] {
							continue
						}
						rendered[st.UseCase.Title] = true
						buf.WriteString(formatEnrichedTask(st))
					}
				} else {
					fmt.Fprintf(&buf, "**Concrete tasks** (from use-case analysis):\n\n")
					for _, st := range ctx.SourceTriples {
						task := formatTripleAsTask(st)
						fmt.Fprintf(&buf, "- [ ] %s\n", task)
					}
				}
				fmt.Fprintf(&buf, "\n")
				tasksShown[a.Name] = true
			} else {
				// Fallback: generic work item
				fmt.Fprintf(&buf, "- [ ] Advance **%s** from %.0f%% to %.0f%%\n\n",
					a.Name, a.Start*100, a.End*100)
				tasksShown[a.Name] = true
			}
		}

		fmt.Fprintf(&buf, "---\n\n")
	}

	return buf.String()
}

// formatTripleAsTask converts a source triple into a human-readable task description.
func formatTripleAsTask(st sourceTripleEntry) string {
	// Build: "<Action> <input> → <output> [service]"
	var parts []string

	// Capitalize first letter of action
	action := st.Action
	if len(action) > 0 {
		action = strings.ToUpper(action[:1]) + action[1:]
	}

	if st.Input != "" && st.Output != "" {
		parts = append(parts, fmt.Sprintf("%s `%s` → `%s`", action, st.Input, st.Output))
	} else if st.Input != "" {
		parts = append(parts, fmt.Sprintf("%s from `%s`", action, st.Input))
	} else if st.Output != "" {
		parts = append(parts, fmt.Sprintf("%s `%s`", action, st.Output))
	} else {
		parts = append(parts, action)
	}

	if st.Service != "" {
		parts = append(parts, fmt.Sprintf("(%s)", st.Service))
	}

	return strings.Join(parts, " ")
}

// formatEnrichedTask renders a rich task block from mission use case metadata.
func formatEnrichedTask(st sourceTripleEntry) string {
	uc := st.UseCase
	if uc == nil {
		return fmt.Sprintf("- [ ] %s\n", formatTripleAsTask(st))
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "#### %s (%s)\n\n", uc.Title, st.Service)
	fmt.Fprintf(&buf, "**Problem**: %s\n\n", uc.Problem)
	fmt.Fprintf(&buf, "**Build**: %s\n\n", uc.Solution)

	if uc.CLI != "" {
		fmt.Fprintf(&buf, "**Verify**: `%s`\n", firstLine(uc.CLI))
	}
	if uc.API != "" {
		fmt.Fprintf(&buf, "**API**: `%s`\n", firstLine(uc.API))
	}
	if len(uc.Webhooks) > 0 {
		fmt.Fprintf(&buf, "**Events**: %s\n", strings.Join(uc.Webhooks, ", "))
	}
	fmt.Fprintf(&buf, "\n")
	return buf.String()
}

// firstLine returns the first line of a multiline string, trimmed.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.IndexByte(s, '\n'); idx >= 0 {
		return s[:idx]
	}
	return s
}

// ---- Feature registry sidecar serialization ----

// coordinateFeaturesToJSON serializes CoordinateFeatures to a JSON-friendly map.
func coordinateFeaturesToJSON(cfs map[string]*planner.CoordinateFeatures) map[string]any {
	out := make(map[string]any, len(cfs))
	for name, cf := range cfs {
		entry := map[string]any{
			"coordinate_name": cf.CoordinateName,
			"display_name":    cf.DisplayName,
		}
		scored := make([]map[string]any, len(cf.Scored))
		for i, sf := range cf.Scored {
			scored[i] = map[string]any{
				"service":        sf.Service,
				"asset_type":     string(sf.AssetType),
				"identifier":     sf.Identifier,
				"detail":         sf.Detail,
				"verb":           sf.Verb,
				"score":          sf.Score,
				"service_weight": sf.ServiceWeight,
				"action_bonus":   sf.ActionBonus,
			}
		}
		entry["scored"] = scored
		out[name] = entry
	}
	return out
}

// coordinateFeaturesFromJSON deserializes a features sidecar JSON file.
func coordinateFeaturesFromJSON(data []byte) map[string]*planner.CoordinateFeatures {
	var raw map[string]struct {
		CoordinateName string `json:"coordinate_name"`
		DisplayName    string `json:"display_name"`
		Scored         []struct {
			Service       string  `json:"service"`
			AssetType     string  `json:"asset_type"`
			Identifier    string  `json:"identifier"`
			Detail        string  `json:"detail"`
			Verb          string  `json:"verb"`
			Score         float64 `json:"score"`
			ServiceWeight float64 `json:"service_weight"`
			ActionBonus   float64 `json:"action_bonus"`
		} `json:"scored"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}

	out := make(map[string]*planner.CoordinateFeatures, len(raw))
	for name, entry := range raw {
		cf := &planner.CoordinateFeatures{
			CoordinateName: entry.CoordinateName,
			DisplayName:    entry.DisplayName,
			ByType:         make(map[planner.AssetType][]planner.ScoredFeature),
		}
		for _, s := range entry.Scored {
			sf := planner.ScoredFeature{
				FeatureTuple: planner.FeatureTuple{
					Service:    s.Service,
					AssetType:  planner.AssetType(s.AssetType),
					Identifier: s.Identifier,
					Detail:     s.Detail,
					Verb:       s.Verb,
				},
				Score:         s.Score,
				ServiceWeight: s.ServiceWeight,
				ActionBonus:   s.ActionBonus,
			}
			cf.Scored = append(cf.Scored, sf)
			cf.ByType[sf.AssetType] = append(cf.ByType[sf.AssetType], sf)
		}
		out[name] = cf
	}
	return out
}

// featureGraphsToJSON serializes per-coordinate GraphMetrics to a JSON-friendly map.
func featureGraphsToJSON(fgs map[string]*planner.FeatureGraph) map[string]any {
	out := make(map[string]any, len(fgs))
	for name, fg := range fgs {
		m := fg.ComputeMetrics()
		out[name] = map[string]any{
			"node_count":      m.NodeCount,
			"edge_count":      m.EdgeCount,
			"max_depth":       m.MaxDepth,
			"density":         m.Density,
			"avg_degree":      m.AvgDegree,
			"primitive_count": m.PrimitiveCount,
			"product_count":   m.ProductCount,
		}
	}
	return out
}

// ---- plan audit ----

func cmdPlanAudit(cfg *config.Config, st store.Store) *cobra.Command {
	var (
		specFile   string
		schemaName string
		outputFile string
		asJSON     bool
	)

	cmd := &cobra.Command{
		Use:   "audit",
		Short: "Evaluate pipeline output congruence — 7 metrics with parameter correction suggestions",
		Long: `Reads a ProblemSpec JSON (with feature/graph sidecars) and evaluates it against
7 congruence metrics:

  - score_variance: Feature score differentiation across coordinates
  - coordinate_coverage: Fraction of coordinates with items
  - dependency_completeness: Fraction of deps resolvable within the doc
  - mvp_path_diversity: Average Jaccard distance of MVP build paths
  - phase_differentiation: Variance of solver phase deltas per coordinate
  - item_specificity: Fraction of items with concrete params
  - tensor_population: Tensor dimensions present in provenance

For each failing metric, suggests parameter corrections with priority ordering.`,
		Annotations: map[string]string{"tier": "free"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if specFile == "" {
				return fmt.Errorf("provide --spec <file>")
			}

			schema := planner.LookupSchema(schemaName)

			specData, err := os.ReadFile(specFile)
			if err != nil {
				return fmt.Errorf("read spec: %w", err)
			}

			result, err := loadPlanResultFromSpec(specFile, specData)
			if err != nil {
				return fmt.Errorf("load plan result: %w", err)
			}

			doc := planner.BuildRequirementsDoc(result, schema)
			cc := planner.DefaultCongruenceConfig()
			report := planner.EvaluateCongruence(doc, result.FeatureGraphs, result.CoordinateFeatures, planner.DefaultPlanConfig(), schema, cc)

			if asJSON || outputFile != "" {
				reportJSON, jErr := json.MarshalIndent(report, "", "  ")
				if jErr != nil {
					return fmt.Errorf("marshal report: %w", jErr)
				}

				if outputFile != "" {
					if wErr := os.WriteFile(outputFile, reportJSON, 0644); wErr != nil {
						return fmt.Errorf("write output: %w", wErr)
					}
					fmt.Fprintf(os.Stderr, "Congruence report written to %s\n", outputFile)
				}

				if asJSON || outputFile == "" {
					fmt.Println(string(reportJSON))
				}
			}

			// Load and display basis discovery sidecar if present
			basisFile := strings.TrimSuffix(specFile, filepath.Ext(specFile)) + "_basis.json"
			if basisData, bErr := os.ReadFile(basisFile); bErr == nil {
				var basis planner.DiscoveredBasis
				if jErr := json.Unmarshal(basisData, &basis); jErr == nil {
					fmt.Fprintf(os.Stderr, "\nBasis Discovery:\n")
					fmt.Fprintf(os.Stderr, "  Verb clusters:   %d (method=%s, explained=%.1f%%)\n",
						basis.VerbRank, basis.VerbMethod, basis.VerbExplainedVar*100)
					for _, vc := range basis.VerbClusters {
						fmt.Fprintf(os.Stderr, "    %-12s  ev=%.3f  members=%s\n",
							vc.Centroid, vc.Eigenvalue, strings.Join(vc.Members, ", "))
					}
					fmt.Fprintf(os.Stderr, "  Object clusters: %d (method=%s, explained=%.1f%%)\n",
						basis.ObjectRank, basis.ObjectMethod, basis.ObjectExplainedVar*100)
				}
			}

			// Print summary to stderr
			fmt.Fprintf(os.Stderr, "\nCongruence Audit — Overall: %.4f (converged: %v)\n\n", report.Overall, report.Converged)
			fmt.Fprintf(os.Stderr, "%-25s %8s %8s %8s %8s\n", "Metric", "Score", "Target", "Gap", "Weight")
			fmt.Fprintf(os.Stderr, "%-25s %8s %8s %8s %8s\n", strings.Repeat("-", 25), "--------", "--------", "--------", "--------")
			for _, m := range report.Metrics {
				fmt.Fprintf(os.Stderr, "%-25s %8.4f %8.4f %8.4f %8.2f\n",
					m.Name, m.Score, m.Target, m.Gap, m.Weight)
			}

			if len(report.Corrections) > 0 {
				fmt.Fprintf(os.Stderr, "\nSuggested corrections (%d):\n", len(report.Corrections))
				for _, c := range report.Corrections {
					fmt.Fprintf(os.Stderr, "  P%d %-35s %.4f → %.4f  (%s)\n",
						c.Priority, c.Parameter, c.Current, c.Suggested, c.Stage)
					fmt.Fprintf(os.Stderr, "     %s\n", c.Rationale)
				}
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&specFile, "spec", "", "ProblemSpec JSON file")
	cmd.Flags().StringVar(&schemaName, "schema", "default", "Aggregation schema: default, finance, minimal")
	cmd.Flags().StringVarP(&outputFile, "output", "o", "", "Output congruence report JSON file")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print congruence report JSON to stdout")
	return cmd
}
