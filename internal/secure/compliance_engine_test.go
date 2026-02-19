package secure

import (
	"strings"
	"testing"
)

// ---------- basic tests ----------

func TestComplianceEngine_Basic(t *testing.T) {
	engine := NewComplianceEngine()

	tests := []struct {
		name              string
		match             CVEMatch
		ec                *ExploitContext
		frameworks        []Framework
		wantMinViolations int
		wantFrameworks    []Framework
		wantMaxSLAHours   int
	}{
		{
			name:              "CVSS 10 triggers PCI-DSS + SOC2 + NIST violations with 24hr SLA",
			match:             CVEMatch{CVEID: "CVE-2025-49844", CVSS: 10.0, Severity: "CRITICAL", Source: "nvd"},
			ec:                &ExploitContext{CVEID: "CVE-2025-49844", InCISAKEV: true, CVSS: 10.0},
			frameworks:        []Framework{FrameworkPCIDSS, FrameworkSOC2},
			wantMinViolations: 2,
			wantFrameworks:    []Framework{FrameworkPCIDSS, FrameworkSOC2},
			wantMaxSLAHours:   24,
		},
		{
			name:              "CVSS 6.1 triggers 30-day SLA",
			match:             CVEMatch{CVEID: "CVE-2024-29041", CVSS: 6.1, Severity: "MEDIUM", Source: "osv"},
			ec:                nil,
			frameworks:        []Framework{FrameworkPCIDSS},
			wantMinViolations: 1,
			wantFrameworks:    []Framework{FrameworkPCIDSS},
			wantMaxSLAHours:   720, // 30 days
		},
		{
			name:              "High CVSS with SEC 15c3-5 for trading systems",
			match:             CVEMatch{CVEID: "CVE-2024-TRADE", CVSS: 9.5, Severity: "CRITICAL", Source: "nvd"},
			ec:                nil,
			frameworks:        []Framework{FrameworkSEC15c35},
			wantMinViolations: 1,
			wantFrameworks:    []Framework{FrameworkSEC15c35},
			wantMaxSLAHours:   24,
		},
		{
			name:              "Low CVSS only triggers NIST ID.RA-1",
			match:             CVEMatch{CVEID: "CVE-2024-LOW", CVSS: 2.0, Severity: "LOW", Source: "osv"},
			ec:                nil,
			frameworks:        []Framework{FrameworkNIST},
			wantMinViolations: 1, // ID.RA-1 matches all
			wantFrameworks:    []Framework{FrameworkNIST},
			wantMaxSLAHours:   2160, // 90 days
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ecs []ExploitContext
			if tt.ec != nil {
				ecs = append(ecs, *tt.ec)
			}

			report := engine.Evaluate([]CVEMatch{tt.match}, ecs, tt.frameworks)

			if len(report.Violations) < tt.wantMinViolations {
				t.Errorf("violations = %d, want >= %d", len(report.Violations), tt.wantMinViolations)
			}

			// Verify SLA.
			for _, v := range report.Violations {
				if v.SLAHours > tt.wantMaxSLAHours {
					t.Errorf("SLA %d hours for %s exceeds expected max %d",
						v.SLAHours, v.CVEID, tt.wantMaxSLAHours)
				}
			}
		})
	}
}

// ---------- edge case tests ----------

