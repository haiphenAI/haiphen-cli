package planner

import (
	"testing"
)

// stubVerbs implements VerbEmbedding for testing with explicit similarity map.
type stubVerbs struct {
	sims map[[2]string]float64
}

func (s *stubVerbs) Similarity(v1, v2 string) float64 {
	if sim, ok := s.sims[[2]string{v1, v2}]; ok {
		return sim
	}
	if sim, ok := s.sims[[2]string{v2, v1}]; ok {
		return sim
	}
	return 0
}

func (s *stubVerbs) BestCanon(verb string, minSim float64) (string, float64) {
	return "", 0
}

func (s *stubVerbs) Dimension() int { return 2 }

// stubObjects implements ObjectSimilarity for testing.
type stubObjects struct {
	sims map[[2]string]float64
}

func (s *stubObjects) Similarity(o1, o2 string) float64 {
	if sim, ok := s.sims[[2]string{o1, o2}]; ok {
		return sim
	}
	if sim, ok := s.sims[[2]string{o2, o1}]; ok {
		return sim
	}
	return 0
}

func (s *stubObjects) BestCluster(obj string, minSim float64) (string, float64) {
	return "", 0
}

func TestSpreadDisabled(t *testing.T) {
	tensor := &Tensor3{
		Data:     []float64{1, 0, 0, 0},
		DimS:     1,
		DimA:     2,
		DimO:     2,
		Services: []string{"svc"},
		Actions:  []string{"fetch", "store"},
		Objects:  []string{"data", "db"},
	}

	cfg := DefaultSpreadConfig()
	cfg.Enabled = false

	result := SpreadTensorConfidence(tensor, &stubVerbs{}, &stubObjects{}, cfg)
	if result != tensor {
		t.Error("Expected same pointer when spreading is disabled")
	}
}

func TestSpreadNilTensor(t *testing.T) {
	cfg := DefaultSpreadConfig()
	result := SpreadTensorConfidence(nil, &stubVerbs{}, &stubObjects{}, cfg)
	if result != nil {
		t.Error("Expected nil result for nil input")
	}
}

func TestSpreadZeroTensor(t *testing.T) {
	tensor := &Tensor3{
		Data:     []float64{0, 0, 0, 0, 0, 0},
		DimS:     1,
		DimA:     2,
		DimO:     3,
		Services: []string{"svc"},
		Actions:  []string{"fetch", "store"},
		Objects:  []string{"a", "b", "c"},
	}
	cfg := DefaultSpreadConfig()
	result := SpreadTensorConfidence(tensor, &stubVerbs{}, &stubObjects{}, cfg)

	for i, v := range result.Data {
		if v != 0 {
			t.Errorf("Expected zero at index %d, got %f", i, v)
		}
	}
}

func TestSpreadSingleCell(t *testing.T) {
	// 1 service, 3 actions, 2 objects
	// T[0, 0, 0] = 1.0 (svc, fetch, data)
	tensor := &Tensor3{
		Data:     []float64{1, 0, 0, 0, 0, 0},
		DimS:     1,
		DimA:     3,
		DimO:     2,
		Services: []string{"svc"},
		Actions:  []string{"fetch", "ingest", "store"},
		Objects:  []string{"data", "db"},
	}

	verbs := &stubVerbs{sims: map[[2]string]float64{
		{"fetch", "ingest"}: 0.8,  // above threshold
		{"fetch", "store"}:  0.2,  // below threshold
		{"ingest", "store"}: 0.1,  // below threshold
	}}

	objects := &stubObjects{sims: map[[2]string]float64{
		{"data", "db"}: 0.5, // above threshold
	}}

	cfg := SpreadConfig{
		Enabled:     true,
		VerbMinSim:  0.4,
		ObjMinSim:   0.3,
		SpreadDecay: 0.5,
	}

	result := SpreadTensorConfidence(tensor, verbs, objects, cfg)

	// Original cell preserved
	if result.Data[0] != 1.0 {
		t.Errorf("Original cell: expected 1.0, got %f", result.Data[0])
	}

	// Action spread: T[0, 1, 0] (svc, ingest, data) = 1.0 * 0.8 * 0.5 = 0.4
	idx_ingest_data := 0*3*2 + 1*2 + 0
	expected := 1.0 * 0.8 * 0.5
	if abs(result.Data[idx_ingest_data]-expected) > 1e-9 {
		t.Errorf("Action spread to (ingest, data): expected %f, got %f", expected, result.Data[idx_ingest_data])
	}

	// Object spread: T[0, 0, 1] (svc, fetch, db) = 1.0 * 0.5 * 0.5 = 0.25
	idx_fetch_db := 0*3*2 + 0*2 + 1
	expected = 1.0 * 0.5 * 0.5
	if abs(result.Data[idx_fetch_db]-expected) > 1e-9 {
		t.Errorf("Object spread to (fetch, db): expected %f, got %f", expected, result.Data[idx_fetch_db])
	}

	// No spread to (store, *) since fetch-store sim = 0.2 < threshold
	idx_store_data := 0*3*2 + 2*2 + 0
	if result.Data[idx_store_data] != 0 {
		t.Errorf("Should not spread to store (below threshold), got %f", result.Data[idx_store_data])
	}
}

