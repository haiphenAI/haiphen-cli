package secure

import (
	"context"
	"strings"
	"testing"
	"time"
)

// ---------- test helpers ----------

func newTestVendorAssessor() *VendorAssessor {
	scanner := NewScanner()
	scorer := NewExploitabilityScorer()
	va := NewVendorAssessor(scanner, scorer)

	// Override TLS checker to avoid real network calls in tests.
	va.TLSChecker = mockTLSChecker
	return va
}

func mockTLSChecker(domain string) (*CertificateInfo, error) {
	switch domain {
	case "expired.example.com":
		return &CertificateInfo{
			Issuer:    "Test CA",
			Subject:   "expired.example.com",
			NotBefore: "2024-01-01T00:00:00Z",
			NotAfter:  "2024-12-31T00:00:00Z",
			DaysLeft:  -60,
			IsExpired: true,
			IsValid:   false,
		}, nil
	case "expiring-soon.example.com":
		return &CertificateInfo{
			Issuer:    "Test CA",
			Subject:   "expiring-soon.example.com",
			NotBefore: "2024-01-01T00:00:00Z",
			NotAfter:  time.Now().Add(15 * 24 * time.Hour).Format(time.RFC3339),
			DaysLeft:  15,
			IsExpired: false,
			IsValid:   true,
		}, nil
	default:
		return &CertificateInfo{
			Issuer:    "Let's Encrypt Authority X3",
			Subject:   domain,
			NotBefore: "2024-01-01T00:00:00Z",
			NotAfter:  time.Now().Add(300 * 24 * time.Hour).Format(time.RFC3339),
			DaysLeft:  300,
			IsExpired: false,
			IsValid:   true,
		}, nil
	}
}

// ---------- basic tests ----------

func TestVendorAssessor_Basic(t *testing.T) {
	va := newTestVendorAssessor()

	tests := []struct {
		name           string
		vendor         string
		domain         string
		wantMinScore   float64
		wantRisk       string
		wantDimensions int
	}{
		{
			name:           "valid vendor with healthy certificate",
			vendor:         "acme-broker",
			domain:         "broker.acme.com",
			wantMinScore:   50.0,
			wantRisk:       "", // Any non-empty
			wantDimensions: 5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assessment, err := va.AssessVendor(context.Background(), tt.vendor, tt.domain)
			if err != nil {
				t.Fatalf("AssessVendor error: %v", err)
			}

			if assessment.Vendor != tt.vendor {
				t.Errorf("Vendor = %q, want %q", assessment.Vendor, tt.vendor)
			}
			if assessment.Domain != tt.domain {
				t.Errorf("Domain = %q, want %q", assessment.Domain, tt.domain)
			}
			if len(assessment.Scores) != tt.wantDimensions {
				t.Errorf("Dimensions = %d, want %d", len(assessment.Scores), tt.wantDimensions)
			}
			if assessment.OverallScore < tt.wantMinScore {
				t.Errorf("OverallScore = %f, want >= %f", assessment.OverallScore, tt.wantMinScore)
			}
			if assessment.OverallRisk == "" {
				t.Error("OverallRisk should not be empty")
			}
			if assessment.AssessedAt == "" {
				t.Error("AssessedAt should be set")
			}
		})
	}
}

// ---------- edge case tests ----------

func TestVendorAssessor_EdgeCase(t *testing.T) {
	va := newTestVendorAssessor()

	t.Run("expired certificate scores zero for cert dimension", func(t *testing.T) {
		assessment, err := va.AssessVendor(context.Background(), "expired-vendor", "expired.example.com")
		if err != nil {
			t.Fatalf("AssessVendor error: %v", err)
		}

		var certScore *DimensionScore
		for i, s := range assessment.Scores {
			if s.Dimension == DimCertificateHealth {
				certScore = &assessment.Scores[i]
				break
			}
		}
		if certScore == nil {
			t.Fatal("certificate_health dimension missing")
		}
		if certScore.Score != 0 {
			t.Errorf("expired cert score = %f, want 0", certScore.Score)
		}
		if certScore.Grade != "F" {
			t.Errorf("expired cert grade = %q, want F", certScore.Grade)
		}
	})

	t.Run("expiring-soon certificate scores low", func(t *testing.T) {
		assessment, err := va.AssessVendor(context.Background(), "expiring-vendor", "expiring-soon.example.com")
		if err != nil {
			t.Fatalf("AssessVendor error: %v", err)
		}

		var certScore *DimensionScore
		for _, s := range assessment.Scores {
			if s.Dimension == DimCertificateHealth {
				certScore = &s
				break
			}
		}
		if certScore == nil {
			t.Fatal("certificate_health dimension missing")
		}
		if certScore.Score > 50 {
			t.Errorf("expiring cert score = %f, should be <= 50", certScore.Score)
		}
	})

	t.Run("all five dimensions present", func(t *testing.T) {
		assessment, err := va.AssessVendor(context.Background(), "test-vendor", "test.example.com")
		if err != nil {
			t.Fatalf("AssessVendor error: %v", err)
		}

		dims := make(map[VendorDimension]bool)
		for _, s := range assessment.Scores {
			dims[s.Dimension] = true
		}

		for _, d := range AllDimensions() {
			if !dims[d] {
				t.Errorf("missing dimension: %s", d)
			}
		}
	})
}

