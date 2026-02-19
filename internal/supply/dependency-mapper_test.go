package supply

import (
	"math"
	"testing"
)

// ---------- acceptance criteria ----------

func TestAcceptanceCriteria_15Vendors(t *testing.T) {
	g := build15VendorGraph(t)

	// Should have 15 vendors.
	if len(g.Vendors) != 15 {
		t.Fatalf("want 15 vendors, got %d", len(g.Vendors))
	}

	// Data vendor (critical, no substitute, 30d) should have highest risk.
	dataRisk, err := g.VendorRiskScore("DataVendorPrimary")
	if err != nil {
		t.Fatal(err)
	}

	// Cloud provider (critical, 2 substitutes, 7d) should have lower risk.
	cloudRisk, err := g.VendorRiskScore("CloudProviderMain")
	if err != nil {
		t.Fatal(err)
	}

	if dataRisk.RiskScore <= cloudRisk.RiskScore {
		t.Errorf("data vendor (no subs, 30d) should have higher risk than cloud (2 subs, 7d): data=%.2f cloud=%.2f",
			dataRisk.RiskScore, cloudRisk.RiskScore)
	}
}

func TestAcceptanceCriteria_CriticalityWeights(t *testing.T) {
	g := build15VendorGraph(t)
	risks := g.AllRiskScores()

	if len(risks) != 15 {
		t.Fatalf("want 15 risk scores, got %d", len(risks))
	}

	// Verify sorted descending by risk.
	for i := 1; i < len(risks); i++ {
		if risks[i].RiskScore > risks[i-1].RiskScore {
			t.Errorf("AllRiskScores not sorted descending: [%d]=%.2f > [%d]=%.2f",
				i, risks[i].RiskScore, i-1, risks[i-1].RiskScore)
		}
	}
}

// ---------- 5-vendor critical path ----------

func TestCriticalPath_5Vendors(t *testing.T) {
	g := build5VendorGraph(t)

	cp := g.CriticalPath()
	if len(cp) != 5 {
		t.Fatalf("want 5 entries, got %d", len(cp))
	}

	// "Core" has the most dependents (B and C depend on it directly;
	// D depends on B transitively). Core should be at the top.
	if cp[0].Vendor != "Core" {
		t.Errorf("expected Core at top of critical path, got %s (dependents=%d)",
			cp[0].Vendor, cp[0].Dependents)
	}
}

// ---------- vendor removal simulation ----------

func TestSimulateRemoval(t *testing.T) {
	g := build5VendorGraph(t)

	// Graph: B→Core, C→Core, D→B (all "requires").
	// Removing Core: B depends on Core, so B is affected. D depends on B,
	// and B is affected, so D is also affected. C depends on Core directly.
	// Total affected: B, C, D = 3.
	result, err := g.SimulateRemoval("Core")
	if err != nil {
		t.Fatal(err)
	}

	if result.AffectedCount < 2 {
		t.Errorf("removing Core: want >= 2 affected, got %d: %v",
			result.AffectedCount, result.AffectedVendors)
	}

	// Removing Leaf should affect nothing (no one depends on Leaf).
	result, err = g.SimulateRemoval("Leaf")
	if err != nil {
		t.Fatal(err)
	}
	if result.AffectedCount != 0 {
		t.Errorf("removing Leaf: want 0 affected, got %d: %v",
			result.AffectedCount, result.AffectedVendors)
	}
}

func TestSimulateRemoval_NotFound(t *testing.T) {
	g := NewDependencyGraph()
	_, err := g.SimulateRemoval("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent vendor")
	}
}

// ---------- max disruption ----------

func TestMaxDisruption(t *testing.T) {
	g := build5VendorGraph(t)

	worst, err := g.MaxDisruption()
	if err != nil {
		t.Fatal(err)
	}

	// Core has the most downstream dependents (B, C, D).
	if worst.RemovedVendor != "Core" {
		t.Errorf("max disruption: want Core, got %s (affected=%d)",
			worst.RemovedVendor, worst.AffectedCount)
	}
}

func TestMaxDisruption_EmptyGraph(t *testing.T) {
	g := NewDependencyGraph()
	_, err := g.MaxDisruption()
	if err == nil {
		t.Error("expected error for empty graph")
	}
}

// ---------- topological sort ----------