func TestSpreadServiceIsolation(t *testing.T) {
	// 2 services, 2 actions, 1 object
	// T[0, 0, 0] = 1.0 (svc1, fetch, data)
	// T[1, *, *] = 0   (svc2 is empty)
	tensor := &Tensor3{
		Data:     []float64{1, 0, 0, 0},
		DimS:     2,
		DimA:     2,
		DimO:     1,
		Services: []string{"svc1", "svc2"},
		Actions:  []string{"fetch", "ingest"},
		Objects:  []string{"data"},
	}

	verbs := &stubVerbs{sims: map[[2]string]float64{
		{"fetch", "ingest"}: 0.9,
	}}

	cfg := SpreadConfig{
		Enabled:     true,
		VerbMinSim:  0.4,
		ObjMinSim:   0.3,
		SpreadDecay: 0.5,
	}

	result := SpreadTensorConfidence(tensor, verbs, &stubObjects{}, cfg)

	// svc1 should have spread: T[0, 1, 0] = 1.0 * 0.9 * 0.5 = 0.45
	idx_svc1_ingest := 0*2*1 + 1*1 + 0
	if abs(result.Data[idx_svc1_ingest]-0.45) > 1e-9 {
		t.Errorf("svc1 spread: expected 0.45, got %f", result.Data[idx_svc1_ingest])
	}

	// svc2 should remain zero — spreading does NOT cross services
	idx_svc2_fetch := 1*2*1 + 0*1 + 0
	if result.Data[idx_svc2_fetch] != 0 {
		t.Errorf("svc2 should be zero (service isolation), got %f", result.Data[idx_svc2_fetch])
	}
	idx_svc2_ingest := 1*2*1 + 1*1 + 0
	if result.Data[idx_svc2_ingest] != 0 {
		t.Errorf("svc2 should be zero (service isolation), got %f", result.Data[idx_svc2_ingest])
	}
}

func TestSpreadAdditive(t *testing.T) {
	// 1 service, 2 actions, 2 objects
	// T[0, 0, 0] = 1.0 (svc, fetch, data)
	// T[0, 1, 0] = 0.8 (svc, ingest, data)
	// Both spread to each other via action similarity
	tensor := &Tensor3{
		Data:     []float64{1.0, 0, 0.8, 0},
		DimS:     1,
		DimA:     2,
		DimO:     2,
		Services: []string{"svc"},
		Actions:  []string{"fetch", "ingest"},
		Objects:  []string{"data", "db"},
	}

	verbs := &stubVerbs{sims: map[[2]string]float64{
		{"fetch", "ingest"}: 0.8,
	}}

	objects := &stubObjects{sims: map[[2]string]float64{
		{"data", "db"}: 0.5,
	}}

	cfg := SpreadConfig{
		Enabled:     true,
		VerbMinSim:  0.4,
		ObjMinSim:   0.3,
		SpreadDecay: 0.5,
	}

	result := SpreadTensorConfidence(tensor, verbs, objects, cfg)

	// T[0, 0, 0] (fetch, data): original 1.0 + spread from ingest: 0.8*0.8*0.5 = 0.32
	expected := 1.0 + 0.8*0.8*0.5
	if abs(result.Data[0]-expected) > 1e-9 {
		t.Errorf("Additive at (fetch, data): expected %f, got %f", expected, result.Data[0])
	}

	// T[0, 1, 0] (ingest, data): original 0.8 + spread from fetch: 1.0*0.8*0.5 = 0.4
	expected = 0.8 + 1.0*0.8*0.5
	if abs(result.Data[2]-expected) > 1e-9 {
		t.Errorf("Additive at (ingest, data): expected %f, got %f", expected, result.Data[2])
	}
}

