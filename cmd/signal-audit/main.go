package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/haiphen/haiphen-cli/internal/planner"
)

func main() {
	missionPath := "/Users/jks142857/Desktop/haiphen-aboutme/docs/components/mission/mission.js"
	lens := "finance"

	services, err := planner.ParseMissionFile(missionPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse mission: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("═══════════════════════════════════════════════════════════════")
	fmt.Println("  SIGNAL ATTENUATION INSPECTION — STAGE-BY-STAGE")
	fmt.Println("═══════════════════════════════════════════════════════════════")

	// ── STAGE 0: Raw mission.js inventory ──
	fmt.Println("\n── STAGE 0: Raw Mission.js Inventory ──")
	totalUC := 0
	totalCLI := 0
	totalAPI := 0
	totalWebhooks := 0
	totalFeatures := 0
	totalSteps := 0
	for _, svc := range services {
		var usecases []planner.MissionUseCase
		var integration planner.MissionIntegration
		var lensObj planner.MissionLens
		var installTarget planner.MissionInstallTarget
		switch lens {
		case "finance":
			usecases = svc.UseCases.Finance
			integration = svc.Integration.Finance
			lensObj = svc.Finance
			installTarget = svc.Installation.Finance.Local
		default:
			usecases = svc.UseCases.Tech
			integration = svc.Integration.Tech
			lensObj = svc.Tech
			installTarget = svc.Installation.Tech.Local
		}
		totalUC += len(usecases)
		totalSteps += len(lensObj.Steps)
		totalFeatures += len(installTarget.Features)

		if installTarget.Snippet != "" {
			lines := strings.Split(installTarget.Snippet, "\n")
			for _, l := range lines {
				l = strings.TrimSpace(l)
				if l != "" && !strings.HasPrefix(l, "#") {
					totalCLI++
				}
			}
		}
		if integration.API != "" {
			totalAPI++
		}
		totalWebhooks += len(integration.WebhookEvents)

		fmt.Printf("  %-12s  UCs=%d  steps=%d  features=%d  webhooks=%d\n",
			svc.Key, len(usecases), len(lensObj.Steps), len(installTarget.Features), len(integration.WebhookEvents))
	}
	fmt.Printf("\n  TOTALS: %d services, %d use cases, %d CLI, %d API, %d webhooks, %d features, %d steps\n",
		len(services), totalUC, totalCLI, totalAPI, totalWebhooks, totalFeatures, totalSteps)
	rawSignalCount := totalUC + totalCLI + totalAPI + totalWebhooks + totalFeatures + totalSteps
	fmt.Printf("  Raw typed signal items: %d\n", rawSignalCount)

	// ── STAGE 1: Regex Triple Extraction ──
	fmt.Println("\n── STAGE 1: Regex Triple Extraction (MissionToTriples) ──")
	triples, metadata := planner.MissionToTriples(services, lens)
	fmt.Printf("  Triples extracted: %d\n", len(triples.Triples))
	fmt.Printf("  Unique services:   %d\n", len(triples.Services))
	fmt.Printf("  Unique actions:    %d\n", len(triples.Actions))
	fmt.Printf("  Unique objects:    %d\n", len(triples.Objects))
	fmt.Printf("  Metadata entries:  %d\n", len(metadata))

	confs := make([]float64, len(triples.Triples))
	syntheticCount := 0
	for i, t := range triples.Triples {
		confs[i] = t.Confidence
		if strings.Contains(t.Evidence, "(synthetic)") {
			syntheticCount++
		}
	}
	sort.Float64s(confs)
	fmt.Printf("  Synthetic triples: %d / %d (%.0f%%)\n", syntheticCount, len(triples.Triples), pct(syntheticCount, len(triples.Triples)))
	if len(confs) > 0 {
		fmt.Printf("  Confidence: min=%.2f  median=%.2f  max=%.2f  mean=%.2f\n",
			confs[0], confs[len(confs)/2], confs[len(confs)-1], mean(confs))
	}

	actionCounts := map[string]int{}
	for _, t := range triples.Triples {
		actionCounts[t.Action]++
	}
	fmt.Printf("  Action distribution: ")
	printDistribution(actionCounts)

	svcTripleCounts := map[string]int{}
	for _, t := range triples.Triples {
		svcTripleCounts[t.Service]++
	}
	fmt.Println("  Per-service:")
	for _, svc := range triples.Services {
		fmt.Printf("    %-12s  %d triples\n", svc, svcTripleCounts[svc])
	}

	signalAfterRegex := len(triples.Triples)
	fmt.Printf("\n  Signal retention: %d raw → %d triples (%.0f%%)\n", rawSignalCount, signalAfterRegex, pct(signalAfterRegex, rawSignalCount))

	// ── STAGE 1b: Structured Extraction ──
	fmt.Println("\n── STAGE 1b: Structured Extraction (metadata enrichment) ──")
	scfg := planner.DefaultStructuredExtractionConfig()
	scfg.Enabled = true
	structTriples, structMeta := planner.ExtractStructuredTriples(services, lens, scfg)
	structTripleCount := 0
	if structTriples != nil {
		structTripleCount = len(structTriples.Triples)
		fmt.Printf("  Structured triples: %d\n", structTripleCount)
		fmt.Printf("  Unique actions:     %d\n", len(structTriples.Actions))
		fmt.Printf("  Unique objects:     %d\n", len(structTriples.Objects))
		fmt.Printf("  Metadata entries:   %d\n", len(structMeta))

		structConfs := make([]float64, len(structTriples.Triples))
		for i, t := range structTriples.Triples {
			structConfs[i] = t.Confidence
		}
		sort.Float64s(structConfs)
		if len(structConfs) > 0 {
			fmt.Printf("  Confidence: min=%.2f  median=%.2f  max=%.2f\n",
				structConfs[0], structConfs[len(structConfs)/2], structConfs[len(structConfs)-1])
		}
		// Merge structured triples into regex triples for Stage 1→2 preview
		merged := planner.MergeTripleSets(triples, structTriples)
		fmt.Printf("  After merge:        %d triples (%d services, %d actions, %d objects)\n",
			len(merged.Triples), len(merged.Services), len(merged.Actions), len(merged.Objects))
		fmt.Printf("  NOTE: Now merged into tensor pipeline when --structured enabled\n")
	}

	// ── STAGE 2: TF-IDF Confidence Modulation ──
	fmt.Println("\n── STAGE 2: TF-IDF Confidence Modulation ──")
	corpus := planner.BuildCorpus(services, lens)
	modulated := &planner.TripleSet{
		Triples: make([]planner.Triple, len(triples.Triples)),
	}
	copy(modulated.Triples, triples.Triples)
	alpha := 0.3
	for i := range modulated.Triples {
		modulated.Triples[i].Confidence = corpus.ModulateConfidence(&modulated.Triples[i], alpha)
	}

	modConfs := make([]float64, len(modulated.Triples))
	for i, t := range modulated.Triples {
		modConfs[i] = t.Confidence
	}
	sort.Float64s(modConfs)
	fmt.Printf("  TF-IDF alpha: %.2f\n", alpha)
	if len(modConfs) > 0 {
		fmt.Printf("  Confidence: min=%.2f  median=%.2f  max=%.2f  mean=%.2f\n",
			modConfs[0], modConfs[len(modConfs)/2], modConfs[len(modConfs)-1], mean(modConfs))
	}

	boosts, reductions, unchanged := 0, 0, 0
	totalConfDelta := 0.0
	for i := range triples.Triples {
		diff := modulated.Triples[i].Confidence - triples.Triples[i].Confidence
		totalConfDelta += diff
		if diff > 0.001 {
			boosts++
		} else if diff < -0.001 {
			reductions++
		} else {
			unchanged++
		}
	}
	fmt.Printf("  Boosted: %d  Reduced: %d  Unchanged: %d\n", boosts, reductions, unchanged)
	fmt.Printf("  Net confidence delta: %+.3f (avg %+.4f/triple)\n",
		totalConfDelta, totalConfDelta/float64(len(triples.Triples)))

	// ── STAGE 3: Soft Canonicalization ──
	fmt.Println("\n── STAGE 3: Soft Canonicalization (CompressTriplesSoft) ──")
	verbs := planner.NewPrecomputedVerbEmbeddings()
	objects := planner.NewNgramObjectSimilarity(3, corpus)
	compressed := planner.CompressTriplesSoft(modulated, verbs, objects)

	fmt.Printf("  Input:  %d triples (%dx%dx%d)\n", len(modulated.Triples),
		len(triples.Services), len(triples.Actions), len(triples.Objects))
	fmt.Printf("  Output: %d triples (%dx%dx%d)\n", len(compressed.Triples),
		len(compressed.Services), len(compressed.Actions), len(compressed.Objects))

	compConfs := make([]float64, len(compressed.Triples))
	for i, t := range compressed.Triples {
		compConfs[i] = t.Confidence
	}
	sort.Float64s(compConfs)
	if len(compConfs) > 0 {
		fmt.Printf("  Confidence: min=%.2f  median=%.2f  max=%.2f  mean=%.2f\n",
			compConfs[0], compConfs[len(compConfs)/2], compConfs[len(compConfs)-1], mean(compConfs))
		fmt.Printf("  Confidence retention: mean %.3f → %.3f (%.0f%%)\n",
			mean(confs), mean(compConfs), mean(compConfs)/mean(confs)*100)
	}

	compActions := map[string]int{}
	for _, t := range compressed.Triples {
		compActions[t.Action]++
	}
	fmt.Printf("  Action distribution: ")
	printDistribution(compActions)

	// ── STAGE 3b: Data-Driven Basis Discovery ──
	fmt.Println("\n── STAGE 3b: Data-Driven Basis Discovery ──")
	basisCfg := planner.DefaultBasisDiscoveryConfig()
	basisCfg.Enabled = true
	verbBasis := planner.DiscoverVerbBasis(triples.Actions, verbs, basisCfg)
	objBasis := planner.DiscoverObjectBasis(triples.Objects, objects, basisCfg)

	fmt.Printf("  Verb clusters: %d (method=%s, explained=%.1f%%)\n",
		verbBasis.VerbRank, verbBasis.VerbMethod, verbBasis.VerbExplainedVar*100)
	if len(verbBasis.VerbSpectrum) > 0 {
		specStrs := make([]string, 0, len(verbBasis.VerbSpectrum))
		for i, v := range verbBasis.VerbSpectrum {
			if i >= 10 {
				specStrs = append(specStrs, "...")
				break
			}
			specStrs = append(specStrs, fmt.Sprintf("%.3f", v))
		}
		fmt.Printf("  Verb spectrum: [%s]\n", strings.Join(specStrs, ", "))
	}
	for _, vc := range verbBasis.VerbClusters {
		fmt.Printf("    %-12s  ev=%.3f  members=[%s]\n",
			vc.Centroid, vc.Eigenvalue, strings.Join(vc.Members, ", "))
	}

	fmt.Printf("  Object clusters: %d (method=%s, explained=%.1f%%)\n",
		objBasis.ObjectRank, objBasis.ObjectMethod, objBasis.ObjectExplainedVar*100)

	// Compare: hardcoded vs discovered
	fmt.Printf("\n  Comparison: hardcoded %d actions → discovered %d verb clusters\n",
		len(compActions), verbBasis.VerbRank)

	// Compress using discovery
	discoveryBasis := &planner.DiscoveredBasis{
		VerbClusters:   verbBasis.VerbClusters,
		ObjectClusters: objBasis.ObjectClusters,
	}
	discoveryCompressed := planner.CompressTriplesByDiscovery(modulated, discoveryBasis)
	fmt.Printf("  Discovery-compressed: %d triples (%dx%dx%d)\n",
		len(discoveryCompressed.Triples),
		len(discoveryCompressed.Services), len(discoveryCompressed.Actions), len(discoveryCompressed.Objects))

	// ── STAGE 4: Tensor ──
	fmt.Println("\n── STAGE 4: Enriched Tensor Construction ──")
	enrichCfg := planner.DefaultEnrichmentConfig()
	enrichCfg.Enabled = true
	tensor := planner.BuildEnrichedTensor(compressed, enrichCfg)
	dims := [3]int{len(tensor.Services), len(tensor.Actions), len(tensor.Objects)}
	totalCells := dims[0] * dims[1] * dims[2]
	nonzeros := 0
	maxVal := 0.0
	sumVal := 0.0
	for _, v := range tensor.Data {
		if v != 0 {
			nonzeros++
			sumVal += v
			if v > maxVal {
				maxVal = v
			}
		}
	}
	density := float64(nonzeros) / float64(totalCells) * 100
	fmt.Printf("  Dims: %d x %d x %d = %d cells\n", dims[0], dims[1], dims[2], totalCells)
	fmt.Printf("  Nonzero: %d (%.2f%% density)\n", nonzeros, density)
	if nonzeros > 0 {
		fmt.Printf("  Values: max=%.3f  mean_nz=%.3f\n", maxVal, sumVal/float64(nonzeros))
	}
	fmt.Printf("  Services: %v\n", tensor.Services)
	fmt.Printf("  Actions:  %v\n", tensor.Actions)

	fmt.Println("  Per-service fill:")
	for si, svc := range tensor.Services {
		nonz := 0
		for ai := 0; ai < dims[1]; ai++ {
			for oi := 0; oi < dims[2]; oi++ {
				idx := si*dims[1]*dims[2] + ai*dims[2] + oi
				if idx < len(tensor.Data) && tensor.Data[idx] != 0 {
					nonz++
				}
			}
		}
		total := dims[1] * dims[2]
		fmt.Printf("    %-12s  %d/%d (%.1f%%)\n", svc, nonz, total, float64(nonz)/float64(total)*100)
	}

	fmt.Println("  Cross-service action overlap:")
	for ai, act := range tensor.Actions {
		svcs := []string{}
		for si, svc := range tensor.Services {
			has := false
			for oi := 0; oi < dims[2]; oi++ {
				idx := si*dims[1]*dims[2] + ai*dims[2] + oi
				if idx < len(tensor.Data) && tensor.Data[idx] != 0 {
					has = true
					break
				}
			}
			if has {
				svcs = append(svcs, svc)
			}
		}
		if len(svcs) > 0 {
			fmt.Printf("    %-12s  %d svcs: %s\n", act, len(svcs), strings.Join(svcs, ", "))
		}
	}

	// ── STAGE 5: Tucker HOSVD ──
	fmt.Println("\n── STAGE 5: Tucker HOSVD ──")
	var tucker *planner.TuckerResult
	if ra := planner.SelectRanksOrSkip(tensor); ra != nil {
		fmt.Printf("  Selected ranks: [%d, %d, %d]\n", ra.Ranks[0], ra.Ranks[1], ra.Ranks[2])
		tucker, _ = tensor.DecomposeWithRanks(ra.Ranks)
	}
	if tucker == nil {
		tucker = tensor.DecomposeOrSkip()
	}

	tuckerVariance := 0.0
	if tucker != nil {
		tuckerVariance = tucker.ExplainedVariance
		fmt.Printf("  Explained variance: %.2f%%\n", tucker.ExplainedVariance*100)
		fmt.Printf("  Latent modes: %d\n", len(tucker.CoordinateLabels))

		fmt.Println("  US (service → modes):")
		for si, svc := range tensor.Services {
			if si < len(tucker.US) {
				parts := []string{}
				for j, v := range tucker.US[si] {
					parts = append(parts, fmt.Sprintf("m%d=%+.3f", j, v))
				}
				fmt.Printf("    %-12s  %s\n", svc, strings.Join(parts, "  "))
			}
		}

		fmt.Println("  UA (action → modes):")
		for ai, act := range tensor.Actions {
			if ai < len(tucker.UA) {
				parts := []string{}
				for j, v := range tucker.UA[ai] {
					if math.Abs(v) > 0.01 {
						parts = append(parts, fmt.Sprintf("m%d=%+.3f", j, v))
					}
				}
				if len(parts) > 0 {
					fmt.Printf("    %-12s  %s\n", act, strings.Join(parts, "  "))
				}
			}
		}

		if len(tucker.G) > 0 {
			totE := totalEnergy(tucker.G)
			fmt.Println("  Core energy per mode:")
			for j := 0; j < len(tucker.G[0]); j++ {
				energy := 0.0
				for s := 0; s < len(tucker.G); s++ {
					if j < len(tucker.G[s]) {
						for o := 0; o < len(tucker.G[s][j]); o++ {
							energy += tucker.G[s][j][o] * tucker.G[s][j][o]
						}
					}
				}
				fmt.Printf("    mode %d: %.4f (%.1f%%)\n", j, energy, energy/totE*100)
			}
		}
	} else {
		fmt.Println("  Tucker SKIPPED")
	}

	// ── STAGE 6: Coordinates ──
	fmt.Println("\n── STAGE 6: Coordinate Discovery ──")
	config := planner.DefaultPlanConfig()
	config.DiscoveryMode = planner.ModeAuto
	config.Enrichment = enrichCfg
	coordCount := 0
	if tucker != nil {
		coords := planner.DiscoverCoordinates(tucker, triples, config)
		coordCount = len(coords)
		fmt.Printf("  Coordinates: %d\n", coordCount)
		assigned := 0
		for _, dc := range coords {
			assigned += len(dc.SourceTriples)
			svcW := map[string]float64{}
			for si, w := range dc.ServiceWeights {
				if si < len(tensor.Services) && w > 0.01 {
					svcW[tensor.Services[si]] = math.Round(w*100) / 100
				}
			}
			fmt.Printf("    %-20s  mass=%.2f  damp=%.2f  triples=%d  svcs=%v\n",
				dc.Name, dc.Mass, dc.Damping, len(dc.SourceTriples), svcW)
		}
		fmt.Printf("  Coverage: %d/%d triples (%.0f%%)\n", assigned, len(triples.Triples), pct(assigned, len(triples.Triples)))
	}

	// ── STAGE 7: Registry ──
	fmt.Println("\n── STAGE 7: Feature Registry ──")
	registry := planner.BuildFeatureRegistry(services, lens)
	fmt.Printf("  Tuples: %d\n", len(registry.Tuples))
	typeCounts := map[string]int{}
	for _, t := range registry.Tuples {
		typeCounts[string(t.AssetType)]++
	}
	fmt.Printf("  By type: ")
	printDistribution(typeCounts)

	// ── STAGE 8: Full Pipeline ──
	fmt.Println("\n── STAGE 8: Full Pipeline ──")
	config.Enrichment.Enabled = true
	config.StructuredExtraction = planner.DefaultStructuredExtractionConfig()
	config.StructuredExtraction.Enabled = true
	result := planner.RunMissionPipeline(services, lens, config)
	fmt.Printf("  Coordinates: %d\n", len(result.Coordinates))
	totalScored := 0
	if result.CoordinateFeatures != nil {
		for name, cf := range result.CoordinateFeatures {
			fmt.Printf("    %-20s  scored=%d  name=%q\n", name, len(cf.Scored), cf.DisplayName)
			totalScored += len(cf.Scored)
		}
	}
	fmt.Printf("  Retained: %d/%d (%.0f%%)\n", totalScored, len(registry.Tuples), pct(totalScored, len(registry.Tuples)))

	// ── STAGE 9: Requirements ──
	fmt.Println("\n── STAGE 9: Requirements ──")
	schema := planner.FinanceAggregationSchema()
	doc := planner.BuildRequirementsDoc(result, schema)
	totalReqs, withDeps, withMVP, withAC, withProv := 0, 0, 0, 0, 0
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			totalReqs++
			if len(item.DependsOn) > 0 { withDeps++ }
			if len(item.MVPPath) > 0 { withMVP++ }
			if item.AcceptanceCriteria != "" { withAC++ }
			if item.Provenance.TripleRef.Service != "" { withProv++ }
		}
	}
	fmt.Printf("  Requirements:   %d\n", totalReqs)
	fmt.Printf("  Dependencies:   %d (%.0f%%)\n", withDeps, pct(withDeps, totalReqs))
	fmt.Printf("  MVP paths:      %d (%.0f%%)\n", withMVP, pct(withMVP, totalReqs))
	fmt.Printf("  Acceptance:     %d (%.0f%%)\n", withAC, pct(withAC, totalReqs))
	fmt.Printf("  Provenance:     %d (%.0f%%)\n", withProv, pct(withProv, totalReqs))

	// ── QUALITY METRICS ──
	fmt.Println("\n── STAGE 11: Quality Metrics ──")
	{
		var spectra *planner.SpectrumResult
		if ra := planner.SelectRanksOrSkip(tensor); ra != nil && ra.Spectra != nil {
			spectra = &planner.SpectrumResult{SingularValues: ra.Spectra}
		}
		verbs2 := planner.NewPrecomputedVerbEmbeddings()
		objects2 := planner.NewNgramObjectSimilarity(3, corpus)

		// Build discovered basis for silhouette if verb clusters exist
		var basis *planner.DiscoveredBasis
		if verbBasis != nil && len(verbBasis.VerbClusters) > 0 {
			basis = &planner.DiscoveredBasis{
				VerbClusters:   verbBasis.VerbClusters,
				ObjectClusters: objBasis.ObjectClusters,
			}
		}

		qr := planner.ComputeQualityMetrics(tensor, tucker, triples, basis, verbs2, objects2, spectra)
		fmt.Printf("  Reconstruction error:    %.4f\n", qr.ReconstructionError)
		fmt.Printf("  Verb silhouette:         %.4f\n", qr.VerbSilhouette)
		fmt.Printf("  Object silhouette:       %.4f\n", qr.ObjectSilhouette)
		for mode, ratio := range qr.EigenGapRatios {
			fmt.Printf("  Eigenvalue gap (%s):      %.1f\n", mode, ratio)
		}
		fmt.Printf("  Triple diversity:        %.4f\n", qr.TripleDiversity)
		fmt.Printf("  Effective rank:          %.1f\n", qr.EffectiveRank)
		fmt.Printf("  Tensor density:          %.4f\n", qr.TensorDensity)
	}

	// ── CONGRUENCE ──
	fmt.Println("\n── STAGE 10: Congruence ──")
	cc := planner.DefaultCongruenceConfig()
	cr := planner.EvaluateCongruence(doc, result.FeatureGraphs, result.CoordinateFeatures, config, schema, cc)
	for _, m := range cr.Metrics {
		n := int(m.Score * 20)
		if n > 20 { n = 20 }
		bar := strings.Repeat("█", n) + strings.Repeat("░", 20-n)
		fmt.Printf("  %-25s  %s  %.4f / %.4f\n", m.Name, bar, m.Score, m.Target)
	}
	fmt.Printf("  Overall: %.4f\n", cr.Overall)

	// ── WATERFALL ──
	fmt.Println("\n═══════════════════════════════════════════════════════════════")
	fmt.Println("  SIGNAL ATTENUATION WATERFALL")
	fmt.Println("═══════════════════════════════════════════════════════════════")
	type step struct{ label string; in, out int; detail string }
	wf := []step{
		{"Mission.js → Regex Triples", rawSignalCount, len(triples.Triples),
			fmt.Sprintf("%d synthetic", syntheticCount)},
		{"+ Struct Triples", len(triples.Triples), structTripleCount, "merged into tensor via MergeTripleSets"},
		{"TF-IDF Modulation", len(triples.Triples), len(modulated.Triples),
			fmt.Sprintf("+%d boost -%d reduce", boosts, reductions)},
		{"Soft Canonicalization", len(modulated.Triples), len(compressed.Triples),
			fmt.Sprintf("%dx%dx%d → %dx%dx%d", len(triples.Services), len(triples.Actions), len(triples.Objects),
				len(compressed.Services), len(compressed.Actions), len(compressed.Objects))},
		{"→ Tensor", len(compressed.Triples), nonzeros,
			fmt.Sprintf("%.2f%% density", density)},
		{"→ Tucker HOSVD", nonzeros, coordCount,
			fmt.Sprintf("%.0f%% variance", tuckerVariance*100)},
		{"Registry → Scored", len(registry.Tuples), totalScored, "assign+prune"},
		{"→ Requirements", totalScored, totalReqs,
			fmt.Sprintf("%.0f%% prov %.0f%% AC", pct(withProv, totalReqs), pct(withAC, totalReqs))},
	}

	for _, s := range wf {
		r := 0.0
		if s.in > 0 { r = pct(s.out, s.in) }
		n := int(r / 5)
		if n > 20 { n = 20 }
		bar := strings.Repeat("█", n) + strings.Repeat("░", 20-n)
		fmt.Printf("  %-26s %4d → %4d  %s %5.0f%%  %s\n", s.label, s.in, s.out, bar, r, s.detail)
	}
	fmt.Printf("\n  END-TO-END: %d → %d (%.0f%% throughput)  Congruence: %.4f\n",
		rawSignalCount, totalReqs, pct(totalReqs, rawSignalCount), cr.Overall)

	report := map[string]any{
		"raw": rawSignalCount, "regex_triples": len(triples.Triples),
		"synthetic": syntheticCount, "struct_triples": structTripleCount,
		"compressed": len(compressed.Triples), "nonzeros": nonzeros,
		"density": density, "variance": tuckerVariance, "coords": coordCount,
		"registry": len(registry.Tuples), "scored": totalScored,
		"reqs": totalReqs, "deps": withDeps, "mvp": withMVP,
		"ac": withAC, "prov": withProv, "congruence": cr.Overall,
	}
	data, _ := json.MarshalIndent(report, "", "  ")
	os.WriteFile("/tmp/signal_attenuation_report.json", data, 0644)
	fmt.Println("  Report: /tmp/signal_attenuation_report.json")
}

func pct(a, b int) float64 {
	if b == 0 { return 0 }
	return float64(a) / float64(b) * 100
}
func mean(xs []float64) float64 {
	if len(xs) == 0 { return 0 }
	s := 0.0
	for _, x := range xs { s += x }
	return s / float64(len(xs))
}
func totalEnergy(G [][][]float64) float64 {
	e := 0.0
	for _, s := range G {
		for _, a := range s {
			for _, v := range a { e += v * v }
		}
	}
	if e == 0 { return 1 }
	return e
}
func printDistribution(m map[string]int) {
	type kv struct{ k string; v int }
	var s []kv
	for k, v := range m { s = append(s, kv{k, v}) }
	sort.Slice(s, func(i, j int) bool { return s[i].v > s[j].v })
	p := make([]string, len(s))
	for i, x := range s { p[i] = fmt.Sprintf("%s=%d", x.k, x.v) }
	fmt.Println(strings.Join(p, "  "))
}
