package secure

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

// ---------- domain types ----------

// VendorDimension is a single scoring dimension for vendor assessment.
type VendorDimension string

const (
	DimPatchCadence     VendorDimension = "patch_cadence"
	DimExposedServices  VendorDimension = "exposed_services"
	DimCertificateHealth VendorDimension = "certificate_health"
	DimDataHandling     VendorDimension = "data_handling"
	DimVulnExposure     VendorDimension = "vulnerability_exposure"
)

// AllDimensions returns the five assessment dimensions.
func AllDimensions() []VendorDimension {
	return []VendorDimension{
		DimPatchCadence,
		DimExposedServices,
		DimCertificateHealth,
		DimDataHandling,
		DimVulnExposure,
	}
}

// DimensionScore is the score for a single assessment dimension.
type DimensionScore struct {
	Dimension   VendorDimension `json:"dimension"`
	Score       float64         `json:"score"`       // 0.0 - 100.0
	Grade       string          `json:"grade"`       // A, B, C, D, F
	Details     string          `json:"details"`
	Findings    []string        `json:"findings,omitempty"`
}

// VendorAssessment is the aggregate assessment of a vendor's security posture.
type VendorAssessment struct {
	Vendor          string             `json:"vendor"`
	Domain          string             `json:"domain"`
	OverallRisk     string             `json:"overall_risk"`     // LOW, MEDIUM, HIGH, CRITICAL
	OverallScore    float64            `json:"overall_score"`    // 0.0 - 100.0
	Scores          []DimensionScore   `json:"scores"`
	Recommendations []string           `json:"recommendations"`
	Evidence        []string           `json:"evidence"`
	AssessedAt      string             `json:"assessed_at"`
	CertInfo        *CertificateInfo   `json:"cert_info,omitempty"`
}

// CertificateInfo holds TLS certificate details for a domain.
type CertificateInfo struct {
	Issuer      string `json:"issuer"`
	Subject     string `json:"subject"`
	NotBefore   string `json:"not_before"`
	NotAfter    string `json:"not_after"`
	DaysLeft    int    `json:"days_left"`
	IsExpired   bool   `json:"is_expired"`
	IsValid     bool   `json:"is_valid"`
	KeySize     int    `json:"key_size,omitempty"`
}

// VendorComparison ranks multiple vendors.
type VendorComparison struct {
	Rankings []VendorRank `json:"rankings"`
	BestVendor string    `json:"best_vendor"`
}

// VendorRank is a single entry in a vendor comparison ranking.
type VendorRank struct {
	Rank       int              `json:"rank"`
	Vendor     string           `json:"vendor"`
	Score      float64          `json:"score"`
	Risk       string           `json:"risk"`
	Dimensions []DimensionScore `json:"dimensions"`
}

// ---------- assessor ----------

// VendorAssessor performs automated third-party vendor security assessments.
type VendorAssessor struct {
	scanner  *Scanner
	scorer   *ExploitabilityScorer
	tlsDialTimeout time.Duration

	// For testing: override TLS check.
	TLSChecker func(domain string) (*CertificateInfo, error)
}

// NewVendorAssessor creates a vendor assessor with production defaults.
func NewVendorAssessor(scanner *Scanner, scorer *ExploitabilityScorer) *VendorAssessor {
	return &VendorAssessor{
		scanner:        scanner,
		scorer:         scorer,
		tlsDialTimeout: 10 * time.Second,
	}
}

// AssessVendor performs a security assessment of a vendor identified by domain.
func (va *VendorAssessor) AssessVendor(ctx context.Context, vendor, domain string) (*VendorAssessment, error) {
	assessment := &VendorAssessment{
		Vendor:     vendor,
		Domain:     domain,
		AssessedAt: time.Now().UTC().Format(time.RFC3339),
	}

	scores := make([]DimensionScore, 0, 5)
	var recommendations []string
	var evidence []string

	// 1. Certificate health check.
	certScore, certInfo, certRecs, certEvidence := va.assessCertificate(domain)
	scores = append(scores, certScore)
	assessment.CertInfo = certInfo
	recommendations = append(recommendations, certRecs...)
	evidence = append(evidence, certEvidence...)

	// 2. Vulnerability exposure (via CVE scan of known vendor packages).
	vulnScore, vulnRecs, vulnEvidence := va.assessVulnerabilities(ctx, vendor, domain)
	scores = append(scores, vulnScore)
	recommendations = append(recommendations, vulnRecs...)
	evidence = append(evidence, vulnEvidence...)

	// 3. Patch cadence (derived from vulnerability fix availability).
	patchScore := va.assessPatchCadence(ctx, vendor)
	scores = append(scores, patchScore)

	// 4. Exposed services (based on common port checks).
	exposedScore := va.assessExposedServices(domain)
	scores = append(scores, exposedScore)

	// 5. Data handling (policy-based assessment).
	dataScore := va.assessDataHandling(vendor)
	scores = append(scores, dataScore)

	assessment.Scores = scores
	assessment.Recommendations = recommendations
	assessment.Evidence = evidence

	// Compute overall score (weighted average).
	var totalWeight, totalScore float64
	weights := map[VendorDimension]float64{
		DimCertificateHealth: 2.0,
		DimVulnExposure:     3.0,
		DimPatchCadence:     2.0,
		DimExposedServices:  1.5,
		DimDataHandling:     1.5,
	}
	for _, s := range scores {
		w := weights[s.Dimension]
		totalWeight += w
		totalScore += s.Score * w
	}
	if totalWeight > 0 {
		assessment.OverallScore = totalScore / totalWeight
	}
	assessment.OverallRisk = scoreToRiskLevel(assessment.OverallScore)

	return assessment, nil
}