func TestSpreadThresholdGating(t *testing.T) {
	// All similarities below threshold → no spreading
	tensor := &Tensor3{
		Data:     []float64{1.0, 0, 0, 0},
		DimS:     1,
		DimA:     2,
		DimO:     2,
		Services: []string{"svc"},
		Actions:  []string{"fetch", "store"},
		Objects:  []string{"data", "db"},
	}

	verbs := &stubVerbs{sims: map[[2]string]float64{
		{"fetch", "store"}: 0.1, // below 0.4
	}}
	objects := &stubObjects{sims: map[[2]string]float64{
		{"data", "db"}: 0.1, // below 0.3
	}}

	cfg := SpreadConfig{
		Enabled:     true,
		VerbMinSim:  0.4,
		ObjMinSim:   0.3,
		SpreadDecay: 0.5,
	}

	result := SpreadTensorConfidence(tensor, verbs, objects, cfg)

	// Only the original cell should be nonzero
	nonzero := 0
	for _, v := range result.Data {
		if v != 0 {
			nonzero++
		}
	}
	if nonzero != 1 {
		t.Errorf("Expected 1 nonzero cell (no spreading below threshold), got %d", nonzero)
	}
}

func TestSpreadDoesNotMutateOriginal(t *testing.T) {
	tensor := &Tensor3{
		Data:     []float64{1.0, 0, 0, 0},
		DimS:     1,
		DimA:     2,
		DimO:     2,
		Services: []string{"svc"},
		Actions:  []string{"fetch", "ingest"},
		Objects:  []string{"data", "db"},
	}

	verbs := &stubVerbs{sims: map[[2]string]float64{
		{"fetch", "ingest"}: 0.9,
	}}

	cfg := DefaultSpreadConfig()
	_ = SpreadTensorConfidence(tensor, verbs, &stubObjects{}, cfg)

	// Original should be unchanged
	if tensor.Data[0] != 1.0 {
		t.Errorf("Original mutated: [0] = %f, want 1.0", tensor.Data[0])
	}
	if tensor.Data[2] != 0 {
		t.Errorf("Original mutated: [2] = %f, want 0", tensor.Data[2])
	}
}

func BenchmarkSpreadTensorConfidence(b *testing.B) {
	// Realistic scale: 8 services, 10 actions, 28 objects
	dimS, dimA, dimO := 8, 10, 28
	data := make([]float64, dimS*dimA*dimO)
	// ~30 nonzero cells (realistic for mission.js)
	for i := 0; i < 30; i++ {
		data[i*74%len(data)] = 0.8
	}

	svcs := make([]string, dimS)
	for i := range svcs {
		svcs[i] = "svc"
	}
	acts := make([]string, dimA)
	for i := range acts {
		acts[i] = "act"
	}
	objs := make([]string, dimO)
	for i := range objs {
		objs[i] = "obj"
	}

	tensor := &Tensor3{
		Data: data, DimS: dimS, DimA: dimA, DimO: dimO,
		Services: svcs, Actions: acts, Objects: objs,
	}

	verbs := NewPrecomputedVerbEmbeddings()
	objects := NewNgramObjectSimilarity(3, nil)
	cfg := DefaultSpreadConfig()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		SpreadTensorConfidence(tensor, verbs, objects, cfg)
	}
}

// ── ClusterBoostedObjectSimilarity tests ──

