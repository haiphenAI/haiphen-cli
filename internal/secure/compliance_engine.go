package secure

import (
	"fmt"
	"strings"
	"time"
)

// ---------- domain types ----------

// Framework represents a regulatory/compliance framework.
type Framework string

const (
	FrameworkPCIDSS   Framework = "PCI-DSS"
	FrameworkSOC2     Framework = "SOC2"
	FrameworkSEC15c35 Framework = "SEC-15c3-5"
	FrameworkNIST     Framework = "NIST-CSF"
	FrameworkCIS      Framework = "CIS"
	FrameworkMiFIDII  Framework = "MiFID-II"
	FrameworkIEC62443 Framework = "IEC-62443"
)

// AllFrameworks returns the full set of supported frameworks.
func AllFrameworks() []Framework {
	return []Framework{
		FrameworkPCIDSS,
		FrameworkSOC2,
		FrameworkSEC15c35,
		FrameworkNIST,
		FrameworkCIS,
		FrameworkMiFIDII,
		FrameworkIEC62443,
	}
}

// DefaultFinancialFrameworks returns frameworks relevant to financial systems.
func DefaultFinancialFrameworks() []Framework {
	return []Framework{
		FrameworkPCIDSS,
		FrameworkSOC2,
		FrameworkSEC15c35,
	}
}

// ComplianceViolation maps a vulnerability finding to a specific regulatory control.
type ComplianceViolation struct {
	Framework   Framework `json:"framework"`
	ControlID   string    `json:"control_id"`
	ControlName string    `json:"control_name"`
	Severity    string    `json:"severity"`    // CRITICAL, HIGH, MEDIUM, LOW
	SLAHours    int       `json:"sla_hours"`   // Remediation SLA in hours
	SLALabel    string    `json:"sla_label"`   // Human-readable SLA
	Evidence    string    `json:"evidence"`    // Machine-readable evidence
	CVEID       string    `json:"cve_id"`
	CVSSScore   float64   `json:"cvss_score"`
}

// ComplianceReport is the aggregate output of the compliance engine.
type ComplianceReport struct {
	Violations     []ComplianceViolation `json:"violations"`
	Frameworks     []Framework           `json:"frameworks_checked"`
	TotalViolations int                  `json:"total_violations"`
	CriticalCount  int                   `json:"critical_count"`
	HighCount      int                   `json:"high_count"`
	MediumCount    int                   `json:"medium_count"`
	LowCount       int                   `json:"low_count"`
	GeneratedAt    string                `json:"generated_at"`
}

// ---------- control mappings ----------

// controlMapping defines which frameworks/controls a finding maps to.
type controlMapping struct {
	Framework   Framework
	ControlID   string
	ControlName string
	Condition   func(m CVEMatch, ec *ExploitContext) bool
}