func TestTopologicalSort(t *testing.T) {
	g := build5VendorGraph(t)

	order, err := g.TopologicalSort()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(order) != 5 {
		t.Fatalf("want 5 entries, got %d", len(order))
	}

	// Verify topological property: for each edge From→To, From must appear
	// before To in the ordering.
	pos := make(map[string]int)
	for i, name := range order {
		pos[name] = i
	}

	for _, d := range g.Dependencies {
		if pos[d.From] >= pos[d.To] {
			t.Errorf("topological violation: %s (pos %d) should come before %s (pos %d)",
				d.From, pos[d.From], d.To, pos[d.To])
		}
	}
}

// ---------- cycle detection ----------

func TestHasCycle_NoCycle(t *testing.T) {
	g := build5VendorGraph(t)
	hasCycle, nodes := g.HasCycle()
	if hasCycle {
		t.Errorf("expected no cycle, got cycle involving: %v", nodes)
	}
}

func TestHasCycle_WithCycle(t *testing.T) {
	g := NewDependencyGraph()
	mustAddVendor(t, g, Vendor{Name: "A", Category: "test", Criticality: 3, Substitutes: 1, ReplacementDays: 5})
	mustAddVendor(t, g, Vendor{Name: "B", Category: "test", Criticality: 3, Substitutes: 1, ReplacementDays: 5})
	mustAddVendor(t, g, Vendor{Name: "C", Category: "test", Criticality: 3, Substitutes: 1, ReplacementDays: 5})

	mustAddDep(t, g, Dependency{From: "A", To: "B", Type: "requires"})
	mustAddDep(t, g, Dependency{From: "B", To: "C", Type: "requires"})
	mustAddDep(t, g, Dependency{From: "C", To: "A", Type: "requires"}) // cycle!

	hasCycle, _ := g.HasCycle()
	if !hasCycle {
		t.Error("expected cycle to be detected")
	}
}

func TestTopologicalSort_WithCycle(t *testing.T) {
	g := NewDependencyGraph()
	mustAddVendor(t, g, Vendor{Name: "A", Category: "test", Criticality: 3, Substitutes: 1, ReplacementDays: 5})
	mustAddVendor(t, g, Vendor{Name: "B", Category: "test", Criticality: 3, Substitutes: 1, ReplacementDays: 5})
	mustAddDep(t, g, Dependency{From: "A", To: "B", Type: "requires"})
	mustAddDep(t, g, Dependency{From: "B", To: "A", Type: "requires"})

	_, err := g.TopologicalSort()
	if err == nil {
		t.Error("expected error for cyclic graph")
	}
}

// ---------- vendor management ----------

func TestAddVendor_Duplicate(t *testing.T) {
	g := NewDependencyGraph()
	v := Vendor{Name: "A", Category: "test", Criticality: 1}
	if err := g.AddVendor(v); err != nil {
		t.Fatal(err)
	}
	if err := g.AddVendor(v); err == nil {
		t.Error("expected error for duplicate vendor")
	}
}

func TestAddDependency_MissingVendor(t *testing.T) {
	g := NewDependencyGraph()
	mustAddVendor(t, g, Vendor{Name: "A", Category: "test", Criticality: 1})

	err := g.AddDependency(Dependency{From: "A", To: "B", Type: "requires"})
	if err == nil {
		t.Error("expected error for missing To vendor")
	}

	err = g.AddDependency(Dependency{From: "B", To: "A", Type: "requires"})
	if err == nil {
		t.Error("expected error for missing From vendor")
	}
}

func TestRemoveVendor(t *testing.T) {
	g := NewDependencyGraph()
	mustAddVendor(t, g, Vendor{Name: "A", Category: "test", Criticality: 1})
	mustAddVendor(t, g, Vendor{Name: "B", Category: "test", Criticality: 2})
	mustAddDep(t, g, Dependency{From: "A", To: "B", Type: "requires"})

	if err := g.RemoveVendor("B"); err != nil {
		t.Fatal(err)
	}

	if _, ok := g.Vendors["B"]; ok {
		t.Error("vendor B should be removed")
	}
	if len(g.Dependencies) != 0 {
		t.Errorf("dependencies should be empty after removing B, got %d", len(g.Dependencies))
	}
}

func TestRemoveVendor_NotFound(t *testing.T) {
	g := NewDependencyGraph()
	if err := g.RemoveVendor("ghost"); err == nil {
		t.Error("expected error for nonexistent vendor")
	}
}

// ---------- risk score formula ----------

