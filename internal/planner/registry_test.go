package planner

import (
	"strings"
	"testing"
)

// ---- Extraction tests ----

func TestBuildFeatureRegistry(t *testing.T) {
	services := makeMissionFixtures()
	reg := BuildFeatureRegistry(services, "tech")

	if len(reg.Tuples) == 0 {
		t.Fatal("got 0 tuples")
	}

	// Count by type
	typeCounts := make(map[AssetType]int)
	for _, tuple := range reg.Tuples {
		typeCounts[tuple.AssetType]++
	}

	// Should have CLI commands from both services
	if typeCounts[AssetCLICommand] == 0 {
		t.Error("expected cli_command tuples from installation snippets")
	}

	// Should have webhook events
	if typeCounts[AssetWebhookEvent] == 0 {
		t.Error("expected webhook_event tuples")
	}

	// Should have API endpoints
	if typeCounts[AssetAPIEndpoint] == 0 {
		t.Error("expected api_endpoint tuples")
	}

	// Should have use cases (2 tech for secure + 1 tech for risk)
	if typeCounts[AssetUseCase] != 3 {
		t.Errorf("expected 3 use_case tuples, got %d", typeCounts[AssetUseCase])
	}

	// Should have features from installation.local.features
	if typeCounts[AssetFeature] == 0 {
		t.Error("expected feature tuples from installation features")
	}

	// Verify ByService indices are consistent
	for svc, indices := range reg.ByService {
		for _, idx := range indices {
			if reg.Tuples[idx].Service != svc {
				t.Errorf("ByService[%q] index %d points to service %q", svc, idx, reg.Tuples[idx].Service)
			}
		}
	}

	// Verify ByType indices are consistent
	for at, indices := range reg.ByType {
		for _, idx := range indices {
			if reg.Tuples[idx].AssetType != at {
				t.Errorf("ByType[%q] index %d points to type %q", at, idx, reg.Tuples[idx].AssetType)
			}
		}
	}

	t.Logf("Registry: %d tuples (%d CLI, %d API, %d webhook, %d feature, %d usecase)",
		len(reg.Tuples), typeCounts[AssetCLICommand], typeCounts[AssetAPIEndpoint],
		typeCounts[AssetWebhookEvent], typeCounts[AssetFeature], typeCounts[AssetUseCase])
}

func TestBuildFeatureRegistry_Deduplication(t *testing.T) {
	// Two services with identical cloud deploy commands should be deduped
	services := []MissionService{
		{
			Key: "svc_a",
			Installation: MissionInstallation{
				Tech: MissionInstallPersona{
					Cloud: MissionInstallTarget{
						Snippet: "npx wrangler deploy -c wrangler.toml",
					},
				},
			},
		},
		{
			Key: "svc_b",
			Installation: MissionInstallation{
				Tech: MissionInstallPersona{
					Cloud: MissionInstallTarget{
						Snippet: "npx wrangler deploy -c wrangler.toml",
					},
				},
			},
		},
	}

	reg := BuildFeatureRegistry(services, "tech")
	cloudCount := len(reg.ByType[AssetCloudDeploy])
	if cloudCount != 1 {
		t.Errorf("expected 1 cloud_deploy (deduped), got %d", cloudCount)
	}
}

func TestBuildFeatureRegistry_FinanceLens(t *testing.T) {
	services := makeMissionFixtures()
	reg := BuildFeatureRegistry(services, "finance")

	// Finance use cases: secure has 1 finance use case, risk has 0
	ucCount := len(reg.ByType[AssetUseCase])
	if ucCount != 1 {
		t.Errorf("expected 1 finance use_case, got %d", ucCount)
	}
}

// ---- Scoring tests ----

func TestScoreFeaturesForCoordinate(t *testing.T) {
	services := makeMissionFixtures()
	reg := BuildFeatureRegistry(services, "tech")

	// Build a synthetic coordinate that favors "secure" service
	coord := DiscoveredCoordinate{
		CoordinateSpec: CoordinateSpec{Name: "test_coord"},
		ServiceWeights: []float64{0.9, 0.1}, // secure=0.9, risk=0.1
		ActionLoadings: []float64{0.8, 0.2}, // first action high, second low
	}

	svcIdx := map[string]int{"secure": 0, "risk": 1}
	actIdx := map[string]int{"scan": 0, "compute": 1}

	cf := ScoreFeaturesForCoordinate(reg, coord, svcIdx, actIdx, DefaultPlanConfig())

	if len(cf.Scored) == 0 {
		t.Fatal("no scored features")
	}

	// Top features should be from "secure" service
	topSvc := cf.Scored[0].Service
	if topSvc != "secure" {
		t.Errorf("expected top service to be secure, got %q", topSvc)
	}

	// Verify scores are sorted descending
	for i := 1; i < len(cf.Scored); i++ {
		if cf.Scored[i].Score > cf.Scored[i-1].Score {
			t.Errorf("scored features not sorted descending at index %d: %.4f > %.4f",
				i, cf.Scored[i].Score, cf.Scored[i-1].Score)
		}
	}

	// Verify score >= raw score (service weight + action bonus) due to rank gradient
	for _, sf := range cf.Scored {
		rawScore := round4(sf.ServiceWeight + sf.ActionBonus)
		if sf.Score < rawScore {
			t.Errorf("score for %q (%.4f) is less than raw score (%.4f)", sf.Identifier, sf.Score, rawScore)
		}
	}

	t.Logf("Scored %d features, top: %q (svc=%s, score=%.4f)",
		len(cf.Scored), cf.Scored[0].Identifier, cf.Scored[0].Service, cf.Scored[0].Score)
}