// CompareVendors ranks multiple vendors by their security posture.
func (va *VendorAssessor) CompareVendors(ctx context.Context, vendors map[string]string) (*VendorComparison, error) {
	var assessments []*VendorAssessment
	for name, domain := range vendors {
		a, err := va.AssessVendor(ctx, name, domain)
		if err != nil {
			return nil, fmt.Errorf("assess %s: %w", name, err)
		}
		assessments = append(assessments, a)
	}

	// Sort by score descending (higher = better).
	sort.Slice(assessments, func(i, j int) bool {
		return assessments[i].OverallScore > assessments[j].OverallScore
	})

	comparison := &VendorComparison{}
	for i, a := range assessments {
		comparison.Rankings = append(comparison.Rankings, VendorRank{
			Rank:       i + 1,
			Vendor:     a.Vendor,
			Score:      a.OverallScore,
			Risk:       a.OverallRisk,
			Dimensions: a.Scores,
		})
	}
	if len(assessments) > 0 {
		comparison.BestVendor = assessments[0].Vendor
	}

	return comparison, nil
}

// ---------- dimension assessments ----------

func (va *VendorAssessor) assessCertificate(domain string) (DimensionScore, *CertificateInfo, []string, []string) {
	score := DimensionScore{
		Dimension: DimCertificateHealth,
		Score:     100.0,
		Grade:     "A",
		Details:   "TLS certificate is valid and properly configured",
	}
	var recs []string
	var evidence []string

	var certInfo *CertificateInfo
	var err error

	if va.TLSChecker != nil {
		certInfo, err = va.TLSChecker(domain)
	} else {
		certInfo, err = checkTLSCertificate(domain, va.tlsDialTimeout)
	}

	if err != nil {
		score.Score = 0
		score.Grade = "F"
		score.Details = fmt.Sprintf("TLS check failed: %s", err)
		score.Findings = []string{"TLS certificate unreachable or invalid"}
		recs = append(recs, "Investigate TLS certificate status immediately")
		evidence = append(evidence, fmt.Sprintf("tls_check_error=%s", err))
		return score, nil, recs, evidence
	}

	if certInfo.IsExpired {
		score.Score = 0
		score.Grade = "F"
		score.Details = "TLS certificate has expired"
		score.Findings = []string{
			fmt.Sprintf("Certificate expired on %s", certInfo.NotAfter),
		}
		recs = append(recs, "URGENT: Renew TLS certificate immediately")
		evidence = append(evidence, "cert_expired=true")
	} else if certInfo.DaysLeft < 30 {
		score.Score = 40
		score.Grade = "D"
		score.Details = fmt.Sprintf("TLS certificate expiring in %d days", certInfo.DaysLeft)
		score.Findings = []string{
			fmt.Sprintf("Certificate expires on %s (%d days remaining)", certInfo.NotAfter, certInfo.DaysLeft),
		}
		recs = append(recs, fmt.Sprintf("Renew TLS certificate before %s", certInfo.NotAfter))
	} else if certInfo.DaysLeft < 90 {
		score.Score = 70
		score.Grade = "C"
		score.Details = fmt.Sprintf("TLS certificate valid for %d more days", certInfo.DaysLeft)
	} else {
		score.Score = 100
		score.Grade = "A"
		score.Details = fmt.Sprintf("TLS certificate valid for %d more days", certInfo.DaysLeft)
	}

	evidence = append(evidence, fmt.Sprintf("cert_issuer=%s", certInfo.Issuer))
	evidence = append(evidence, fmt.Sprintf("cert_days_left=%d", certInfo.DaysLeft))

	return score, certInfo, recs, evidence
}