// ---------- comparison tests ----------

func TestVendorAssessor_Compare(t *testing.T) {
	va := newTestVendorAssessor()

	vendors := map[string]string{
		"good-vendor":    "good.example.com",
		"expired-vendor": "expired.example.com",
	}

	comparison, err := va.CompareVendors(context.Background(), vendors)
	if err != nil {
		t.Fatalf("CompareVendors error: %v", err)
	}

	if len(comparison.Rankings) != 2 {
		t.Fatalf("Rankings = %d, want 2", len(comparison.Rankings))
	}

	// Good vendor should rank higher (lower rank number) than expired vendor.
	var goodRank, expiredRank int
	for _, r := range comparison.Rankings {
		if r.Vendor == "good-vendor" {
			goodRank = r.Rank
		}
		if r.Vendor == "expired-vendor" {
			expiredRank = r.Rank
		}
	}

	if goodRank >= expiredRank {
		t.Errorf("good-vendor rank=%d should be better than expired-vendor rank=%d",
			goodRank, expiredRank)
	}

	if comparison.BestVendor != "good-vendor" {
		t.Errorf("BestVendor = %q, want good-vendor", comparison.BestVendor)
	}
}

// ---------- helper function tests ----------

func TestScoreToRiskLevel(t *testing.T) {
	tests := []struct {
		score float64
		want  string
	}{
		{100, "LOW"},
		{80, "LOW"},
		{79, "MEDIUM"},
		{60, "MEDIUM"},
		{59, "HIGH"},
		{40, "HIGH"},
		{39, "CRITICAL"},
		{0, "CRITICAL"},
	}

	for _, tt := range tests {
		got := scoreToRiskLevel(tt.score)
		if got != tt.want {
			t.Errorf("scoreToRiskLevel(%f) = %q, want %q", tt.score, got, tt.want)
		}
	}
}

func TestComputeGrade(t *testing.T) {
	tests := []struct {
		score float64
		want  string
	}{
		{100, "A"},
		{90, "A"},
		{89, "B"},
		{80, "B"},
		{79, "C"},
		{70, "C"},
		{69, "D"},
		{60, "D"},
		{59, "F"},
		{0, "F"},
	}

	for _, tt := range tests {
		got := computeGrade(tt.score)
		if got != tt.want {
			t.Errorf("computeGrade(%f) = %q, want %q", tt.score, got, tt.want)
		}
	}
}

// ---------- acceptance criteria ----------

func TestAcceptance_AssessBrokerVendor(t *testing.T) {
	va := newTestVendorAssessor()
	assessment, err := va.AssessVendor(context.Background(), "alpaca-broker", "api.alpaca.markets")
	if err != nil {
		t.Fatalf("AssessVendor error: %v", err)
	}

	if len(assessment.Scores) != 5 {
		t.Errorf("expected 5 dimension scores, got %d", len(assessment.Scores))
	}
	if assessment.OverallRisk == "" {
		t.Error("OverallRisk should not be empty")
	}
}

func TestAcceptance_CompareVendorsRanked(t *testing.T) {
	va := newTestVendorAssessor()
	vendors := map[string]string{
		"broker-a": "api.broker-a.com",
		"broker-b": "api.broker-b.com",
	}

	comparison, err := va.CompareVendors(context.Background(), vendors)
	if err != nil {
		t.Fatalf("CompareVendors error: %v", err)
	}

	if len(comparison.Rankings) != 2 {
		t.Fatalf("Rankings = %d, want 2", len(comparison.Rankings))
	}

	for _, r := range comparison.Rankings {
		if len(r.Dimensions) != 5 {
			t.Errorf("vendor %s: %d dimensions, want 5", r.Vendor, len(r.Dimensions))
		}
	}
}

func TestAcceptance_ExpiredCertAlert(t *testing.T) {
	va := newTestVendorAssessor()
	assessment, err := va.AssessVendor(context.Background(), "bad-vendor", "expired.example.com")
	if err != nil {
		t.Fatalf("AssessVendor error: %v", err)
	}

	// Should have recommendations about expired cert.
	found := false
	for _, rec := range assessment.Recommendations {
		if containsAny(rec, "renew", "expired", "certificate", "URGENT") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected recommendation about expired certificate, got: %v", assessment.Recommendations)
	}

	// Certificate info should show expired.
	if assessment.CertInfo == nil {
		t.Fatal("CertInfo should not be nil")
	}
	if !assessment.CertInfo.IsExpired {
		t.Error("CertInfo.IsExpired should be true")
	}
}

// ---------- dimension listing ----------

func TestAllDimensions(t *testing.T) {
	dims := AllDimensions()
	if len(dims) != 5 {
		t.Errorf("AllDimensions = %d, want 5", len(dims))
	}
}

// helper
func containsAny(s string, substrs ...string) bool {
	lower := strings.ToLower(s)
	for _, sub := range substrs {
		if strings.Contains(lower, strings.ToLower(sub)) {
			return true
		}
	}
	return false
}