// ---- Pruning tests ----

func TestPruneByThreshold(t *testing.T) {
	cf := &CoordinateFeatures{
		CoordinateName: "test",
		Scored: []ScoredFeature{
			{FeatureTuple: FeatureTuple{AssetType: AssetCLICommand, Identifier: "a"}, Score: 0.50},
			{FeatureTuple: FeatureTuple{AssetType: AssetCLICommand, Identifier: "b"}, Score: 0.30},
			{FeatureTuple: FeatureTuple{AssetType: AssetAPIEndpoint, Identifier: "c"}, Score: 0.10},
			{FeatureTuple: FeatureTuple{AssetType: AssetWebhookEvent, Identifier: "d"}, Score: 0.05},
			{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "e"}, Score: 0.03},
			{FeatureTuple: FeatureTuple{AssetType: AssetUseCase, Identifier: "f"}, Score: 0.02},
		},
		ByType: map[AssetType][]ScoredFeature{
			AssetCLICommand:   {{Score: 0.50}, {Score: 0.30}},
			AssetAPIEndpoint:  {{Score: 0.10}},
			AssetWebhookEvent: {{Score: 0.05}},
			AssetFeature:      {{Score: 0.03}},
			AssetUseCase:      {{Score: 0.02}},
		},
	}

	PruneByThreshold(cf, 0.80)

	// Total = 1.00. 80% = 0.80. Cumulative: a=0.50, b=0.80 → cutoff at idx=2.
	// But must keep at least 1 per type. So webhook, feature, usecase must each have 1.
	if len(cf.Scored) < 2 {
		t.Errorf("expected at least 2 items from score threshold, got %d", len(cf.Scored))
	}

	// Check that every type that was originally present still has at least 1
	for at := range cf.ByType {
		if len(cf.ByType[at]) == 0 {
			t.Errorf("type %q lost all items after pruning", at)
		}
	}

	// All original types should be preserved
	originalTypes := []AssetType{AssetCLICommand, AssetAPIEndpoint, AssetWebhookEvent, AssetFeature, AssetUseCase}
	for _, at := range originalTypes {
		if _, ok := cf.ByType[at]; !ok {
			t.Errorf("type %q missing from ByType after pruning", at)
		}
	}

	t.Logf("After pruning: %d items", len(cf.Scored))
}

func TestPruneByThreshold_EmptyInput(t *testing.T) {
	cf := &CoordinateFeatures{ByType: make(map[AssetType][]ScoredFeature)}
	PruneByThreshold(cf, 0.80) // should not panic
	if len(cf.Scored) != 0 {
		t.Errorf("expected 0 items, got %d", len(cf.Scored))
	}
}

// ---- Naming tests ----

func TestNameCoordinateFromFeatures(t *testing.T) {
	cf := &CoordinateFeatures{
		ByType: map[AssetType][]ScoredFeature{
			AssetUseCase: {
				{FeatureTuple: FeatureTuple{Identifier: "Pre-Trade Risk Check"}, Score: 0.9},
			},
		},
		Scored: []ScoredFeature{
			{FeatureTuple: FeatureTuple{Service: "risk", Verb: "check"}, Score: 0.9},
		},
	}

	name := NameCoordinateFromFeatures(cf, "fallback")
	if name == "fallback" {
		t.Error("expected domain-specific name, got fallback")
	}
	// "Pre-Trade Risk Check" is 4 words → snake_case
	if name != "pre-trade_risk_check" {
		t.Errorf("expected 'pre-trade_risk_check', got %q", name)
	}
}

func TestNameCoordinateFromFeatures_LongTitle(t *testing.T) {
	cf := &CoordinateFeatures{
		ByType: map[AssetType][]ScoredFeature{
			AssetUseCase: {
				{FeatureTuple: FeatureTuple{Identifier: "Automated Client Portfolio Risk Reporting System"}, Score: 0.9},
			},
		},
		Scored: []ScoredFeature{
			{FeatureTuple: FeatureTuple{Service: "risk", Verb: "report"}, Score: 0.9},
		},
	}

	name := NameCoordinateFromFeatures(cf, "fallback")
	// >4 words → service + verb
	if name != "risk_report" {
		t.Errorf("expected 'risk_report', got %q", name)
	}
}

