package planner

import (
	"fmt"
	"math"
	"testing"
)

// TestE2E_MissionFunnelComparison runs the real mission.js through both
// the old pipeline (no enrichment) and new pipeline (enrichment + discovery)
// and prints a side-by-side funnel comparison at every stage.
func TestE2E_MissionFunnelComparison(t *testing.T) {
	missionPath := "/Users/jks142857/Desktop/haiphen-aboutme/docs/components/mission/mission.js"

	services, err := ParseMissionFile(missionPath)
	if err != nil {
		t.Skipf("Cannot parse mission.js (need Node.js): %v", err)
	}

	lens := "tech"

	fmt.Println("╔══════════════════════════════════════════════════════════════════════╗")
	fmt.Println("║         E2E FUNNEL COMPARISON: mission.js (tech lens)               ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════════════╣")
	fmt.Printf("║  Services parsed: %-50d║\n", len(services))

	totalUC := 0
	for _, svc := range services {
		totalUC += len(svc.UseCases.Tech)
	}
	fmt.Printf("║  Total use cases: %-50d║\n", totalUC)
	fmt.Println("╚══════════════════════════════════════════════════════════════════════╝")

	// ── Run A: OLD pipeline (enrichment OFF, discovery OFF) ──
	fmt.Println("\n══════════════════════════════════════════════════════")
	fmt.Println("  [A] OLD PIPELINE: enrichment=OFF, discovery=OFF")
	fmt.Println("══════════════════════════════════════════════════════")

	cfgOld := DefaultPlanConfig()
	cfgOld.Enrichment.Enabled = false
	cfgOld.BasisDiscovery.Enabled = false
	cfgOld.StructuredExtraction.Enabled = false

	resultOld := RunMissionPipeline(services, lens, cfgOld)
	statsOld := printFunnelStats("OLD", resultOld, t)

	// ── Run B: NEW pipeline (enrichment ON, discovery ON — new defaults) ──
	fmt.Println("\n══════════════════════════════════════════════════════")
	fmt.Println("  [B] NEW PIPELINE: enrichment=ON, discovery=ON")
	fmt.Println("══════════════════════════════════════════════════════")

	cfgNew := DefaultPlanConfig() // enrichment + discovery ON by default
	resultNew := RunMissionPipeline(services, lens, cfgNew)
	statsNew := printFunnelStats("NEW", resultNew, t)

	// ── Comparison summary ──
	fmt.Println("\n╔══════════════════════════════════════════════════════════════════════╗")
	fmt.Println("║                     SIDE-BY-SIDE COMPARISON                         ║")
	fmt.Println("╠════════════════════════════════╦═══════════╦═══════════╦═════════════╣")
	fmt.Println("║ Metric                         ║    OLD    ║    NEW    ║    Delta    ║")
	fmt.Println("╠════════════════════════════════╬═══════════╬═══════════╬═════════════╣")

	printRow := func(name string, old, new float64, pct bool) {
		delta := new - old
		dStr := fmt.Sprintf("%+.1f", delta)
		if pct {
			dStr = fmt.Sprintf("%+.1f%%", delta)
		}
		fmt.Printf("║ %-30s ║ %9.1f ║ %9.1f ║ %11s ║\n", name, old, new, dStr)
	}
	printRowPct := func(name string, old, new float64) {
		delta := new - old
		fmt.Printf("║ %-30s ║ %8.2f%% ║ %8.2f%% ║ %+9.2f pp ║\n", name, old*100, new*100, delta*100)
	}

	printRow("Triples", float64(statsOld.triples), float64(statsNew.triples), false)
	printRow("Unique services", float64(statsOld.services), float64(statsNew.services), false)
	printRow("Unique actions", float64(statsOld.actions), float64(statsNew.actions), false)
	printRow("Unique objects", float64(statsOld.objects), float64(statsNew.objects), false)
	fmt.Println("╠════════════════════════════════╬═══════════╬═══════════╬═════════════╣")
	printRow("Tensor cells", float64(statsOld.tensorCells), float64(statsNew.tensorCells), false)
	printRow("Tensor nonzero", float64(statsOld.tensorNZ), float64(statsNew.tensorNZ), false)
	printRowPct("Tensor density", statsOld.tensorDensity, statsNew.tensorDensity)
	printRow("Frobenius norm²", statsOld.frobNormSq, statsNew.frobNormSq, false)
	fmt.Println("╠════════════════════════════════╬═══════════╬═══════════╬═════════════╣")
	printRow("Coordinates", float64(statsOld.coords), float64(statsNew.coords), false)
	printRow("Discovered (Tucker)", float64(statsOld.discovered), float64(statsNew.discovered), false)
	printRow("Feature count", float64(statsOld.features), float64(statsNew.features), false)
	fmt.Println("╠════════════════════════════════╬═══════════╬═══════════╬═════════════╣")
	printRowPct("Est. compound fidelity", statsOld.fidelity, statsNew.fidelity)
	fmt.Println("╚════════════════════════════════╩═══════════╩═══════════╩═════════════╝")

	// Print coordinate names for each
	fmt.Println("\n  [A] OLD coordinates:")
	for _, c := range resultOld.Coordinates {
		fmt.Printf("      %-35s mass=%.1f damping=%.1f\n", c.Name, c.Mass, c.Damping)
	}
	fmt.Println("\n  [B] NEW coordinates:")
	for _, c := range resultNew.Coordinates {
		fmt.Printf("      %-35s mass=%.1f damping=%.1f\n", c.Name, c.Mass, c.Damping)
	}

	// Fidelity funnel breakdown
	fmt.Println("\n  ── Fidelity funnel breakdown ──")
	fmt.Printf("  %-25s  OLD        NEW\n", "Stage")
	fmt.Printf("  %-25s  ─────      ─────\n", "")
	fmt.Printf("  %-25s  %.0f%%        %.0f%%\n", "1. Triple extraction",
		statsOld.stageTriple*100, statsNew.stageTriple*100)
	fmt.Printf("  %-25s  %.0f%%        %.0f%%\n", "2. Canonicalization",
		statsOld.stageCanon*100, statsNew.stageCanon*100)
	fmt.Printf("  %-25s  %.0f%%        %.0f%%\n", "3. Tensor construction",
		statsOld.stageTensor*100, statsNew.stageTensor*100)
	fmt.Printf("  %-25s  %.0f%%        %.0f%%\n", "4. Tucker decomposition",
		statsOld.stageTucker*100, statsNew.stageTucker*100)
	fmt.Printf("  %-25s  %.0f%%        %.0f%%\n", "5. Coord discovery",
		statsOld.stageCoord*100, statsNew.stageCoord*100)
	fmt.Printf("  %-25s  ─────      ─────\n", "")
	fmt.Printf("  %-25s  %.1f%%       %.1f%%  (%+.1f pp)\n", "Compound",
		statsOld.fidelity*100, statsNew.fidelity*100, (statsNew.fidelity-statsOld.fidelity)*100)

	// Sanity checks
	if statsNew.fidelity < statsOld.fidelity*0.8 {
		t.Errorf("Fidelity regression: new=%.4f < 80%% of old=%.4f", statsNew.fidelity, statsOld.fidelity)
	}
	if statsNew.tensorDensity < 0.045 {
		t.Errorf("Expected tensor density >= 4.5%% after cluster boost + post-compression spreading, got %.2f%%", statsNew.tensorDensity*100)
	}
}