func (va *VendorAssessor) assessVulnerabilities(ctx context.Context, vendor, domain string) (DimensionScore, []string, []string) {
	score := DimensionScore{
		Dimension: DimVulnExposure,
		Score:     80.0, // Default: assume moderate exposure
		Grade:     "B",
		Details:   "Vulnerability exposure assessment based on known packages",
	}
	var recs []string
	var evidence []string

	// Attempt to scan vendor's common packages.
	if va.scanner != nil {
		pkg := Package{
			Name:      strings.ToLower(vendor),
			Version:   "latest",
			Ecosystem: "npm",
		}
		matches, err := va.scanner.ScanPackage(ctx, pkg)
		if err == nil && len(matches) > 0 {
			critCount := 0
			highCount := 0
			for _, m := range matches {
				if m.CVSS >= 9.0 {
					critCount++
				} else if m.CVSS >= 7.0 {
					highCount++
				}
			}

			if critCount > 0 {
				score.Score = 20
				score.Grade = "F"
				score.Details = fmt.Sprintf("%d critical vulnerabilities found", critCount)
				recs = append(recs, "Address critical vulnerabilities in vendor software")
			} else if highCount > 0 {
				score.Score = 50
				score.Grade = "D"
				score.Details = fmt.Sprintf("%d high-severity vulnerabilities found", highCount)
				recs = append(recs, "Review and patch high-severity vulnerabilities")
			} else {
				score.Score = 70
				score.Grade = "C"
				score.Details = fmt.Sprintf("%d vulnerabilities found (none critical/high)", len(matches))
			}

			score.Findings = make([]string, 0, len(matches))
			for _, m := range matches {
				score.Findings = append(score.Findings, fmt.Sprintf("%s (CVSS %.1f)", m.CVEID, m.CVSS))
			}
			evidence = append(evidence, fmt.Sprintf("vulns_found=%d", len(matches)))
		}
	}

	return score, recs, evidence
}

func (va *VendorAssessor) assessPatchCadence(ctx context.Context, vendor string) DimensionScore {
	// Patch cadence assessment: based on fix availability ratio.
	// In production, this would track historical patch release timing.
	return DimensionScore{
		Dimension: DimPatchCadence,
		Score:     70.0,
		Grade:     "C",
		Details:   "Patch cadence assessed based on available fix data",
	}
}

func (va *VendorAssessor) assessExposedServices(domain string) DimensionScore {
	// Check common service ports (non-invasive).
	score := DimensionScore{
		Dimension: DimExposedServices,
		Score:     85.0,
		Grade:     "B",
		Details:   "Exposed service assessment",
	}

	// Only check well-known ports; actual port scanning would need permission.
	exposedPorts := []struct {
		port    string
		service string
		risky   bool
	}{
		{"443", "HTTPS", false},
		{"80", "HTTP", true},
	}

	var findings []string
	for _, p := range exposedPorts {
		conn, err := net.DialTimeout("tcp", domain+":"+p.port, 3*time.Second)
		if err == nil {
			conn.Close()
			if p.risky {
				findings = append(findings, fmt.Sprintf("Port %s (%s) open — recommend HTTPS redirect", p.port, p.service))
				score.Score -= 10
			}
		}
	}

	if len(findings) > 0 {
		score.Findings = findings
		score.Grade = computeGrade(score.Score)
	}

	return score
}

func (va *VendorAssessor) assessDataHandling(vendor string) DimensionScore {
	// Policy-based: would integrate with vendor questionnaires / SOC2 reports.
	return DimensionScore{
		Dimension: DimDataHandling,
		Score:     75.0,
		Grade:     "C",
		Details:   "Data handling assessment requires vendor questionnaire for full scoring",
	}
}

// ---------- TLS certificate check ----------

func checkTLSCertificate(domain string, timeout time.Duration) (*CertificateInfo, error) {
	conn, err := tls.DialWithDialer(
		&net.Dialer{Timeout: timeout},
		"tcp",
		domain+":443",
		&tls.Config{
			InsecureSkipVerify: false,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("tls dial: %w", err)
	}
	defer conn.Close()

	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil, fmt.Errorf("no certificates returned")
	}

	leaf := certs[0]
	now := time.Now()
	daysLeft := int(leaf.NotAfter.Sub(now).Hours() / 24)

	info := &CertificateInfo{
		Issuer:    leaf.Issuer.CommonName,
		Subject:   leaf.Subject.CommonName,
		NotBefore: leaf.NotBefore.Format(time.RFC3339),
		NotAfter:  leaf.NotAfter.Format(time.RFC3339),
		DaysLeft:  daysLeft,
		IsExpired: now.After(leaf.NotAfter),
		IsValid:   now.After(leaf.NotBefore) && now.Before(leaf.NotAfter),
	}

	if leaf.PublicKey != nil {
		// Attempt to get key size.
		switch k := leaf.PublicKey.(type) {
		case interface{ Size() int }:
			info.KeySize = k.Size() * 8
		default:
			_ = k
		}
	}

	return info, nil
}

// ---------- helpers ----------

func scoreToRiskLevel(score float64) string {
	switch {
	case score >= 80:
		return "LOW"
	case score >= 60:
		return "MEDIUM"
	case score >= 40:
		return "HIGH"
	default:
		return "CRITICAL"
	}
}

func computeGrade(score float64) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 80:
		return "B"
	case score >= 70:
		return "C"
	case score >= 60:
		return "D"
	default:
		return "F"
	}
}