func TestNameCoordinateFromFeatures_NoUseCases(t *testing.T) {
	cf := &CoordinateFeatures{
		ByType: map[AssetType][]ScoredFeature{},
	}
	name := NameCoordinateFromFeatures(cf, "fallback")
	if name != "fallback" {
		t.Errorf("expected 'fallback', got %q", name)
	}
}

// ---- Parser tests ----

func TestParseCLISnippet(t *testing.T) {
	tests := []struct {
		input    string
		wantVerb string
	}{
		{"haiphen risk simulate --scenarios crash", "simulate"},
		{"haiphen secure scan --target ./package.json", "scan"},
		{"haiphen supply report --portfolio all", "report"},
		{"npm install @haiphen/sdk", "install"},
		{"npx wrangler deploy", "wrangler"},
	}

	for _, tc := range tests {
		verb, _ := parseCLISnippet(tc.input)
		if verb != tc.wantVerb {
			t.Errorf("parseCLISnippet(%q): verb=%q, want %q", tc.input, verb, tc.wantVerb)
		}
	}
}

func TestParseAPISnippet(t *testing.T) {
	tests := []struct {
		input     string
		wantVerb  string
		wantIdent string
	}{
		{
			"curl -X POST https://api.haiphen.io/v1/risk/simulate -H 'Authorization: Bearer $TOKEN'",
			"simulate",
			"POST /v1/risk/simulate",
		},
		{
			"curl -X GET https://api.haiphen.io/v1/secure/audit",
			"audit",
			"GET /v1/secure/audit",
		},
		{
			"curl -X POST https://api.haiphen.io/v1/supply/score?format=json",
			"score",
			"POST /v1/supply/score",
		},
	}

	for _, tc := range tests {
		verb, ident := parseAPISnippet(tc.input)
		if verb != tc.wantVerb {
			t.Errorf("parseAPISnippet(%q): verb=%q, want %q", tc.input, verb, tc.wantVerb)
		}
		if ident != tc.wantIdent {
			t.Errorf("parseAPISnippet(%q): ident=%q, want %q", tc.input, ident, tc.wantIdent)
		}
	}
}

func TestParseAPISnippet_NoMatch(t *testing.T) {
	verb, ident := parseAPISnippet("some random text without an endpoint")
	if verb != "" || ident != "" {
		t.Errorf("expected empty, got verb=%q ident=%q", verb, ident)
	}
}

// ---- Report formatting tests ----

func TestFormatFeatureReport(t *testing.T) {
	cf := &CoordinateFeatures{
		ByType: map[AssetType][]ScoredFeature{
			AssetCLICommand: {
				{FeatureTuple: FeatureTuple{Service: "risk", Identifier: "haiphen risk simulate --scenarios crash"}, Score: 0.87},
			},
			AssetAPIEndpoint: {
				{FeatureTuple: FeatureTuple{Service: "risk", Identifier: "POST /v1/risk/simulate"}, Score: 0.85},
			},
			AssetWebhookEvent: {
				{FeatureTuple: FeatureTuple{Service: "risk", Identifier: "risk.var_breach"}, Score: 0.70},
			},
			AssetFeature: {
				{FeatureTuple: FeatureTuple{Service: "risk", Identifier: "VaR computation"}, Score: 0.60},
			},
			AssetUseCase: {
				{FeatureTuple: FeatureTuple{Service: "risk", Identifier: "Pre-Trade Risk Check", Detail: "API-driven pre-trade risk check computes marginal VaR."}, Score: 0.90},
			},
		},
	}

	report := FormatFeatureReport(cf)

	// Check section headers
	for _, header := range []string{"CLI Commands", "API Endpoints", "Webhook Registrations", "Features to Build", "Acceptance Criteria"} {
		if !strings.Contains(report, header) {
			t.Errorf("report missing section header %q", header)
		}
	}

	// Check checkbox format
	if !strings.Contains(report, "- [ ] `haiphen risk simulate") {
		t.Error("report missing CLI command checkbox")
	}
	if !strings.Contains(report, "- [ ] `POST /v1/risk/simulate`") {
		t.Error("report missing API endpoint checkbox")
	}
	if !strings.Contains(report, "score=") {
		t.Error("report missing score annotations")
	}

	// Acceptance criteria should use bold title format, not checkboxes
	if !strings.Contains(report, "**Pre-Trade Risk Check**") {
		t.Error("report missing acceptance criteria bold title")
	}

	t.Logf("Report:\n%s", report)
}

// ---- Fix 3: Score Differentiation tests ----