// buildControlMappings returns the full set of control mappings.
// Each mapping has a condition function that determines whether a finding triggers it.
func buildControlMappings() []controlMapping {
	return []controlMapping{
		// PCI-DSS 6.5 — Secure software development
		{
			Framework:   FrameworkPCIDSS,
			ControlID:   "6.5",
			ControlName: "Address common coding vulnerabilities in software-development processes",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 4.0 // Any MEDIUM+ vulnerability
			},
		},
		// PCI-DSS 6.2 — Patch management
		{
			Framework:   FrameworkPCIDSS,
			ControlID:   "6.2",
			ControlName: "Ensure system components are protected from known vulnerabilities by installing applicable vendor-supplied security patches",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 7.0 && m.FixedVersion != "" // HIGH+ with fix available
			},
		},
		// PCI-DSS 11.2 — Vulnerability scanning
		{
			Framework:   FrameworkPCIDSS,
			ControlID:   "11.2",
			ControlName: "Run internal and external network vulnerability scans at least quarterly",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 4.0 // Any scannable vulnerability
			},
		},
		// SOC2 CC7.1 — Detection and monitoring
		{
			Framework:   FrameworkSOC2,
			ControlID:   "CC7.1",
			ControlName: "To meet its objectives, the entity uses detection and monitoring procedures to identify changes to configurations that result in the introduction of new vulnerabilities",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 7.0 // HIGH+
			},
		},
		// SOC2 CC7.2 — Monitoring for anomalies
		{
			Framework:   FrameworkSOC2,
			ControlID:   "CC7.2",
			ControlName: "The entity monitors system components for anomalies that are indicative of malicious acts, natural disasters, and errors",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return ec != nil && ec.InCISAKEV // Actively exploited
			},
		},
		// SOC2 CC6.1 — Logical access security
		{
			Framework:   FrameworkSOC2,
			ControlID:   "CC6.1",
			ControlName: "Logical access security software, infrastructure, and architectures have been implemented to support authorized access and prevent unauthorized access",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 9.0 // CRITICAL
			},
		},
		// SEC 15c3-5 — Market access risk management
		{
			Framework:   FrameworkSEC15c35,
			ControlID:   "15c3-5(c)(1)(i)",
			ControlName: "Risk management controls for market access — Pre-trade risk controls",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 7.0 && isTradingRelated(m)
			},
		},
		// SEC 15c3-5 — Technology governance
		{
			Framework:   FrameworkSEC15c35,
			ControlID:   "15c3-5(e)",
			ControlName: "Technology governance — Regular review and testing of controls",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 9.0 // CRITICAL in any trading-adjacent system
			},
		},
		// NIST CSF — Identify
		{
			Framework:   FrameworkNIST,
			ControlID:   "ID.RA-1",
			ControlName: "Asset vulnerabilities are identified and documented",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return true // All findings are relevant
			},
		},
		// NIST CSF — Protect
		{
			Framework:   FrameworkNIST,
			ControlID:   "PR.IP-12",
			ControlName: "A vulnerability management plan is developed and implemented",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 7.0 && m.FixedVersion != ""
			},
		},
		// NIST CSF — Detect
		{
			Framework:   FrameworkNIST,
			ControlID:   "DE.CM-8",
			ControlName: "Vulnerability scans are performed",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 4.0
			},
		},
		// CIS Control 7 — Continuous Vulnerability Management
		{
			Framework:   FrameworkCIS,
			ControlID:   "7.1",
			ControlName: "Establish and Maintain a Vulnerability Management Process",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 4.0
			},
		},
		// CIS Control 7.4 — Automated patching
		{
			Framework:   FrameworkCIS,
			ControlID:   "7.4",
			ControlName: "Perform Automated Application Patch Management",
			Condition: func(m CVEMatch, ec *ExploitContext) bool {
				return m.CVSS >= 7.0 && m.FixedVersion != ""
			},
		},
	}
}

// isTradingRelated determines if a CVE is likely related to trading systems.
func isTradingRelated(m CVEMatch) bool {
	keywords := []string{
		"trading", "execution", "order", "fix protocol", "matching",
		"broker", "custodian", "portfolio", "payment", "ledger",
		"settlement", "redis", "database", "network",
	}
	lower := strings.ToLower(m.CVEID + " " + m.AffectedRange + " " + m.Source)
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	// All infrastructure vulnerabilities are trading-related in financial context.
	return m.CVSS >= 9.0
}

// ---------- engine ----------

// ComplianceEngine maps vulnerability findings to regulatory framework violations.
type ComplianceEngine struct {
	mappings []controlMapping
}

// NewComplianceEngine creates a compliance engine with the full control mapping set.
func NewComplianceEngine() *ComplianceEngine {
	return &ComplianceEngine{
		mappings: buildControlMappings(),
	}
}

