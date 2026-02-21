package planner

import (
	"fmt"
	"testing"
)

func TestProspectTriples(t *testing.T) {
	text := `aggregate security report from secure engine
aggregate topology map from network engine
aggregate knowledge base from graph engine
aggregate risk report from risk engine
aggregate root causes from causal engine
aggregate concentration metrics from supply engine
deliver unified analysis into prospect report
`
	ts := ExtractTriples(text, "prospect")
	fmt.Println("=== Prospect triples ===")
	for i, tr := range ts.Triples {
		fmt.Printf("  [%d] (%s) --[%s]--> (%s)\n", i, tr.Input, tr.Action, tr.Output)
	}
	fmt.Printf("  Objects: %v\n", ts.Objects)
}

func TestFullPipelineAfterFix(t *testing.T) {
	text := `graph:
extract entities from SEC filings
enrich entities into entity profiles
map entity profiles into relationship graph
store relationship graph in knowledge base

risk:
analyze entity profiles into risk factors
compute risk factors into VaR estimates
aggregate VaR estimates into portfolio risk
generate portfolio risk into risk report

causal:
correlate entity profiles into event sequences
analyze event sequences into causal DAG
evaluate causal DAG into root causes

secure:
fetch CVE feeds from NVD database
extract vulnerabilities from CVE feeds
analyze vulnerabilities into risk assessments
score risk assessments into severity rankings
store severity rankings in security report

supply:
ingest dependency manifests from package registries
analyze dependency manifests into supply chain graph
score supply chain graph into concentration metrics

prospect:
aggregate security report from secure engine
aggregate knowledge base from graph engine
aggregate risk report from risk engine
aggregate root causes from causal engine
aggregate concentration metrics from supply engine
deliver unified analysis into prospect report
`

	config := DefaultPlanConfig()
	config.Name = "haiphen-after-fix"
	result := RunPipeline(text, config)

	fmt.Println("=== Coordinates ===")
	for _, c := range result.Coordinates {
		fmt.Printf("  %-12s  mass=%.2f  damp=%.2f\n", c.Name, c.Mass, c.Damping)
	}

	deps, _ := result.ProblemSpec["dependencies"].([]map[string]any)
	fmt.Printf("\n=== Dependencies (%d) ===\n", len(deps))
	for _, d := range deps {
		hard := ""
		if d["hard"].(bool) {
			hard = " [HARD]"
		}
		fmt.Printf("  %s → %s  (strength=%.0f)%s\n", d["from"], d["to"], d["strength"], hard)
	}

	coups, _ := result.ProblemSpec["couplings"].([]map[string]any)
	fmt.Printf("\n=== Couplings (%d) ===\n", len(coups))
	for _, c := range coups {
		fmt.Printf("  %s: %v  (strength=%.1f)\n", c["type"], c["coordinates"], c["strength"])
	}
}