type funnelStats struct {
	triples      int
	services     int
	actions      int
	objects      int
	tensorCells  int
	tensorNZ     int
	tensorDensity float64
	frobNormSq   float64
	coords       int
	discovered   int
	features     int
	fidelity     float64
	// Per-stage fidelity components
	stageTriple  float64
	stageCanon   float64
	stageTensor  float64
	stageTucker  float64
	stageCoord   float64
}

func printFunnelStats(label string, result *PlanResult, t *testing.T) funnelStats {
	if result == nil {
		t.Fatalf("[%s] nil PlanResult", label)
	}

	var s funnelStats

	// Stage 1: Triple extraction
	if result.Triples != nil {
		s.triples = len(result.Triples.Triples)
		s.services = len(result.Triples.Services)
		s.actions = len(result.Triples.Actions)
		s.objects = len(result.Triples.Objects)
	}
	fmt.Printf("  ├── Stage 1 (Triples):       %d triples (%d svc × %d act × %d obj)\n",
		s.triples, s.services, s.actions, s.objects)

	// Stage 2: Tensor
	if result.Tensor != nil {
		s.tensorCells = result.Tensor.DimS * result.Tensor.DimA * result.Tensor.DimO
		for _, v := range result.Tensor.Data {
			if v != 0 {
				s.tensorNZ++
			}
			s.frobNormSq += v * v
		}
		if s.tensorCells > 0 {
			s.tensorDensity = float64(s.tensorNZ) / float64(s.tensorCells)
		}
		fmt.Printf("  ├── Stage 2 (Tensor):        %dx%dx%d = %d cells, %d nonzero (%.2f%%)\n",
			result.Tensor.DimS, result.Tensor.DimA, result.Tensor.DimO,
			s.tensorCells, s.tensorNZ, s.tensorDensity*100)
		fmt.Printf("  │   Frobenius norm²: %.2f\n", s.frobNormSq)
	}

	// Stage 3: Tucker / rank analysis
	if result.RankAnalysis != nil {
		fmt.Printf("  ├── Stage 3 (Tucker):        ranks=%v\n", result.RankAnalysis.Ranks)
		for mode, svs := range result.RankAnalysis.Spectra {
			if len(svs) > 0 {
				top := svs
				if len(top) > 5 {
					top = top[:5]
				}
				fmt.Printf("  │   %s: ", mode)
				for i, sv := range top {
					if i > 0 {
						fmt.Print(", ")
					}
					fmt.Printf("%.3f", sv)
				}
				fmt.Println()
			}
		}
	} else {
		fmt.Println("  ├── Stage 3 (Tucker):        [no rank analysis]")
	}

	// Stage 4: Coordinates
	s.coords = len(result.Coordinates)
	s.discovered = len(result.DiscoveredCoordinates)
	fmt.Printf("  ├── Stage 4 (Coordinates):   %d coords (%d Tucker-discovered)\n",
		s.coords, s.discovered)
	for _, c := range result.Coordinates {
		fmt.Printf("  │   %-35s mass=%.1f damp=%.1f tags=%v\n",
			c.Name, c.Mass, c.Damping, c.Tags)
	}

	// Stage 5: Features
	if result.FeatureRegistry != nil {
		s.features = len(result.FeatureRegistry.Tuples)
		fmt.Printf("  ├── Stage 5 (Features):      %d features across %d services\n",
			s.features, len(result.FeatureRegistry.ByService))
	}

	// Basis discovery
	if result.DiscoveredBasis != nil {
		fmt.Printf("  │   Basis: %d verb clusters, %d object clusters\n",
			len(result.DiscoveredBasis.VerbClusters), len(result.DiscoveredBasis.ObjectClusters))
	}

	// Fidelity estimation
	s.stageTriple = 0.70
	s.stageCanon = 0.80
	s.stageTensor = 0.60
	s.stageTucker = 0.85
	s.stageCoord = 0.75

	if result.DiscoveredBasis != nil {
		s.stageTriple = 0.80
		s.stageCanon = 0.90
	}
	if result.Tensor != nil {
		s.stageTensor = math.Min(0.95, 0.50+s.tensorDensity*3.5)
	}
	if result.RankAnalysis != nil {
		avgRank := 0.0
		for _, r := range result.RankAnalysis.Ranks {
			avgRank += float64(r)
		}
		avgRank /= 3
		s.stageTucker = math.Min(0.95, 0.70+avgRank*0.05)
	}
	if s.discovered > 0 {
		s.stageCoord = 0.80
	}
	if result.DiscoveredBasis != nil {
		s.stageCoord = 0.85
	}

	s.fidelity = s.stageTriple * s.stageCanon * s.stageTensor * s.stageTucker * s.stageCoord
	fmt.Printf("  └── Compound fidelity:       %.1f%%\n", s.fidelity*100)

	return s
}