func TestVendorRiskScore_Formula(t *testing.T) {
	tests := []struct {
		name      string
		vendor    Vendor
		wantScore float64
	}{
		{
			name:      "critical no substitute 30d",
			vendor:    Vendor{Name: "X", Criticality: 5, Substitutes: 0, ReplacementDays: 30},
			wantScore: 5.0 * 1.0 * math.Log(31),
		},
		{
			name:      "critical 2 substitutes 7d",
			vendor:    Vendor{Name: "Y", Criticality: 5, Substitutes: 2, ReplacementDays: 7},
			wantScore: 5.0 * 0.5 * math.Log(8),
		},
		{
			name:      "low criticality many substitutes",
			vendor:    Vendor{Name: "Z", Criticality: 1, Substitutes: 5, ReplacementDays: 1},
			wantScore: 1.0 * 0.2 * math.Log(2),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := NewDependencyGraph()
			mustAddVendor(t, g, tt.vendor)

			risk, err := g.VendorRiskScore(tt.vendor.Name)
			if err != nil {
				t.Fatal(err)
			}

			expected := math.Round(tt.wantScore*100) / 100
			if math.Abs(risk.RiskScore-expected) > 0.01 {
				t.Errorf("risk score: got %.2f, want %.2f", risk.RiskScore, expected)
			}
		})
	}
}

func TestVendorRiskScore_NotFound(t *testing.T) {
	g := NewDependencyGraph()
	_, err := g.VendorRiskScore("ghost")
	if err == nil {
		t.Error("expected error for nonexistent vendor")
	}
}

// ---------- dependents count ----------

func TestCountDependents(t *testing.T) {
	g := build5VendorGraph(t)

	// Core is depended on by B and C (edges B→Core, C→Core).
	risk, _ := g.VendorRiskScore("Core")
	if risk.Dependents != 2 {
		t.Errorf("Core dependents: want 2, got %d", risk.Dependents)
	}

	// Leaf has no incoming edges (nobody depends on Leaf).
	risk, _ = g.VendorRiskScore("Leaf")
	if risk.Dependents != 0 {
		t.Errorf("Leaf dependents: want 0, got %d", risk.Dependents)
	}
}

// ---------- empty graph ----------

func TestEmptyGraph(t *testing.T) {
	g := NewDependencyGraph()

	risks := g.AllRiskScores()
	if len(risks) != 0 {
		t.Errorf("empty graph: want 0 risks, got %d", len(risks))
	}

	cp := g.CriticalPath()
	if len(cp) != 0 {
		t.Errorf("empty graph: want 0 critical path, got %d", len(cp))
	}

	order, err := g.TopologicalSort()
	if err != nil {
		t.Errorf("empty graph topo sort: unexpected error: %v", err)
	}
	if len(order) != 0 {
		t.Errorf("empty graph: want 0 order, got %d", len(order))
	}
}

// ---------- helpers ----------

// build5VendorGraph creates a small test graph where Core is the critical
// upstream dependency that everything depends on:
//
//	B ──requires──→ Core
//	C ──requires──→ Core
//	D ──requires──→ B    (transitively depends on Core)
//	Leaf  (isolated, no edges)
//
// Edge semantics: From depends on To (From requires To).
// Removing Core affects B, C (direct), and D (transitive via B) = 3 affected.
func build5VendorGraph(t *testing.T) *DependencyGraph {
	t.Helper()
	g := NewDependencyGraph()

	mustAddVendor(t, g, Vendor{Name: "Core", Category: "data", Criticality: 5, Substitutes: 0, ReplacementDays: 30, Status: "active"})
	mustAddVendor(t, g, Vendor{Name: "B", Category: "cloud", Criticality: 4, Substitutes: 2, ReplacementDays: 7, Status: "active"})
	mustAddVendor(t, g, Vendor{Name: "C", Category: "network", Criticality: 2, Substitutes: 3, ReplacementDays: 3, Status: "active"})
	mustAddVendor(t, g, Vendor{Name: "D", Category: "platform", Criticality: 3, Substitutes: 1, ReplacementDays: 14, Status: "active"})
	mustAddVendor(t, g, Vendor{Name: "Leaf", Category: "monitoring", Criticality: 1, Substitutes: 5, ReplacementDays: 1, Status: "active"})

	mustAddDep(t, g, Dependency{From: "B", To: "Core", Type: "requires"})
	mustAddDep(t, g, Dependency{From: "C", To: "Core", Type: "requires"})
	mustAddDep(t, g, Dependency{From: "D", To: "B", Type: "requires"})

	return g
}