func TestScoreDifferentiation(t *testing.T) {
	// 5 items with identical raw scores should get distinct final scores
	reg := &FeatureRegistry{
		Tuples: []FeatureTuple{
			{Service: "svc", AssetType: AssetFeature, Identifier: "a", Verb: "do"},
			{Service: "svc", AssetType: AssetFeature, Identifier: "b", Verb: "do"},
			{Service: "svc", AssetType: AssetFeature, Identifier: "c", Verb: "do"},
			{Service: "svc", AssetType: AssetFeature, Identifier: "d", Verb: "do"},
			{Service: "svc", AssetType: AssetFeature, Identifier: "e", Verb: "do"},
		},
	}

	coord := DiscoveredCoordinate{
		CoordinateSpec: CoordinateSpec{Name: "flat_coord"},
		ServiceWeights: []float64{1.0},
		ActionLoadings: []float64{0.5},
	}
	svcIdx := map[string]int{"svc": 0}
	actIdx := map[string]int{"do": 0}

	cf := ScoreFeaturesForCoordinate(reg, coord, svcIdx, actIdx, DefaultPlanConfig())

	if len(cf.Scored) != 5 {
		t.Fatalf("expected 5 scored items, got %d", len(cf.Scored))
	}

	// All scores should be distinct
	seen := make(map[float64]bool)
	for _, sf := range cf.Scored {
		if seen[sf.Score] {
			t.Errorf("duplicate score %.4f — rank gradient failed to differentiate", sf.Score)
		}
		seen[sf.Score] = true
	}

	// Scores should still be sorted descending
	for i := 1; i < len(cf.Scored); i++ {
		if cf.Scored[i].Score > cf.Scored[i-1].Score {
			t.Errorf("scores not descending at index %d: %.4f > %.4f",
				i, cf.Scored[i].Score, cf.Scored[i-1].Score)
		}
	}

	t.Logf("Scores after gradient: %v", func() []float64 {
		s := make([]float64, len(cf.Scored))
		for i, sf := range cf.Scored {
			s[i] = sf.Score
		}
		return s
	}())
}

// ---- Fix 2: Exclusive Feature Assignment tests ----

func TestAssignFeaturesExclusively(t *testing.T) {
	// 3 coords sharing 5 tuples — each tuple should end up in exactly 1 coord
	shared := []ScoredFeature{
		{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "f1"}, Score: 0.9},
		{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "f2"}, Score: 0.8},
		{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "f3"}, Score: 0.7},
		{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "f4"}, Score: 0.6},
		{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "f5"}, Score: 0.5},
	}

	coordFeatures := map[string]*CoordinateFeatures{
		"coord_a": {
			CoordinateName: "coord_a",
			Scored: []ScoredFeature{
				{FeatureTuple: shared[0].FeatureTuple, Score: 0.9}, // f1 highest here
				{FeatureTuple: shared[1].FeatureTuple, Score: 0.5},
				{FeatureTuple: shared[2].FeatureTuple, Score: 0.3},
			},
			ByType: map[AssetType][]ScoredFeature{AssetFeature: {{Score: 0.9}, {Score: 0.5}, {Score: 0.3}}},
		},
		"coord_b": {
			CoordinateName: "coord_b",
			Scored: []ScoredFeature{
				{FeatureTuple: shared[1].FeatureTuple, Score: 0.8}, // f2 highest here
				{FeatureTuple: shared[2].FeatureTuple, Score: 0.7}, // f3 highest here
				{FeatureTuple: shared[3].FeatureTuple, Score: 0.4},
			},
			ByType: map[AssetType][]ScoredFeature{AssetFeature: {{Score: 0.8}, {Score: 0.7}, {Score: 0.4}}},
		},
		"coord_c": {
			CoordinateName: "coord_c",
			Scored: []ScoredFeature{
				{FeatureTuple: shared[3].FeatureTuple, Score: 0.6}, // f4 highest here
				{FeatureTuple: shared[4].FeatureTuple, Score: 0.5}, // f5 highest here
			},
			ByType: map[AssetType][]ScoredFeature{AssetFeature: {{Score: 0.6}, {Score: 0.5}}},
		},
	}

	AssignFeaturesExclusively(coordFeatures)

	// Verify no tuple appears in more than one coordinate
	allIdentifiers := make(map[string]int) // identifier → count
	for _, cf := range coordFeatures {
		for _, sf := range cf.Scored {
			allIdentifiers[sf.Identifier]++
		}
	}
	for ident, count := range allIdentifiers {
		if count > 1 {
			t.Errorf("tuple %q appears in %d coordinates (should be 1)", ident, count)
		}
	}

	// f1 should be in coord_a (score 0.9 > others)
	found := false
	for _, sf := range coordFeatures["coord_a"].Scored {
		if sf.Identifier == "f1" {
			found = true
		}
	}
	if !found {
		t.Error("f1 should be assigned to coord_a (highest score)")
	}

	// f2 should be in coord_b (score 0.8 > 0.5 in coord_a)
	found = false
	for _, sf := range coordFeatures["coord_b"].Scored {
		if sf.Identifier == "f2" {
			found = true
		}
	}
	if !found {
		t.Error("f2 should be assigned to coord_b (highest score)")
	}

	t.Logf("After exclusive assignment: coord_a=%d, coord_b=%d, coord_c=%d",
		len(coordFeatures["coord_a"].Scored),
		len(coordFeatures["coord_b"].Scored),
		len(coordFeatures["coord_c"].Scored))
}

