package planner

import (
	"fmt"
	"testing"
)

func TestWhyRiskProspectMissing(t *testing.T) {
	// What does risk produce?
	riskText := `analyze entity profiles into risk factors
compute risk factors into VaR estimates
aggregate VaR estimates into portfolio risk
generate portfolio risk into risk report`
	riskTriples := ExtractTriples(riskText, "risk")
	fmt.Println("=== Risk outputs ===")
	for _, tr := range riskTriples.Triples {
		if tr.Output != "" {
			fmt.Printf("  produces: %q\n", tr.Output)
		}
	}

	// What does prospect consume?
	prospectText := `aggregate risk report from risk engine`
	prospectTriples := ExtractTriples(prospectText, "prospect")
	fmt.Println("=== Prospect inputs ===")
	for _, tr := range prospectTriples.Triples {
		if tr.Input != "" {
			fmt.Printf("  consumes: %q\n", tr.Input)
		}
	}
}
