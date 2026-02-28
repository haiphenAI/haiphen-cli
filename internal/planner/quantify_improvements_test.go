package planner

import (
	"fmt"
	"strings"
	"testing"
)

// TestQuantifyImprovements runs the full mission.js pipeline and measures
// concrete before/after metrics for the 4-stage best-practices integration:
//   Stage 1: Verification criteria coverage
//   Stage 2: Delegation brief completeness
//   Stage 3: Phase enrichment coverage
//   Stage 4: Interview mode enrichment
func TestQuantifyImprovements(t *testing.T) {
	missionPath := "/Users/jks142857/Desktop/haiphen-aboutme/docs/components/mission/mission.js"
	services, err := ParseMissionFile(missionPath)
	if err != nil {
		t.Skipf("Cannot parse mission.js (need Node.js): %v", err)
	}

	lens := "tech"
	cfg := DefaultPlanConfig()
	result := RunMissionPipeline(services, lens, cfg)
	if result == nil {
		t.Fatal("nil PlanResult from mission pipeline")
	}

	schema := DefaultAggregationSchema()
	doc := BuildRequirementsDoc(result, schema)
	if doc == nil {
		t.Fatal("nil RequirementsDoc from builder")
	}

	// Inject trajectory for phase data (solver already ran inside RunMissionPipeline)
	if result.Trajectory != nil {
		td := TrajectoryResultToData(result.Trajectory, result.Coordinates)
		InjectTrajectory(doc, td)
	}

	fmt.Println()
	fmt.Println("╔══════════════════════════════════════════════════════════════════════╗")
	fmt.Println("║         QUANTIFIED IMPROVEMENTS: Best-Practices Integration         ║")
	fmt.Println("╚══════════════════════════════════════════════════════════════════════╝")

	// ═══════════════════════════════════════════════════════════════
	// Stage 1: Verification Criteria
	// ═══════════════════════════════════════════════════════════════
	fmt.Println("\n── Stage 1: Verification Criteria ──────────────────────────────────")

	totalItems := 0
	verifiedItems := 0
	byAssetType := make(map[string][2]int) // [total, verified]
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			totalItems++
			counts := byAssetType[item.AssetType]
			counts[0]++
			if item.VerificationCriteria != "" {
				verifiedItems++
				counts[1]++
			}
			byAssetType[item.AssetType] = counts
		}
	}

	coveragePct := 0.0
	if totalItems > 0 {
		coveragePct = float64(verifiedItems) / float64(totalItems) * 100
	}

	fmt.Printf("  Total requirement items:    %d\n", totalItems)
	fmt.Printf("  Items with verification:    %d\n", verifiedItems)
	fmt.Printf("  Coverage:                   %.1f%%\n", coveragePct)
	fmt.Println()
	fmt.Println("  Breakdown by asset type:")
	fmt.Println("  ┌────────────────────┬───────┬──────────┬──────────┐")
	fmt.Println("  │ Asset Type         │ Total │ Verified │ Coverage │")
	fmt.Println("  ├────────────────────┼───────┼──────────┼──────────┤")
	for _, at := range []string{"cli_command", "api_endpoint", "webhook_event", "use_case", "feature", "step"} {
		counts := byAssetType[at]
		if counts[0] == 0 {
			continue
		}
		pct := float64(counts[1]) / float64(counts[0]) * 100
		fmt.Printf("  │ %-18s │ %5d │ %8d │ %6.1f%% │\n", at, counts[0], counts[1], pct)
	}
	fmt.Println("  └────────────────────┴───────┴──────────┴──────────┘")

	// Sample a few verification criteria for inspection
	fmt.Println()
	fmt.Println("  Sample verification criteria:")
	count := 0
	for _, cr := range doc.Coordinates {
		for _, item := range cr.Items {
			if item.VerificationCriteria != "" && count < 3 {
				// Truncate for display
				vc := item.VerificationCriteria
				if len(vc) > 100 {
					vc = vc[:100] + "..."
				}
				fmt.Printf("    [%s] %s\n      → %s\n", item.AssetType, item.Title, vc)
				count++
			}
		}
	}

	// ═══════════════════════════════════════════════════════════════
	// Stage 2: Delegation Briefs
	// ═══════════════════════════════════════════════════════════════
	fmt.Println("\n── Stage 2: Delegation Briefs ──────────────────────────────────────")

	delegationSchema := DelegationAggregationSchema()
	delDoc := BuildRequirementsDoc(result, delegationSchema)
	if delDoc != nil && result.Trajectory != nil {
		td := TrajectoryResultToData(result.Trajectory, result.Coordinates)
		InjectTrajectory(delDoc, td)
	}

	fmt.Printf("  Delegation schema prune threshold: %.2f\n", delegationSchema.Levels[LevelGraph].PruneThreshold)
	fmt.Printf("  Standard schema prune threshold:   %.2f\n", schema.Levels[LevelGraph].PruneThreshold)

	delTotalItems := 0
	stdTotalItems := 0
	for _, cr := range doc.Coordinates {
		stdTotalItems += len(cr.Items)
	}
	if delDoc != nil {
		for _, cr := range delDoc.Coordinates {
			delTotalItems += len(cr.Items)
		}
	}
	fmt.Printf("  Standard schema items:             %d\n", stdTotalItems)
	fmt.Printf("  Delegation schema items:           %d (%.0f%% reduction)\n",
		delTotalItems, float64(stdTotalItems-delTotalItems)/float64(stdTotalItems)*100)

	// Measure brief completeness for each coordinate
	fmt.Println()
	fmt.Printf("  Delegation briefs generated:       %d\n", len(delDoc.Coordinates))
	fmt.Println("  ┌────────────────────────────────────┬──────────┬────────┬────────┬────────┐")
	fmt.Println("  │ Workstream                         │ Sections │ Items  │ Verify │ Intfce │")
	fmt.Println("  ├────────────────────────────────────┼──────────┼────────┼────────┼────────┤")

	totalSections := 0
	totalVerify := 0
	totalContracts := 0
	for i := range delDoc.Coordinates {
		brief := FormatDelegationBrief(delDoc, i, delDoc.Couplings)
		sections := 0
		for _, hdr := range []string{"## Context", "## Phase Guidance", "## Scope", "## Interface Contracts", "## Done Criteria"} {
			if strings.Contains(brief, hdr) {
				sections++
			}
		}
		totalSections += sections

		verifyCount := strings.Count(brief, "- [ ]")
		totalVerify += verifyCount

		contractCount := strings.Count(brief, "**Shared with")
		totalContracts += contractCount

		name := delDoc.Coordinates[i].DisplayName
		if len(name) > 36 {
			name = name[:33] + "..."
		}
		fmt.Printf("  │ %-36s │ %8d │ %6d │ %6d │ %6d │\n",
			name, sections, len(delDoc.Coordinates[i].Items), verifyCount, contractCount)
	}
	fmt.Println("  └────────────────────────────────────┴──────────┴────────┴────────┴────────┘")
	fmt.Printf("  Totals:  sections=%d  done-criteria=%d  contracts=%d\n", totalSections, totalVerify, totalContracts)

	// ═══════════════════════════════════════════════════════════════
	// Stage 3: Phase Enrichment
	// ═══════════════════════════════════════════════════════════════
	fmt.Println("\n── Stage 3: Phase Enrichment ───────────────────────────────────────")

	fmt.Printf("  Phases injected:                   %d\n", len(doc.Phases))
	phasesWithType := 0
	phasesWithGuidance := 0
	phaseTypeDist := make(map[string]int)
	for _, p := range doc.Phases {
		if p.PhaseType != "" {
			phasesWithType++
			phaseTypeDist[p.PhaseType]++
		}
		if p.Guidance != "" {
			phasesWithGuidance++
		}
	}

	typePct := 0.0
	guidePct := 0.0
	if len(doc.Phases) > 0 {
		typePct = float64(phasesWithType) / float64(len(doc.Phases)) * 100
		guidePct = float64(phasesWithGuidance) / float64(len(doc.Phases)) * 100
	}
	fmt.Printf("  Phases with PhaseType:             %d (%.0f%%)\n", phasesWithType, typePct)
	fmt.Printf("  Phases with Guidance:              %d (%.0f%%)\n", phasesWithGuidance, guidePct)
	fmt.Println()
	fmt.Println("  Phase type distribution:")
	for _, pt := range []string{"explore", "plan", "implement", "verify"} {
		count := phaseTypeDist[pt]
		if count > 0 {
			fmt.Printf("    %-12s  %d\n", pt, count)
		}
	}

	// Show phase sequence
	fmt.Println()
	fmt.Println("  Phase sequence:")
	for _, p := range doc.Phases {
		g := p.Guidance
		if len(g) > 70 {
			g = g[:67] + "..."
		}
		fmt.Printf("    Phase %d [%.1f-%.1f]: %-10s  %s\n",
			p.Phase, p.TimeRange[0], p.TimeRange[1], p.PhaseType, g)
	}

	// ═══════════════════════════════════════════════════════════════
	// Stage 4: Interview Mode Enrichment
	// ═══════════════════════════════════════════════════════════════
	fmt.Println("\n── Stage 4: Interview Mode ─────────────────────────────────────────")

	// Measure mission text richness without and with interview fields
	ctxBase := &ProspectContext{
		EntityName:    "TestCo",
		Summary:       "Legacy compliance system with unpatched vulnerabilities",
		ServiceScores: map[string]float64{"secure": 80, "risk": 60},
		Findings:      map[string]string{"secure": "CVE-2024-1234 unpatched", "risk": "PCI DSS non-compliance"},
		Requirements:  []string{"Automated vulnerability scanning", "Compliance dashboard"},
	}
	textWithout := ProspectToMissionText(ctxBase)

	ctxEnriched := &ProspectContext{
		EntityName:    "TestCo",
		Summary:       "Legacy compliance system with unpatched vulnerabilities",
		ServiceScores: map[string]float64{"secure": 80, "risk": 60},
		Findings:      map[string]string{"secure": "CVE-2024-1234 unpatched", "risk": "PCI DSS non-compliance"},
		Requirements:  []string{"Automated vulnerability scanning", "Compliance dashboard"},
		Constraints:   []string{"[Regulatory] SOC2 Type II required", "[Timeline] Q1 deadline", "[Budget] $100k max"},
		EdgeCases:     []string{"Total scanner failure during compliance audit", "False positive flood blocking deployment", "Zero-day disclosure mid-migration"},
		Stakeholders:  []string{"Existing Jira ticketing system", "AWS SecurityHub", "PagerDuty alerting"},
	}
	textWith := ProspectToMissionText(ctxEnriched)

	wordsWithout := len(strings.Fields(textWithout))
	wordsWith := len(strings.Fields(textWith))
	linesWithout := len(strings.Split(textWithout, "\n"))
	linesWith := len(strings.Split(textWith, "\n"))

	sectionsWithout := 0
	sectionsWith := 0
	for _, hdr := range []string{"Investigation of", "Implementation requirements:", "Constraints and sub-problems:", "Edge cases and failure scenarios:", "Stakeholders and existing integrations:"} {
		if strings.Contains(textWithout, hdr) {
			sectionsWithout++
		}
		if strings.Contains(textWith, hdr) {
			sectionsWith++
		}
	}

	fmt.Println("  Mission text comparison (without → with interview fields):")
	fmt.Println("  ┌─────────────────────┬──────────┬──────────┬────────────┐")
	fmt.Println("  │ Metric              │ Without  │   With   │   Delta    │")
	fmt.Println("  ├─────────────────────┼──────────┼──────────┼────────────┤")
	fmt.Printf("  │ Words               │ %8d │ %8d │ %+9d │\n", wordsWithout, wordsWith, wordsWith-wordsWithout)
	fmt.Printf("  │ Lines               │ %8d │ %8d │ %+9d │\n", linesWithout, linesWith, linesWith-linesWithout)
	fmt.Printf("  │ Sections            │ %8d │ %8d │ %+9d │\n", sectionsWithout, sectionsWith, sectionsWith-sectionsWithout)
	fmt.Println("  └─────────────────────┴──────────┴──────────┴────────────┘")
	fmt.Printf("  Text enrichment: +%.0f%% words, +%d sections\n",
		float64(wordsWith-wordsWithout)/float64(wordsWithout)*100,
		sectionsWith-sectionsWithout)

	// ═══════════════════════════════════════════════════════════════
	// Markdown Output Comparison
	// ═══════════════════════════════════════════════════════════════
	fmt.Println("\n── Output Richness ─────────────────────────────────────────────────")

	fullMarkdown := FormatRequirementsMarkdown(doc)
	mdWords := len(strings.Fields(fullMarkdown))
	mdLines := len(strings.Split(fullMarkdown, "\n"))
	mdVerifyLines := strings.Count(fullMarkdown, "**Verify**:")
	mdPhaseLines := strings.Count(fullMarkdown, "**Mode**:")

	fmt.Printf("  Full markdown output:              %d words, %d lines\n", mdWords, mdLines)
	fmt.Printf("  Verification criteria rendered:    %d lines containing **Verify**:\n", mdVerifyLines)
	fmt.Printf("  Phase modes rendered:              %d lines containing **Mode**:\n", mdPhaseLines)

	// ═══════════════════════════════════════════════════════════════
	// Summary
	// ═══════════════════════════════════════════════════════════════
	fmt.Println("\n╔══════════════════════════════════════════════════════════════════════╗")
	fmt.Println("║                         IMPROVEMENT SUMMARY                        ║")
	fmt.Println("╠══════════════════════════════════════════════════════════════════════╣")
	fmt.Printf("║  S1: Verification coverage:    %3.0f%% (%d/%d items)                   ║\n",
		coveragePct, verifiedItems, totalItems)
	fmt.Printf("║  S2: Delegation pruning:       %3.0f%% reduction (%d → %d items)        ║\n",
		float64(stdTotalItems-delTotalItems)/float64(stdTotalItems)*100, stdTotalItems, delTotalItems)
	fmt.Printf("║  S2: Done criteria per brief:  %.1f avg                               ║\n",
		func() float64 {
			if len(delDoc.Coordinates) == 0 {
				return 0
			}
			return float64(totalVerify) / float64(len(delDoc.Coordinates))
		}())
	fmt.Printf("║  S3: Phase classification:     %3.0f%% (%d/%d phases typed)              ║\n",
		typePct, phasesWithType, len(doc.Phases))
	fmt.Printf("║  S3: Phase guidance:           %3.0f%% (%d/%d phases guided)             ║\n",
		guidePct, phasesWithGuidance, len(doc.Phases))
	fmt.Printf("║  S4: Interview enrichment:     +%3.0f%% words, +%d sections              ║\n",
		float64(wordsWith-wordsWithout)/float64(wordsWithout)*100,
		sectionsWith-sectionsWithout)
	fmt.Println("╚══════════════════════════════════════════════════════════════════════╝")
}