func TestAssignFeaturesExclusively_TieBreaking(t *testing.T) {
	// Two coords with equal scores for a tuple — should go to the one with fewer items
	coordFeatures := map[string]*CoordinateFeatures{
		"big": {
			CoordinateName: "big",
			Scored: []ScoredFeature{
				{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "unique1"}, Score: 0.9},
				{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "unique2"}, Score: 0.8},
				{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "shared"}, Score: 0.5},
			},
			ByType: map[AssetType][]ScoredFeature{AssetFeature: {{Score: 0.9}, {Score: 0.8}, {Score: 0.5}}},
		},
		"small": {
			CoordinateName: "small",
			Scored: []ScoredFeature{
				{FeatureTuple: FeatureTuple{AssetType: AssetFeature, Identifier: "shared"}, Score: 0.5},
			},
			ByType: map[AssetType][]ScoredFeature{AssetFeature: {{Score: 0.5}}},
		},
	}

	AssignFeaturesExclusively(coordFeatures)

	// "shared" has equal score in both, but "small" has fewer items → should go to small
	found := false
	for _, sf := range coordFeatures["small"].Scored {
		if sf.Identifier == "shared" {
			found = true
		}
	}
	if !found {
		t.Error("'shared' should go to 'small' coord (tie-break by fewer items)")
	}
}

// ---- Fix 1: Coordinate Name Deduplication tests ----

func TestDeduplicateCoordinateNames(t *testing.T) {
	coordFeatures := map[string]*CoordinateFeatures{
		"coord_a": {
			CoordinateName: "coord_a",
			DisplayName:    "platform_tap",
			Scored: []ScoredFeature{
				{FeatureTuple: FeatureTuple{Service: "risk"}, Score: 0.9},
			},
		},
		"coord_b": {
			CoordinateName: "coord_b",
			DisplayName:    "platform_tap",
			Scored: []ScoredFeature{
				{FeatureTuple: FeatureTuple{Service: "secure"}, Score: 0.8},
			},
		},
		"coord_c": {
			CoordinateName: "coord_c",
			DisplayName:    "data_ingest",
			Scored: []ScoredFeature{
				{FeatureTuple: FeatureTuple{Service: "supply"}, Score: 0.7},
			},
		},
	}

	DeduplicateCoordinateNames(coordFeatures)

	// coord_a and coord_b had the same name — should now be different
	nameA := coordFeatures["coord_a"].DisplayName
	nameB := coordFeatures["coord_b"].DisplayName
	nameC := coordFeatures["coord_c"].DisplayName

	if nameA == nameB {
		t.Errorf("coord_a and coord_b still have same name: %q", nameA)
	}

	// coord_c should be unchanged
	if nameC != "data_ingest" {
		t.Errorf("coord_c name changed unexpectedly: %q", nameC)
	}

	// Disambiguated names should contain service suffix
	if !strings.Contains(nameA, "risk") {
		t.Errorf("coord_a name %q should contain service 'risk'", nameA)
	}
	if !strings.Contains(nameB, "secure") {
		t.Errorf("coord_b name %q should contain service 'secure'", nameB)
	}

	t.Logf("Names: coord_a=%q, coord_b=%q, coord_c=%q", nameA, nameB, nameC)
}

func TestDeduplicateCoordinateNames_NoCollision(t *testing.T) {
	coordFeatures := map[string]*CoordinateFeatures{
		"coord_a": {DisplayName: "alpha"},
		"coord_b": {DisplayName: "beta"},
		"coord_c": {DisplayName: "gamma"},
	}

	DeduplicateCoordinateNames(coordFeatures)

	if coordFeatures["coord_a"].DisplayName != "alpha" {
		t.Error("alpha name should be unchanged")
	}
	if coordFeatures["coord_b"].DisplayName != "beta" {
		t.Error("beta name should be unchanged")
	}
	if coordFeatures["coord_c"].DisplayName != "gamma" {
		t.Error("gamma name should be unchanged")
	}
}

func TestDeduplicateCoordinateNames_SameServiceCollision(t *testing.T) {
	// Both coords have same name AND same top service — should get _N suffix
	coordFeatures := map[string]*CoordinateFeatures{
		"coord_a": {
			CoordinateName: "coord_a",
			DisplayName:    "platform_tap",
			Scored: []ScoredFeature{
				{FeatureTuple: FeatureTuple{Service: "risk"}, Score: 0.9},
			},
		},
		"coord_b": {
			CoordinateName: "coord_b",
			DisplayName:    "platform_tap",
			Scored: []ScoredFeature{
				{FeatureTuple: FeatureTuple{Service: "risk"}, Score: 0.8},
			},
		},
	}

	DeduplicateCoordinateNames(coordFeatures)

	nameA := coordFeatures["coord_a"].DisplayName
	nameB := coordFeatures["coord_b"].DisplayName

	if nameA == nameB {
		t.Errorf("same-service collision not resolved: both %q", nameA)
	}

	t.Logf("Names: coord_a=%q, coord_b=%q", nameA, nameB)
}