func TestClusterBoostedSameCluster(t *testing.T) {
	// "anomaly_report" and "regulatory_report" both have suffix "report" → cluster "report".
	// Base similarity is near 0 (different first tokens). Cluster boost should apply.
	base := &stubObjects{sims: map[[2]string]float64{
		{"anomaly_report", "regulatory_report"}: 0.05,
	}}
	boosted := NewClusterBoostedObjectSimilarity(base, 0.35)
	sim := boosted.Similarity("anomaly_report", "regulatory_report")

	expected := 0.05 + 0.35
	if abs(sim-expected) > 1e-9 {
		t.Errorf("Same-cluster boost: expected %f, got %f", expected, sim)
	}
}

func TestClusterBoostedDifferentCluster(t *testing.T) {
	// "anomaly_report" (cluster "report") vs "risk_scores" (cluster "measure") → no boost.
	base := &stubObjects{sims: map[[2]string]float64{
		{"anomaly_report", "risk_scores"}: 0.10,
	}}
	boosted := NewClusterBoostedObjectSimilarity(base, 0.35)
	sim := boosted.Similarity("anomaly_report", "risk_scores")

	if abs(sim-0.10) > 1e-9 {
		t.Errorf("Different-cluster: expected 0.10, got %f", sim)
	}
}

func TestClusterBoostedNoCluster(t *testing.T) {
	// "foobar" has no suffix cluster mapping → no boost.
	base := &stubObjects{sims: map[[2]string]float64{
		{"foobar", "bazqux"}: 0.15,
	}}
	boosted := NewClusterBoostedObjectSimilarity(base, 0.35)
	sim := boosted.Similarity("foobar", "bazqux")

	if abs(sim-0.15) > 1e-9 {
		t.Errorf("No-cluster: expected 0.15, got %f", sim)
	}
}

func TestClusterBoostedCappedAt1(t *testing.T) {
	// High base sim (0.80) + boost (0.35) = 1.15 → capped at 1.0
	base := &stubObjects{sims: map[[2]string]float64{
		{"anomaly_report", "regulatory_report"}: 0.80,
	}}
	boosted := NewClusterBoostedObjectSimilarity(base, 0.35)
	sim := boosted.Similarity("anomaly_report", "regulatory_report")

	if abs(sim-1.0) > 1e-9 {
		t.Errorf("Capped: expected 1.0, got %f", sim)
	}
}

func TestPostCompressionSpread_CrossGroupVerb(t *testing.T) {
	// Simulates a compressed tensor with canonical actions "detect" and "enrich".
	// These have cross-group similarity (e.g., 0.52) but can't be reached by
	// pre-compression spreading. Post-compression spreading should fill the gap.
	//
	// Setup: 1 service, 2 actions (detect, enrich), 1 object (data)
	// T[0, 0, 0] = 1.0 (svc, detect, data)
	// T[0, 1, 0] = 0.0 (svc, enrich, data) → should get filled
	tensor := &Tensor3{
		Data:     []float64{1.0, 0.0},
		DimS:     1,
		DimA:     2,
		DimO:     1,
		Services: []string{"svc"},
		Actions:  []string{"detect", "enrich"},
		Objects:  []string{"data"},
	}

	verbs := &stubVerbs{sims: map[[2]string]float64{
		{"detect", "enrich"}: 0.52,
	}}

	cfg := SpreadConfig{
		Enabled:      true,
		VerbMinSim:   0.25,
		ObjMinSim:    0.20,
		SpreadDecay:  0.3,
		ClusterBoost: 0.35,
	}

	result := SpreadTensorConfidence(tensor, verbs, &stubObjects{}, cfg)

	// T[0, 1, 0] (svc, enrich, data) should now be nonzero
	// = 1.0 * 0.52 * 0.3 = 0.156
	idx := 0*2*1 + 1*1 + 0
	expected := 1.0 * 0.52 * 0.3
	if abs(result.Data[idx]-expected) > 1e-9 {
		t.Errorf("Post-compression cross-group spread: expected %f, got %f", expected, result.Data[idx])
	}

	// Original cell preserved
	if result.Data[0] != 1.0 {
		t.Errorf("Original cell changed: expected 1.0, got %f", result.Data[0])
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