func TestComplianceEngine_EdgeCase(t *testing.T) {
	engine := NewComplianceEngine()

	t.Run("empty matches produces empty report", func(t *testing.T) {
		report := engine.Evaluate(nil, nil, nil)
		if report.TotalViolations != 0 {
			t.Errorf("expected 0 violations, got %d", report.TotalViolations)
		}
		if report.GeneratedAt == "" {
			t.Error("GeneratedAt should be set")
		}
	})

	t.Run("nil frameworks checks all frameworks", func(t *testing.T) {
		report := engine.Evaluate(
			[]CVEMatch{{CVEID: "CVE-2024-ALL", CVSS: 9.0, Severity: "CRITICAL"}},
			nil,
			nil,
		)
		if len(report.Frameworks) == 0 {
			t.Error("should default to all frameworks")
		}
		if report.TotalViolations == 0 {
			t.Error("CVSS 9.0 should trigger violations across frameworks")
		}
	})

	t.Run("duplicate CVE+control not counted twice", func(t *testing.T) {
		matches := []CVEMatch{
			{CVEID: "CVE-2024-DUP", CVSS: 8.0, Severity: "HIGH"},
			{CVEID: "CVE-2024-DUP", CVSS: 8.0, Severity: "HIGH"},
		}
		report := engine.Evaluate(matches, nil, []Framework{FrameworkPCIDSS})

		// Count violations for CVE-2024-DUP per control.
		controlCounts := make(map[string]int)
		for _, v := range report.Violations {
			key := v.CVEID + ":" + v.ControlID
			controlCounts[key]++
		}
		for key, count := range controlCounts {
			if count > 1 {
				t.Errorf("duplicate violation for %s (count=%d)", key, count)
			}
		}
	})

	t.Run("CISA KEV triggers SOC2 CC7.2", func(t *testing.T) {
		ec := ExploitContext{CVEID: "CVE-2024-KEV", InCISAKEV: true, CVSS: 5.0}
		report := engine.Evaluate(
			[]CVEMatch{{CVEID: "CVE-2024-KEV", CVSS: 5.0, Severity: "MEDIUM"}},
			[]ExploitContext{ec},
			[]Framework{FrameworkSOC2},
		)
		var foundCC72 bool
		for _, v := range report.Violations {
			if v.ControlID == "CC7.2" {
				foundCC72 = true
				break
			}
		}
		if !foundCC72 {
			t.Error("KEV entry should trigger SOC2 CC7.2")
		}
	})
}

// ---------- SLA tests ----------

func TestComputeSLA(t *testing.T) {
	tests := []struct {
		cvss      float64
		wantHours int
		wantLabel string
	}{
		{10.0, 24, "24 hours"},
		{9.0, 24, "24 hours"},
		{8.5, 168, "7 days"},
		{7.0, 168, "7 days"},
		{6.5, 720, "30 days"},
		{4.0, 720, "30 days"},
		{3.9, 2160, "90 days"},
		{0.0, 2160, "90 days"},
	}

	for _, tt := range tests {
		hours, label := computeSLA(tt.cvss)
		if hours != tt.wantHours {
			t.Errorf("computeSLA(%.1f) hours = %d, want %d", tt.cvss, hours, tt.wantHours)
		}
		if label != tt.wantLabel {
			t.Errorf("computeSLA(%.1f) label = %q, want %q", tt.cvss, label, tt.wantLabel)
		}
	}
}

// ---------- evidence tests ----------

func TestBuildEvidence(t *testing.T) {
	m := CVEMatch{
		CVEID:         "CVE-2024-TEST",
		CVSS:          9.5,
		Source:        "nvd",
		FixedVersion:  "2.0.0",
		AffectedRange: ">=1.0, <2.0",
	}
	ec := &ExploitContext{
		CVEID:            "CVE-2024-TEST",
		InCISAKEV:        true,
		EPSSScore:        0.85,
		HasPublicExploit: true,
	}

	evidence := buildEvidence(m, ec)

	expected := []string{
		"cve=CVE-2024-TEST",
		"cvss=9.5",
		"severity=CRITICAL",
		"source=nvd",
		"fix_available=2.0.0",
		"cisa_kev=true",
		"epss=0.8500",
		"public_exploit=true",
	}

	for _, exp := range expected {
		if !strings.Contains(evidence, exp) {
			t.Errorf("evidence missing %q in: %s", exp, evidence)
		}
	}
}

func TestBuildEvidence_NoExploitContext(t *testing.T) {
	m := CVEMatch{CVEID: "CVE-2024-BARE", CVSS: 5.0, Source: "osv"}
	evidence := buildEvidence(m, nil)
	if !strings.Contains(evidence, "cve=CVE-2024-BARE") {
		t.Errorf("evidence missing CVE ID: %s", evidence)
	}
	if strings.Contains(evidence, "cisa_kev") {
		t.Errorf("evidence should not contain KEV without exploit context: %s", evidence)
	}
}

// ---------- framework listing ----------

func TestAllFrameworks(t *testing.T) {
	fws := AllFrameworks()
	if len(fws) < 5 {
		t.Errorf("expected >= 5 frameworks, got %d", len(fws))
	}
}

func TestDefaultFinancialFrameworks(t *testing.T) {
	fws := DefaultFinancialFrameworks()
	expected := map[Framework]bool{
		FrameworkPCIDSS:   true,
		FrameworkSOC2:     true,
		FrameworkSEC15c35: true,
	}
	for _, fw := range fws {
		if !expected[fw] {
			t.Errorf("unexpected framework in financial defaults: %s", fw)
		}
	}
	if len(fws) != len(expected) {
		t.Errorf("financial frameworks = %d, want %d", len(fws), len(expected))
	}
}