// ---- E2E test ----

func TestE2E_MissionWithRegistry(t *testing.T) {
	services := makeMissionFixtures()
	config := DefaultPlanConfig()
	config.Name = "registry-test"

	result := RunMissionPipeline(services, "tech", config)
	if result == nil {
		t.Fatal("RunMissionPipeline returned nil")
	}

	// Registry should be populated when discovered coordinates exist
	if len(result.DiscoveredCoordinates) > 0 {
		if result.FeatureRegistry == nil {
			t.Error("FeatureRegistry is nil despite DiscoveredCoordinates being present")
		} else if len(result.FeatureRegistry.Tuples) == 0 {
			t.Error("FeatureRegistry has 0 tuples")
		}

		if result.CoordinateFeatures == nil {
			t.Error("CoordinateFeatures is nil")
		} else {
			// Verify no cross-coord feature duplication (Fix 2)
			allIdents := make(map[string]int)
			for _, dc := range result.DiscoveredCoordinates {
				cf, ok := result.CoordinateFeatures[dc.Name]
				if !ok {
					t.Errorf("no CoordinateFeatures for coordinate %q", dc.Name)
					continue
				}
				if len(cf.Scored) == 0 {
					t.Logf("coordinate %q has 0 scored features (may be expected for diffuse coords)", dc.Name)
				}
				if cf.DisplayName == "" {
					t.Errorf("coordinate %q has empty DisplayName", dc.Name)
				}
				for _, sf := range cf.Scored {
					key := string(sf.AssetType) + "|" + sf.Identifier
					allIdents[key]++
				}
				t.Logf("  %q → DisplayName=%q, %d scored features",
					dc.Name, cf.DisplayName, len(cf.Scored))
			}

			// No tuple should appear in more than one coordinate
			for ident, count := range allIdents {
				if count > 1 {
					t.Errorf("cross-coord duplication: %q appears in %d coordinates", ident, count)
				}
			}

			// Verify no duplicate DisplayNames (Fix 1)
			nameSet := make(map[string]int)
			for _, dc := range result.DiscoveredCoordinates {
				cf := result.CoordinateFeatures[dc.Name]
				if cf != nil {
					nameSet[cf.DisplayName]++
				}
			}
			for name, count := range nameSet {
				if count > 1 {
					t.Errorf("duplicate DisplayName %q across %d coordinates", name, count)
				}
			}
		}
	} else {
		t.Log("No discovered coordinates (service mode) — registry path not exercised")
	}
}

// ---- Perturbative test suite ----

// perturbFixtures clones makeMissionFixtures() and applies a mutation function.
func perturbFixtures(mutate func([]MissionService)) []MissionService {
	base := makeMissionFixtures()
	mutate(base)
	return base
}

// runBaselinePipeline runs the mission pipeline on unperturbed fixtures.
func runBaselinePipeline() *PlanResult {
	services := makeMissionFixtures()
	config := DefaultPlanConfig()
	config.Name = "baseline"
	config.TensorSpread.Enabled = false // disable for perturbative stability tests
	return RunMissionPipeline(services, "tech", config)
}

// coordinateDisplayNames extracts the set of DisplayNames from CoordinateFeatures.
func coordinateDisplayNames(cf map[string]*CoordinateFeatures) map[string]bool {
	names := make(map[string]bool)
	for _, c := range cf {
		if c.DisplayName != "" {
			names[c.DisplayName] = true
		}
	}
	return names
}

// coordinateSetSimilarity computes Jaccard similarity between two sets of
// coordinate DisplayNames. Returns 0.0–1.0.
func coordinateSetSimilarity(a, b map[string]*CoordinateFeatures) float64 {
	setA := coordinateDisplayNames(a)
	setB := coordinateDisplayNames(b)

	if len(setA) == 0 && len(setB) == 0 {
		return 1.0
	}

	inter := 0
	for name := range setA {
		if setB[name] {
			inter++
		}
	}
	union := len(setA) + len(setB) - inter
	if union == 0 {
		return 1.0
	}
	return float64(inter) / float64(union)
}

// featureIdentifiers extracts the set of feature identifiers from a CoordinateFeatures.
func featureIdentifiers(cf *CoordinateFeatures) map[string]bool {
	ids := make(map[string]bool)
	for _, sf := range cf.Scored {
		ids[sf.Identifier] = true
	}
	return ids
}

