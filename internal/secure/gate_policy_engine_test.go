package secure

import (
	"testing"
)

// ---------- helpers ----------

func defaultEngine() *GatePolicyEngine {
	return NewGatePolicyEngine(DefaultPolicy())
}

func customPolicy(rules []GateRule) *GatePolicy {
	return &GatePolicy{
		Name:    "test-policy",
		Version: "1.0.0",
		Rules:   rules,
	}
}

// ---------- basic tests ----------

func TestGatePolicyEngine_Basic(t *testing.T) {
	tests := []struct {
		name         string
		matches      []CVEMatch
		exploits     []ExploitContext
		wantPass     bool
		wantExitCode int
	}{
		{
			name: "critical CVE blocks deploy",
			matches: []CVEMatch{
				{CVEID: "CVE-2025-49844", CVSS: 10.0, Severity: "CRITICAL"},
			},
			wantPass:     false,
			wantExitCode: GateExitBlocked,
		},
		{
			name: "medium CVE warns but passes",
			matches: []CVEMatch{
				{CVEID: "CVE-2024-29041", CVSS: 6.1, Severity: "MEDIUM"},
			},
			wantPass:     true,
			wantExitCode: GateExitWarn,
		},
		{
			name:         "no CVEs passes cleanly",
			matches:      nil,
			wantPass:     true,
			wantExitCode: GateExitPass,
		},
		{
			name: "CISA KEV entry blocks regardless of CVSS",
			matches: []CVEMatch{
				{CVEID: "CVE-2024-KEV", CVSS: 5.0, Severity: "MEDIUM"},
			},
			exploits: []ExploitContext{
				{CVEID: "CVE-2024-KEV", InCISAKEV: true},
			},
			wantPass:     false,
			wantExitCode: GateExitBlocked,
		},
		{
			name: "high CVE without financial system type is warned",
			matches: []CVEMatch{
				{CVEID: "CVE-2024-HIGH", CVSS: 7.5, Severity: "HIGH"},
			},
			wantPass:     true,
			wantExitCode: GateExitWarn,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			engine := defaultEngine()
			verdict := engine.Evaluate(tt.matches, tt.exploits, nil)

			if verdict.Pass != tt.wantPass {
				t.Errorf("Pass = %v, want %v", verdict.Pass, tt.wantPass)
			}
			if verdict.ExitCode != tt.wantExitCode {
				t.Errorf("ExitCode = %d, want %d", verdict.ExitCode, tt.wantExitCode)
			}
		})
	}
}

// ---------- edge case tests ----------

func TestGatePolicyEngine_EdgeCase(t *testing.T) {
	t.Run("strict mode turns warnings into blocks", func(t *testing.T) {
		engine := defaultEngine()
		engine.SetStrict(true)

		verdict := engine.Evaluate(
			[]CVEMatch{{CVEID: "CVE-2024-MED", CVSS: 5.0, Severity: "MEDIUM"}},
			nil,
			nil,
		)

		if verdict.Pass {
			t.Error("strict mode should block medium CVEs")
		}
		if verdict.ExitCode != GateExitBlocked {
			t.Errorf("ExitCode = %d, want %d (blocked)", verdict.ExitCode, GateExitBlocked)
		}
	})

	t.Run("financial system type activates GATE-003", func(t *testing.T) {
		engine := defaultEngine()
		engine.SetSystemType("financial")

		verdict := engine.Evaluate(
			[]CVEMatch{{CVEID: "CVE-2024-FIN", CVSS: 7.5, Severity: "HIGH"}},
			nil,
			nil,
		)

		if verdict.Pass {
			t.Error("financial system should block HIGH CVEs")
		}
		if len(verdict.Blocked) == 0 {
			t.Error("expected blocks for financial system HIGH CVE")
		}

		// Verify GATE-003 triggered.
		found := false
		for _, b := range verdict.Blocked {
			if b.RuleID == "GATE-003" {
				found = true
				break
			}
		}
		if !found {
			t.Error("GATE-003 should trigger for financial systems with CVSS >= 7.0")
		}
	})

	t.Run("override bypasses block with audit entry", func(t *testing.T) {
		policy := DefaultPolicy()
		policy.Overrides = []GateOverride{
			{
				CVEID:         "CVE-2024-OVER",
				Justification: "Mitigated by WAF rule",
				ApprovedBy:    "security-team@acme.com",
			},
		}
		engine := NewGatePolicyEngine(policy)

		verdict := engine.Evaluate(
			[]CVEMatch{{CVEID: "CVE-2024-OVER", CVSS: 10.0, Severity: "CRITICAL"}},
			nil,
			nil,
		)

		if !verdict.Pass {
			t.Error("overridden CVE should pass")
		}
		if len(verdict.Overridden) == 0 {
			t.Error("expected override audit entry")
		}
		if verdict.Overridden[0].Justification != "Mitigated by WAF rule" {
			t.Errorf("justification = %q", verdict.Overridden[0].Justification)
		}
	})

	t.Run("expired override does not bypass", func(t *testing.T) {
		policy := DefaultPolicy()
		policy.Overrides = []GateOverride{
			{
				CVEID:         "CVE-2024-EXP",
				Justification: "Old override",
				ApprovedBy:    "admin",
				ExpiresAt:     "2020-01-01T00:00:00Z",
			},
		}
		engine := NewGatePolicyEngine(policy)

		verdict := engine.Evaluate(
			[]CVEMatch{{CVEID: "CVE-2024-EXP", CVSS: 10.0, Severity: "CRITICAL"}},
			nil,
			nil,
		)

		if verdict.Pass {
			t.Error("expired override should not bypass")
		}
		if len(verdict.Overridden) != 0 {
			t.Error("expired override should not appear in audit")
		}
	})
}