// Evaluate maps scan findings + exploit context to compliance violations for
// the specified frameworks. If frameworks is nil/empty, all frameworks are checked.
func (ce *ComplianceEngine) Evaluate(
	matches []CVEMatch,
	exploitContexts []ExploitContext,
	frameworks []Framework,
) *ComplianceReport {
	report := &ComplianceReport{
		Frameworks:  frameworks,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}

	if len(frameworks) == 0 {
		frameworks = AllFrameworks()
		report.Frameworks = frameworks
	}

	// Build exploit context lookup by CVE ID.
	ecMap := make(map[string]*ExploitContext, len(exploitContexts))
	for i := range exploitContexts {
		ecMap[exploitContexts[i].CVEID] = &exploitContexts[i]
	}

	// Build framework set for filtering.
	fwSet := make(map[Framework]bool, len(frameworks))
	for _, fw := range frameworks {
		fwSet[fw] = true
	}

	// Track unique violations to avoid duplicates (same CVE + same control).
	seen := make(map[string]bool)

	for _, m := range matches {
		ec := ecMap[m.CVEID]

		for _, mapping := range ce.mappings {
			if !fwSet[mapping.Framework] {
				continue
			}

			if !mapping.Condition(m, ec) {
				continue
			}

			key := fmt.Sprintf("%s:%s:%s", m.CVEID, mapping.Framework, mapping.ControlID)
			if seen[key] {
				continue
			}
			seen[key] = true

			slaHours, slaLabel := computeSLA(m.CVSS)

			violation := ComplianceViolation{
				Framework:   mapping.Framework,
				ControlID:   mapping.ControlID,
				ControlName: mapping.ControlName,
				Severity:    cvssToSeverity(m.CVSS),
				SLAHours:    slaHours,
				SLALabel:    slaLabel,
				Evidence:    buildEvidence(m, ec),
				CVEID:       m.CVEID,
				CVSSScore:   m.CVSS,
			}

			report.Violations = append(report.Violations, violation)
		}
	}

	// Count by severity.
	for _, v := range report.Violations {
		switch v.Severity {
		case "CRITICAL":
			report.CriticalCount++
		case "HIGH":
			report.HighCount++
		case "MEDIUM":
			report.MediumCount++
		case "LOW":
			report.LowCount++
		}
	}
	report.TotalViolations = len(report.Violations)

	return report
}

// EvaluateSingle evaluates a single CVE match against all frameworks.
func (ce *ComplianceEngine) EvaluateSingle(
	match CVEMatch,
	ec *ExploitContext,
	frameworks []Framework,
) []ComplianceViolation {
	ecs := []ExploitContext{}
	if ec != nil {
		ecs = append(ecs, *ec)
	}
	report := ce.Evaluate([]CVEMatch{match}, ecs, frameworks)
	return report.Violations
}

// ---------- SLA computation ----------

// computeSLA returns remediation SLA based on CVSS severity.
func computeSLA(cvss float64) (hours int, label string) {
	switch {
	case cvss >= 9.0:
		return 24, "24 hours"
	case cvss >= 7.0:
		return 168, "7 days"
	case cvss >= 4.0:
		return 720, "30 days"
	default:
		return 2160, "90 days"
	}
}

// ---------- evidence generation ----------

func buildEvidence(m CVEMatch, ec *ExploitContext) string {
	var parts []string
	parts = append(parts, fmt.Sprintf("cve=%s", m.CVEID))
	parts = append(parts, fmt.Sprintf("cvss=%.1f", m.CVSS))
	parts = append(parts, fmt.Sprintf("severity=%s", cvssToSeverity(m.CVSS)))
	parts = append(parts, fmt.Sprintf("source=%s", m.Source))

	if m.FixedVersion != "" {
		parts = append(parts, fmt.Sprintf("fix_available=%s", m.FixedVersion))
	}
	if m.AffectedRange != "" {
		parts = append(parts, fmt.Sprintf("affected=%s", m.AffectedRange))
	}
	if ec != nil {
		if ec.InCISAKEV {
			parts = append(parts, "cisa_kev=true")
		}
		if ec.EPSSScore > 0 {
			parts = append(parts, fmt.Sprintf("epss=%.4f", ec.EPSSScore))
		}
		if ec.HasPublicExploit {
			parts = append(parts, "public_exploit=true")
		}
	}

	return strings.Join(parts, "; ")
}
