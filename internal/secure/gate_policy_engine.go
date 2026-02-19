package secure

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// ---------- exit codes ----------

const (
	GateExitPass    = 0
	GateExitBlocked = 1
	GateExitWarn    = 2
)

// ---------- domain types ----------

// GatePolicy defines the CI/CD gate configuration.
type GatePolicy struct {
	Name        string       `yaml:"name" json:"name"`
	Version     string       `yaml:"version" json:"version"`
	Description string       `yaml:"description" json:"description"`
	Rules       []GateRule   `yaml:"rules" json:"rules"`
	Overrides   []GateOverride `yaml:"overrides,omitempty" json:"overrides,omitempty"`
}

// GateRule is a single policy rule that determines pass/block/warn.
type GateRule struct {
	ID          string  `yaml:"id" json:"id"`
	Name        string  `yaml:"name" json:"name"`
	Action      string  `yaml:"action" json:"action"`        // "block" or "warn"
	CVSSMin     float64 `yaml:"cvss_min" json:"cvss_min"`    // Minimum CVSS to trigger
	CISAKEVOnly bool    `yaml:"cisa_kev_only" json:"cisa_kev_only"` // Only for KEV entries
	SystemType  string  `yaml:"system_type,omitempty" json:"system_type,omitempty"` // e.g. "financial"
	HasExploit  bool    `yaml:"has_exploit,omitempty" json:"has_exploit,omitempty"`
}

// GateOverride allows bypassing a block with justification.
type GateOverride struct {
	CVEID         string `yaml:"cve_id" json:"cve_id"`
	Justification string `yaml:"justification" json:"justification"`
	ApprovedBy    string `yaml:"approved_by" json:"approved_by"`
	ExpiresAt     string `yaml:"expires_at,omitempty" json:"expires_at,omitempty"`
}

// GateVerdict is the pass/fail output of the gate policy engine.
type GateVerdict struct {
	Pass       bool            `json:"pass"`
	ExitCode   int             `json:"exit_code"`
	Blocked    []GateBlock     `json:"blocked,omitempty"`
	Warnings   []GateWarning   `json:"warnings,omitempty"`
	Overridden []GateOverridden `json:"overridden,omitempty"`
	PolicyUsed string          `json:"policy_used"`
	Strict     bool            `json:"strict"`
	EvaluatedAt string         `json:"evaluated_at"`
	Summary    string          `json:"summary"`
}

// GateBlock describes a single blocking finding.
type GateBlock struct {
	CVEID      string  `json:"cve_id"`
	CVSS       float64 `json:"cvss"`
	RuleID     string  `json:"rule_id"`
	RuleName   string  `json:"rule_name"`
	Reason     string  `json:"reason"`
}

// GateWarning describes a warning-level finding.
type GateWarning struct {
	CVEID      string  `json:"cve_id"`
	CVSS       float64 `json:"cvss"`
	RuleID     string  `json:"rule_id"`
	RuleName   string  `json:"rule_name"`
	Reason     string  `json:"reason"`
}

// GateOverridden records an overridden block.
type GateOverridden struct {
	CVEID         string `json:"cve_id"`
	RuleID        string `json:"rule_id"`
	Justification string `json:"justification"`
	ApprovedBy    string `json:"approved_by"`
}

// ---------- default policy ----------

// DefaultPolicy returns the standard Haiphen gate policy.
func DefaultPolicy() *GatePolicy {
	return &GatePolicy{
		Name:        "haiphen-default",
		Version:     "1.0.0",
		Description: "Default Haiphen CI/CD security gate policy",
		Rules: []GateRule{
			{
				ID:      "GATE-001",
				Name:    "Critical vulnerability block",
				Action:  "block",
				CVSSMin: 9.0,
			},
			{
				ID:      "GATE-002",
				Name:    "CISA KEV emergency block",
				Action:  "block",
				CISAKEVOnly: true,
			},
			{
				ID:         "GATE-003",
				Name:       "High vulnerability block for financial systems",
				Action:     "block",
				CVSSMin:    7.0,
				SystemType: "financial",
			},
			{
				ID:      "GATE-004",
				Name:    "Known exploit block",
				Action:  "block",
				HasExploit: true,
				CVSSMin: 7.0,
			},
			{
				ID:      "GATE-005",
				Name:    "Medium vulnerability warning",
				Action:  "warn",
				CVSSMin: 4.0,
			},
		},
	}
}

// LoadPolicyFromFile reads a YAML policy file.
func LoadPolicyFromFile(path string) (*GatePolicy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read policy file: %w", err)
	}
	return ParsePolicy(data)
}

// ParsePolicy parses a YAML policy document.
func ParsePolicy(data []byte) (*GatePolicy, error) {
	var policy GatePolicy
	if err := yaml.Unmarshal(data, &policy); err != nil {
		return nil, fmt.Errorf("parse policy YAML: %w", err)
	}
	if policy.Name == "" {
		return nil, fmt.Errorf("policy must have a name")
	}
	if len(policy.Rules) == 0 {
		return nil, fmt.Errorf("policy must have at least one rule")
	}
	for i, r := range policy.Rules {
		if r.ID == "" {
			policy.Rules[i].ID = fmt.Sprintf("RULE-%03d", i+1)
		}
		if r.Action != "block" && r.Action != "warn" {
			return nil, fmt.Errorf("rule %s: action must be 'block' or 'warn', got %q", r.ID, r.Action)
		}
	}
	return &policy, nil
}

// ---------- engine ----------

// GatePolicyEngine evaluates security findings against a policy to produce
// a pass/fail verdict for CI/CD gates.
type GatePolicyEngine struct {
	policy     *GatePolicy
	strict     bool
	systemType string
}