// ---------- custom policy tests ----------

func TestGatePolicyEngine_CustomPolicy(t *testing.T) {
	t.Run("custom CVSS>=5.0 block works", func(t *testing.T) {
		policy := customPolicy([]GateRule{
			{
				ID:      "CUSTOM-001",
				Name:    "Block medium+ vulnerabilities",
				Action:  "block",
				CVSSMin: 5.0,
			},
		})
		engine := NewGatePolicyEngine(policy)

		verdict := engine.Evaluate(
			[]CVEMatch{{CVEID: "CVE-2024-MED", CVSS: 5.5, Severity: "MEDIUM"}},
			nil,
			nil,
		)

		if verdict.Pass {
			t.Error("custom policy should block CVSS >= 5.0")
		}
	})

	t.Run("below threshold passes", func(t *testing.T) {
		policy := customPolicy([]GateRule{
			{
				ID:      "CUSTOM-001",
				Name:    "Block critical only",
				Action:  "block",
				CVSSMin: 9.0,
			},
		})
		engine := NewGatePolicyEngine(policy)

		verdict := engine.Evaluate(
			[]CVEMatch{{CVEID: "CVE-2024-LOW", CVSS: 3.0, Severity: "LOW"}},
			nil,
			nil,
		)

		if !verdict.Pass {
			t.Error("below-threshold CVE should pass")
		}
	})
}

// ---------- YAML parsing ----------

func TestParsePolicy(t *testing.T) {
	yaml := `
name: test-policy
version: "2.0"
description: Test CI/CD gate policy
rules:
  - id: R1
    name: Block critical
    action: block
    cvss_min: 9.0
  - id: R2
    name: Warn medium
    action: warn
    cvss_min: 4.0
overrides:
  - cve_id: CVE-2024-0001
    justification: Mitigated by network segmentation
    approved_by: security@acme.com
`
	policy, err := ParsePolicy([]byte(yaml))
	if err != nil {
		t.Fatalf("ParsePolicy error: %v", err)
	}

	if policy.Name != "test-policy" {
		t.Errorf("Name = %q, want test-policy", policy.Name)
	}
	if len(policy.Rules) != 2 {
		t.Fatalf("Rules = %d, want 2", len(policy.Rules))
	}
	if policy.Rules[0].CVSSMin != 9.0 {
		t.Errorf("Rule[0].CVSSMin = %f, want 9.0", policy.Rules[0].CVSSMin)
	}
	if len(policy.Overrides) != 1 {
		t.Fatalf("Overrides = %d, want 1", len(policy.Overrides))
	}
}