// ---------- acceptance criteria ----------

func TestAcceptance_CVSS10_PCIDSS_24hrSLA(t *testing.T) {
	engine := NewComplianceEngine()
	report := engine.Evaluate(
		[]CVEMatch{{CVEID: "CVE-2025-49844", CVSS: 10.0, Severity: "CRITICAL", Source: "nvd"}},
		[]ExploitContext{{CVEID: "CVE-2025-49844", InCISAKEV: true}},
		[]Framework{FrameworkPCIDSS, FrameworkSOC2},
	)

	var hasPCI65, hasSOC2CC71 bool
	for _, v := range report.Violations {
		if v.Framework == FrameworkPCIDSS && v.ControlID == "6.5" {
			hasPCI65 = true
			if v.SLAHours != 24 {
				t.Errorf("PCI-DSS 6.5 SLA = %d hours, want 24", v.SLAHours)
			}
		}
		if v.Framework == FrameworkSOC2 && v.ControlID == "CC7.1" {
			hasSOC2CC71 = true
		}
	}
	if !hasPCI65 {
		t.Error("CVSS 10.0 should trigger PCI-DSS 6.5 violation")
	}
	if !hasSOC2CC71 {
		t.Error("CVSS 10.0 should trigger SOC2 CC7.1 violation")
	}
}

func TestAcceptance_CVSS61_30DaySLA(t *testing.T) {
	engine := NewComplianceEngine()
	report := engine.Evaluate(
		[]CVEMatch{{CVEID: "CVE-2024-29041", CVSS: 6.1, Severity: "MEDIUM", Source: "osv"}},
		nil,
		[]Framework{FrameworkPCIDSS},
	)

	for _, v := range report.Violations {
		if v.SLAHours != 720 {
			t.Errorf("CVSS 6.1 SLA = %d hours, want 720 (30 days)", v.SLAHours)
		}
	}
}

func TestAcceptance_SEC15c35_TradingCVEs(t *testing.T) {
	engine := NewComplianceEngine()
	report := engine.Evaluate(
		[]CVEMatch{{CVEID: "CVE-2024-TRADE", CVSS: 9.5, Severity: "CRITICAL", Source: "nvd"}},
		nil,
		[]Framework{FrameworkSEC15c35},
	)

	if report.TotalViolations == 0 {
		t.Error("CRITICAL CVE should trigger SEC 15c3-5 violations")
	}

	var hasSEC bool
	for _, v := range report.Violations {
		if v.Framework == FrameworkSEC15c35 {
			hasSEC = true
			break
		}
	}
	if !hasSEC {
		t.Error("expected SEC 15c3-5 violation for trading system CVE")
	}
}

// ---------- severity counts ----------

func TestSeverityCounts(t *testing.T) {
	engine := NewComplianceEngine()
	report := engine.Evaluate(
		[]CVEMatch{
			{CVEID: "CVE-CRIT", CVSS: 10.0, Severity: "CRITICAL"},
			{CVEID: "CVE-HIGH", CVSS: 8.0, Severity: "HIGH"},
			{CVEID: "CVE-MED", CVSS: 5.0, Severity: "MEDIUM"},
		},
		nil,
		[]Framework{FrameworkPCIDSS},
	)

	if report.CriticalCount == 0 {
		t.Error("expected critical violations")
	}
	if report.TotalViolations != report.CriticalCount+report.HighCount+report.MediumCount+report.LowCount {
		t.Errorf("severity counts don't add up: total=%d, C=%d H=%d M=%d L=%d",
			report.TotalViolations, report.CriticalCount, report.HighCount, report.MediumCount, report.LowCount)
	}
}

// ---------- trading keyword detection ----------

func TestIsTradingRelated(t *testing.T) {
	tests := []struct {
		match CVEMatch
		want  bool
	}{
		{CVEMatch{CVEID: "CVE-1", CVSS: 10.0, Source: "nvd"}, true},  // CVSS >= 9.0
		{CVEMatch{CVEID: "CVE-2", CVSS: 5.0, Source: "redis"}, true}, // "redis" keyword
		{CVEMatch{CVEID: "CVE-3", CVSS: 5.0, Source: "nvd"}, false},  // No match
	}

	for _, tt := range tests {
		got := isTradingRelated(tt.match)
		if got != tt.want {
			t.Errorf("isTradingRelated(%v) = %v, want %v", tt.match, got, tt.want)
		}
	}
}