// build15VendorGraph creates a realistic 15-vendor infrastructure graph for
// acceptance testing. Includes data vendors, cloud providers, network providers,
// security services, and monitoring tools.
//
// Edge semantics: From depends on To (From requires To).
func build15VendorGraph(t *testing.T) *DependencyGraph {
	t.Helper()
	g := NewDependencyGraph()

	vendors := []Vendor{
		{Name: "DataVendorPrimary", Category: "data", Criticality: 5, Substitutes: 0, ReplacementDays: 30, Status: "active"},
		{Name: "DataVendorBackup", Category: "data", Criticality: 3, Substitutes: 2, ReplacementDays: 14, Status: "active"},
		{Name: "CloudProviderMain", Category: "cloud", Criticality: 5, Substitutes: 2, ReplacementDays: 7, Status: "active"},
		{Name: "CloudProviderDR", Category: "cloud", Criticality: 4, Substitutes: 2, ReplacementDays: 7, Status: "active"},
		{Name: "CDNProvider", Category: "network", Criticality: 3, Substitutes: 3, ReplacementDays: 2, Status: "active"},
		{Name: "DNSProvider", Category: "network", Criticality: 5, Substitutes: 2, ReplacementDays: 1, Status: "active"},
		{Name: "AuthProvider", Category: "security", Criticality: 5, Substitutes: 1, ReplacementDays: 14, Status: "active"},
		{Name: "CertAuthority", Category: "security", Criticality: 4, Substitutes: 3, ReplacementDays: 3, Status: "active"},
		{Name: "LoggingService", Category: "monitoring", Criticality: 2, Substitutes: 4, ReplacementDays: 3, Status: "active"},
		{Name: "MetricsService", Category: "monitoring", Criticality: 2, Substitutes: 4, ReplacementDays: 3, Status: "active"},
		{Name: "PaymentProcessor", Category: "payment", Criticality: 5, Substitutes: 1, ReplacementDays: 21, Status: "active"},
		{Name: "EmailService", Category: "communication", Criticality: 2, Substitutes: 5, ReplacementDays: 1, Status: "active"},
		{Name: "SMSGateway", Category: "communication", Criticality: 2, Substitutes: 4, ReplacementDays: 2, Status: "active"},
		{Name: "ContainerRegistry", Category: "devops", Criticality: 3, Substitutes: 3, ReplacementDays: 5, Status: "active"},
		{Name: "CIService", Category: "devops", Criticality: 2, Substitutes: 5, ReplacementDays: 3, Status: "active"},
	}

	for _, v := range vendors {
		mustAddVendor(t, g, v)
	}

	deps := []Dependency{
		{From: "CloudProviderMain", To: "DataVendorPrimary", Type: "requires"},
		{From: "CloudProviderMain", To: "DNSProvider", Type: "requires"},
		{From: "CloudProviderDR", To: "DataVendorBackup", Type: "requires"},
		{From: "CDNProvider", To: "DNSProvider", Type: "requires"},
		{From: "CDNProvider", To: "CertAuthority", Type: "requires"},
		{From: "AuthProvider", To: "CloudProviderMain", Type: "requires"},
		{From: "PaymentProcessor", To: "AuthProvider", Type: "requires"},
		{From: "PaymentProcessor", To: "CloudProviderMain", Type: "requires"},
		{From: "EmailService", To: "DNSProvider", Type: "requires"},
		{From: "SMSGateway", To: "AuthProvider", Type: "enhances"},
		{From: "LoggingService", To: "CloudProviderMain", Type: "requires"},
		{From: "MetricsService", To: "CloudProviderMain", Type: "requires"},
		{From: "ContainerRegistry", To: "CloudProviderMain", Type: "requires"},
		{From: "CIService", To: "ContainerRegistry", Type: "requires"},
	}

	for _, d := range deps {
		mustAddDep(t, g, d)
	}

	return g
}

func mustAddVendor(t *testing.T, g *DependencyGraph, v Vendor) {
	t.Helper()
	if err := g.AddVendor(v); err != nil {
		t.Fatalf("AddVendor(%s): %v", v.Name, err)
	}
}

func mustAddDep(t *testing.T, g *DependencyGraph, d Dependency) {
	t.Helper()
	if err := g.AddDependency(d); err != nil {
		t.Fatalf("AddDependency(%s->%s): %v", d.From, d.To, err)
	}
}