func TestParsePolicy_InvalidYAML(t *testing.T) {
	_, err := ParsePolicy([]byte("invalid: [[["))
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

func TestParsePolicy_MissingName(t *testing.T) {
	_, err := ParsePolicy([]byte(`
rules:
  - id: R1
    action: block
    cvss_min: 9.0
`))
	if err == nil {
		t.Error("expected error for missing name")
	}
}

func TestParsePolicy_InvalidAction(t *testing.T) {
	_, err := ParsePolicy([]byte(`
name: test
rules:
  - id: R1
    action: invalid
    cvss_min: 9.0
`))
	if err == nil {
		t.Error("expected error for invalid action")
	}
}

func TestParsePolicy_NoRules(t *testing.T) {
	_, err := ParsePolicy([]byte(`
name: test
rules: []
`))
	if err == nil {
		t.Error("expected error for empty rules")
	}
}

// ---------- default policy ----------

func TestDefaultPolicy(t *testing.T) {
	policy := DefaultPolicy()
	if policy.Name == "" {
		t.Error("default policy should have a name")
	}
	if len(policy.Rules) == 0 {
		t.Error("default policy should have rules")
	}

	// Verify GATE-001 exists (critical block).
	found := false
	for _, r := range policy.Rules {
		if r.ID == "GATE-001" && r.CVSSMin == 9.0 && r.Action == "block" {
			found = true
		}
	}
	if !found {
		t.Error("default policy should include GATE-001 (CVSS >= 9.0 block)")
	}
}

// ---------- verdict metadata ----------

func TestVerdict_MetadataPresent(t *testing.T) {
	engine := defaultEngine()
	verdict := engine.Evaluate(nil, nil, nil)

	if verdict.PolicyUsed == "" {
		t.Error("PolicyUsed should not be empty")
	}
	if verdict.EvaluatedAt == "" {
		t.Error("EvaluatedAt should not be empty")
	}
	if verdict.Summary == "" {
		t.Error("Summary should not be empty")
	}
}

// ---------- acceptance criteria ----------

func TestAcceptance_CriticalBlock(t *testing.T) {
	// Deploy with redis@6.2.19 (CVSS 10.0) -> exit 1.
	engine := defaultEngine()
	verdict := engine.Evaluate(
		[]CVEMatch{{CVEID: "CVE-2025-49844", CVSS: 10.0, Severity: "CRITICAL"}},
		nil,
		nil,
	)
	if verdict.ExitCode != GateExitBlocked {
		t.Errorf("redis@6.2.19 should be blocked, ExitCode = %d", verdict.ExitCode)
	}
}

func TestAcceptance_FixedPasses(t *testing.T) {
	// Deploy with redis@6.2.20 (fixed) -> exit 0.
	engine := defaultEngine()
	verdict := engine.Evaluate(nil, nil, nil)
	if verdict.ExitCode != GateExitPass {
		t.Errorf("fixed redis should pass, ExitCode = %d", verdict.ExitCode)
	}
}

func TestAcceptance_CustomPolicyBlocksCVSS5(t *testing.T) {
	policy := customPolicy([]GateRule{
		{ID: "CUSTOM-1", Name: "Block CVSS >= 5.0", Action: "block", CVSSMin: 5.0},
	})
	engine := NewGatePolicyEngine(policy)
	verdict := engine.Evaluate(
		[]CVEMatch{{CVEID: "CVE-2024-MED", CVSS: 5.5, Severity: "MEDIUM"}},
		nil,
		nil,
	)
	if verdict.Pass {
		t.Error("custom policy blocking CVSS >= 5.0 should block CVSS 5.5")
	}
}

func TestAcceptance_OverrideWithAudit(t *testing.T) {
	policy := DefaultPolicy()
	policy.Overrides = []GateOverride{
		{
			CVEID:         "CVE-2025-49844",
			Justification: "Accepted risk: no redis access from internet",
			ApprovedBy:    "ciso@acme.com",
		},
	}
	engine := NewGatePolicyEngine(policy)

	verdict := engine.Evaluate(
		[]CVEMatch{{CVEID: "CVE-2025-49844", CVSS: 10.0, Severity: "CRITICAL"}},
		nil,
		nil,
	)

	if !verdict.Pass {
		t.Error("overridden critical CVE should pass")
	}
	if len(verdict.Overridden) == 0 {
		t.Fatal("expected override audit entry")
	}
	if verdict.Overridden[0].ApprovedBy != "ciso@acme.com" {
		t.Errorf("ApprovedBy = %q", verdict.Overridden[0].ApprovedBy)
	}
}

// ---------- exploit-triggered blocks ----------

func TestGatePolicyEngine_ExploitBlock(t *testing.T) {
	engine := defaultEngine()
	verdict := engine.Evaluate(
		[]CVEMatch{{CVEID: "CVE-2024-POC", CVSS: 8.0, Severity: "HIGH"}},
		[]ExploitContext{{CVEID: "CVE-2024-POC", HasPublicExploit: true, CVSS: 8.0}},
		nil,
	)

	// GATE-004 should trigger: has_exploit + CVSS >= 7.0.
	found := false
	for _, b := range verdict.Blocked {
		if b.RuleID == "GATE-004" {
			found = true
		}
	}
	if !found {
		t.Error("GATE-004 should block CVE with public exploit + CVSS >= 7.0")
	}
}