// NewGatePolicyEngine creates a gate policy engine.
func NewGatePolicyEngine(policy *GatePolicy) *GatePolicyEngine {
	if policy == nil {
		policy = DefaultPolicy()
	}
	return &GatePolicyEngine{
		policy: policy,
	}
}

// SetStrict enables strict mode: warnings become blocks.
func (gpe *GatePolicyEngine) SetStrict(strict bool) {
	gpe.strict = strict
}

// SetSystemType sets the system type for system-specific rules.
func (gpe *GatePolicyEngine) SetSystemType(sysType string) {
	gpe.systemType = sysType
}

// Evaluate runs the gate policy against scan results and exploit context.
func (gpe *GatePolicyEngine) Evaluate(
	matches []CVEMatch,
	exploitContexts []ExploitContext,
	complianceViolations []ComplianceViolation,
) *GateVerdict {
	verdict := &GateVerdict{
		PolicyUsed:  gpe.policy.Name,
		Strict:      gpe.strict,
		EvaluatedAt: time.Now().UTC().Format(time.RFC3339),
	}

	// Build exploit context lookup.
	ecMap := make(map[string]*ExploitContext)
	for i := range exploitContexts {
		ecMap[exploitContexts[i].CVEID] = &exploitContexts[i]
	}

	// Build override lookup.
	overrides := make(map[string]*GateOverride)
	for i := range gpe.policy.Overrides {
		ov := &gpe.policy.Overrides[i]
		// Check if override has expired.
		if ov.ExpiresAt != "" {
			expires, err := time.Parse(time.RFC3339, ov.ExpiresAt)
			if err == nil && time.Now().After(expires) {
				continue // Override expired.
			}
		}
		overrides[ov.CVEID] = ov
	}

	// Track which CVEs have already been blocked to avoid duplication.
	blockedCVEs := make(map[string]bool)

	for _, m := range matches {
		ec := ecMap[m.CVEID]

		for _, rule := range gpe.policy.Rules {
			if !gpe.ruleApplies(rule, m, ec) {
				continue
			}

			// Check for override.
			if ov, ok := overrides[m.CVEID]; ok {
				verdict.Overridden = append(verdict.Overridden, GateOverridden{
					CVEID:         m.CVEID,
					RuleID:        rule.ID,
					Justification: ov.Justification,
					ApprovedBy:    ov.ApprovedBy,
				})
				continue
			}

			action := rule.Action
			if gpe.strict && action == "warn" {
				action = "block"
			}

			switch action {
			case "block":
				if !blockedCVEs[m.CVEID+":"+rule.ID] {
					verdict.Blocked = append(verdict.Blocked, GateBlock{
						CVEID:    m.CVEID,
						CVSS:     m.CVSS,
						RuleID:   rule.ID,
						RuleName: rule.Name,
						Reason:   buildReason(rule, m, ec),
					})
					blockedCVEs[m.CVEID+":"+rule.ID] = true
				}
			case "warn":
				verdict.Warnings = append(verdict.Warnings, GateWarning{
					CVEID:    m.CVEID,
					CVSS:     m.CVSS,
					RuleID:   rule.ID,
					RuleName: rule.Name,
					Reason:   buildReason(rule, m, ec),
				})
			}
		}
	}

	// Determine final verdict.
	if len(verdict.Blocked) > 0 {
		verdict.Pass = false
		verdict.ExitCode = GateExitBlocked
		verdict.Summary = fmt.Sprintf("BLOCKED: %d finding(s) violate policy %q", len(verdict.Blocked), gpe.policy.Name)
	} else if len(verdict.Warnings) > 0 {
		verdict.Pass = true
		verdict.ExitCode = GateExitWarn
		verdict.Summary = fmt.Sprintf("WARN: %d warning(s) — deploy allowed with caution", len(verdict.Warnings))
	} else {
		verdict.Pass = true
		verdict.ExitCode = GateExitPass
		verdict.Summary = fmt.Sprintf("PASS: No findings violate policy %q", gpe.policy.Name)
	}

	return verdict
}

// ---------- rule evaluation ----------

func (gpe *GatePolicyEngine) ruleApplies(rule GateRule, m CVEMatch, ec *ExploitContext) bool {
	// CISA KEV-only rule.
	if rule.CISAKEVOnly {
		if ec == nil || !ec.InCISAKEV {
			return false
		}
		return true
	}

	// CVSS threshold.
	if rule.CVSSMin > 0 && m.CVSS < rule.CVSSMin {
		return false
	}

	// System type filter.
	if rule.SystemType != "" && gpe.systemType != rule.SystemType {
		return false
	}

	// Public exploit filter.
	if rule.HasExploit {
		if ec == nil || !ec.HasPublicExploit {
			return false
		}
	}

	return true
}

func buildReason(rule GateRule, m CVEMatch, ec *ExploitContext) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("%s (CVSS %.1f)", m.CVEID, m.CVSS))

	if rule.CISAKEVOnly {
		parts = append(parts, "in CISA KEV catalog")
	}
	if rule.HasExploit && ec != nil && ec.HasPublicExploit {
		parts = append(parts, "has known public exploit")
	}
	if rule.SystemType != "" {
		parts = append(parts, fmt.Sprintf("applies to %s systems", rule.SystemType))
	}
	if ec != nil && ec.EPSSScore > 0 {
		parts = append(parts, fmt.Sprintf("EPSS: %.2f%%", ec.EPSSScore*100))
	}

	return strings.Join(parts, " — ")
}