// featureOverlapByCoord computes the average Jaccard overlap of feature sets
// between matched coordinates (by DisplayName) in two results.
func featureOverlapByCoord(a, b map[string]*CoordinateFeatures) float64 {
	// Build displayName → *CoordinateFeatures maps
	aByName := make(map[string]*CoordinateFeatures)
	for _, cf := range a {
		aByName[cf.DisplayName] = cf
	}

	matched := 0
	totalOverlap := 0.0
	for _, cfB := range b {
		if cfA, ok := aByName[cfB.DisplayName]; ok {
			idsA := featureIdentifiers(cfA)
			idsB := featureIdentifiers(cfB)

			inter := 0
			for id := range idsA {
				if idsB[id] {
					inter++
				}
			}
			union := len(idsA) + len(idsB) - inter
			if union > 0 {
				totalOverlap += float64(inter) / float64(union)
			}
			matched++
		}
	}
	if matched == 0 {
		return 0
	}
	return totalOverlap / float64(matched)
}

func TestPerturbative_SynonymSubstitution(t *testing.T) {
	baseline := runBaselinePipeline()
	if baseline.CoordinateFeatures == nil || len(baseline.CoordinateFeatures) == 0 {
		t.Skip("no discovered coordinates in baseline — Tucker path not exercised")
	}

	perturbed := perturbFixtures(func(services []MissionService) {
		// Mutate use case titles/solutions with synonyms
		for i := range services {
			for j := range services[i].UseCases.Tech {
				uc := &services[i].UseCases.Tech[j]
				uc.Title = strings.ReplaceAll(uc.Title, "Security", "Protection")
				uc.Title = strings.ReplaceAll(uc.Title, "Audit", "Analysis")
				uc.Solution = strings.ReplaceAll(uc.Solution, "vulnerability", "security flaw")
				uc.Solution = strings.ReplaceAll(uc.Solution, "scanning", "analysis")
				uc.Solution = strings.ReplaceAll(uc.Solution, "compliance", "regulatory adherence")
			}
			// Also mutate lens text
			services[i].Tech.Solution = strings.ReplaceAll(services[i].Tech.Solution, "scanning", "analysis")
		}
	})

	config := DefaultPlanConfig()
	config.Name = "synonym-perturbed"
	config.TensorSpread.Enabled = false // disable for perturbative stability tests
	perturbedResult := RunMissionPipeline(perturbed, "tech", config)

	if perturbedResult.CoordinateFeatures == nil {
		t.Skip("perturbed run produced no discovered coordinates")
	}

	sim := coordinateSetSimilarity(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	t.Logf("Synonym substitution: coordinate name similarity = %.2f", sim)
	t.Logf("  Baseline coords: %v", coordinateDisplayNames(baseline.CoordinateFeatures))
	t.Logf("  Perturbed coords: %v", coordinateDisplayNames(perturbedResult.CoordinateFeatures))

	// Structural check: coordinate count should be preserved (±1)
	baseCount := len(baseline.CoordinateFeatures)
	pertCount := len(perturbedResult.CoordinateFeatures)
	diff := baseCount - pertCount
	if diff < 0 {
		diff = -diff
	}
	if diff > 1 {
		t.Errorf("coordinate count diverged by %d (baseline=%d, perturbed=%d)", diff, baseCount, pertCount)
	}

	// Name-based Jaccard is expected to be low (~0.33) because synonyms change
	// use case titles which feed into coordinate naming. This documents the
	// known paraphrase sensitivity as a regression baseline.
	// If we later add soft verb canonicalization, this threshold should increase.
	if sim < 0.2 {
		t.Errorf("coordinate name similarity %.2f < 0.2 — structural breakdown", sim)
	}
	t.Logf("  Coordinate count preserved: baseline=%d, perturbed=%d", baseCount, pertCount)
}

func TestPerturbative_UseCaseReordering(t *testing.T) {
	baseline := runBaselinePipeline()
	if baseline.CoordinateFeatures == nil || len(baseline.CoordinateFeatures) == 0 {
		t.Skip("no discovered coordinates in baseline")
	}

	perturbed := perturbFixtures(func(services []MissionService) {
		// Swap use case order within each service
		for i := range services {
			ucs := services[i].UseCases.Tech
			if len(ucs) >= 2 {
				ucs[0], ucs[len(ucs)-1] = ucs[len(ucs)-1], ucs[0]
			}
		}
	})

	config := DefaultPlanConfig()
	config.Name = "reorder-perturbed"
	config.TensorSpread.Enabled = false // disable for perturbative stability tests
	perturbedResult := RunMissionPipeline(perturbed, "tech", config)

	if perturbedResult.CoordinateFeatures == nil {
		t.Skip("perturbed run produced no discovered coordinates")
	}

	sim := coordinateSetSimilarity(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	t.Logf("Use case reordering: coordinate similarity = %.2f", sim)

	// Reordering shouldn't change the output much
	if sim < 0.6 {
		t.Errorf("coordinate similarity %.2f < 0.6 — pipeline sensitive to use case ordering", sim)
	}

	overlap := featureOverlapByCoord(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	t.Logf("  Feature overlap on matched coords: %.2f", overlap)
}

func TestPerturbative_NoiseInjection(t *testing.T) {
	baseline := runBaselinePipeline()
	if baseline.CoordinateFeatures == nil || len(baseline.CoordinateFeatures) == 0 {
		t.Skip("no discovered coordinates in baseline")
	}

	perturbed := perturbFixtures(func(services []MissionService) {
		// Add 2 garbage use cases per service
		for i := range services {
			services[i].UseCases.Tech = append(services[i].UseCases.Tech,
				MissionUseCase{
					Title:    "Lorem Ipsum Dolor Sit Amet",
					Problem:  "Placeholder problem that means nothing.",
					Solution: "Apply random transformations to arbitrary data streams.",
				},
				MissionUseCase{
					Title:    "Quantum Blockchain Synergy",
					Problem:  "Need to leverage quantum blockchain for synergistic outcomes.",
					Solution: "Deploy quantum-entangled microservices with blockchain consensus.",
				},
			)
		}
	})

	config := DefaultPlanConfig()
	config.Name = "noise-perturbed"
	config.TensorSpread.Enabled = false // disable for perturbative stability tests
	perturbedResult := RunMissionPipeline(perturbed, "tech", config)

	if perturbedResult.CoordinateFeatures == nil {
		t.Skip("perturbed run produced no discovered coordinates")
	}

	sim := coordinateSetSimilarity(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	baseCount := len(baseline.CoordinateFeatures)
	pertCount := len(perturbedResult.CoordinateFeatures)

	t.Logf("Noise injection: coordinate name similarity = %.2f", sim)
	t.Logf("  Baseline: %d coords, Perturbed: %d coords", baseCount, pertCount)

	// Noise may create extra coordinates but should not collapse existing ones.
	// Perturbed should have >= baseline coords (noise adds signal, doesn't remove it).
	if pertCount < baseCount-1 {
		t.Errorf("noise collapsed coordinates: baseline=%d, perturbed=%d", baseCount, pertCount)
	}

	// At least some baseline coordinate names should survive
	if sim == 0 && baseCount > 0 && pertCount > 0 {
		t.Errorf("zero coordinate name overlap — noise completely displaced all real coordinates")
	}
}

func TestPerturbative_ServiceRenaming(t *testing.T) {
	baseline := runBaselinePipeline()
	if baseline.CoordinateFeatures == nil || len(baseline.CoordinateFeatures) == 0 {
		t.Skip("no discovered coordinates in baseline")
	}

	perturbed := perturbFixtures(func(services []MissionService) {
		// Rename services
		for i := range services {
			switch services[i].Key {
			case "secure":
				services[i].Key = "security"
				services[i].ServiceID = "haiphen_security"
			case "risk":
				services[i].Key = "risk_engine"
				services[i].ServiceID = "haiphen_risk_engine"
			}
		}
	})

	config := DefaultPlanConfig()
	config.Name = "rename-perturbed"
	config.TensorSpread.Enabled = false // disable for perturbative stability tests
	perturbedResult := RunMissionPipeline(perturbed, "tech", config)

	if perturbedResult.CoordinateFeatures == nil {
		t.Skip("perturbed run produced no discovered coordinates")
	}

	// Coordinate names will differ (service names feed into naming),
	// so instead compare structural properties
	baselineCoordCount := len(baseline.CoordinateFeatures)
	perturbedCoordCount := len(perturbedResult.CoordinateFeatures)

	t.Logf("Service renaming: baseline=%d coords, perturbed=%d coords",
		baselineCoordCount, perturbedCoordCount)

	// Structure should be preserved: same number of coords (±1)
	diff := baselineCoordCount - perturbedCoordCount
	if diff < 0 {
		diff = -diff
	}
	if diff > 1 {
		t.Errorf("coordinate count diverged by %d (baseline=%d, perturbed=%d)",
			diff, baselineCoordCount, perturbedCoordCount)
	}

	// Feature type distribution should be similar
	baselineTypeCounts := make(map[AssetType]int)
	perturbedTypeCounts := make(map[AssetType]int)
	for _, cf := range baseline.CoordinateFeatures {
		for _, sf := range cf.Scored {
			baselineTypeCounts[sf.AssetType]++
		}
	}
	for _, cf := range perturbedResult.CoordinateFeatures {
		for _, sf := range cf.Scored {
			perturbedTypeCounts[sf.AssetType]++
		}
	}

	for at, baseCount := range baselineTypeCounts {
		pertCount := perturbedTypeCounts[at]
		if baseCount == 0 {
			continue
		}
		ratio := float64(pertCount) / float64(baseCount)
		if ratio < 0.5 || ratio > 2.0 {
			t.Errorf("type %q count diverged: baseline=%d, perturbed=%d (ratio=%.2f)",
				at, baseCount, pertCount, ratio)
		}
	}

	sim := coordinateSetSimilarity(baseline.CoordinateFeatures, perturbedResult.CoordinateFeatures)
	t.Logf("  Coordinate name similarity: %.2f (expected low due to renamed services)", sim)
}
