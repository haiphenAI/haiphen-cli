package platform

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRegulatoryReporter_BuiltInTemplates(t *testing.T) {
	rr := NewRegulatoryReporter()
	names := rr.TemplateNames()

	if len(names) != 3 {
		t.Fatalf("template count = %d, want 3", len(names))
	}

	expected := map[string]bool{
		"sec_15c3_5":    true,
		"finra_cat":     true,
		"soc2_controls": true,
	}
	for _, n := range names {
		if !expected[n] {
			t.Errorf("unexpected template: %s", n)
		}
	}
}

func TestRegulatoryReporter_RegisterCustomTemplate(t *testing.T) {
	rr := NewRegulatoryReporter()

	rr.RegisterTemplate(ReportTemplate{
		ReportType: ReportCustom,
		Title:      "Custom Report",
		Sections: []SectionDef{
			{Heading: "Summary", DataSource: "kpi", Format: "table"},
		},
	})

	names := rr.TemplateNames()
	found := false
	for _, n := range names {
		if n == "custom" {
			found = true
		}
	}
	if !found {
		t.Error("custom template not registered")
	}
}

func TestRegulatoryReporter_GenerateSEC15c35(t *testing.T) {
	rr := NewRegulatoryReporter()

	risk := &RiskData{
		Date:            "2026-02-19",
		NetCapital:      500000,
		RequiredCapital: 250000,
		ExcessCapital:   250000,
		LeverageRatio:   2.0,
		VaR95:           15000,
		MaxDrawdown:     -25000,
	}

	compliance := []ComplianceState{
		{
			ControlID:   "PTC-001",
			ControlName: "Pre-trade price check",
			Status:      "compliant",
			LastChecked: "2026-02-19T16:00:00Z",
		},
		{
			ControlID:   "CRL-001",
			ControlName: "Credit limit enforcement",
			Status:      "compliant",
			LastChecked: "2026-02-19T16:00:00Z",
		},
	}

	now := time.Now().UTC()
	trades := []TradeRecord{
		mkTrade("t1", "AAPL", 100, "signal", now),
		mkTrade("t2", "MSFT", -30, "stop_loss", now),
	}

	kpis := &DailyKPIReport{
		TradeCount: 2,
		WinRate:    0.5,
		TotalPnL:   70,
	}

	report, err := rr.GenerateReport(ReportSEC15c35, "2026-02-19", risk, compliance, trades, kpis)
	if err != nil {
		t.Fatalf("GenerateReport: %v", err)
	}

	if report.ReportType != ReportSEC15c35 {
		t.Errorf("type = %s, want sec_15c3_5", report.ReportType)
	}
	if report.Date != "2026-02-19" {
		t.Errorf("date = %s, want 2026-02-19", report.Date)
	}
	if len(report.Sections) != 5 {
		t.Errorf("sections = %d, want 5", len(report.Sections))
	}

	// Verify sections have content.
	for _, sec := range report.Sections {
		if sec.Heading == "" {
			t.Error("section heading is empty")
		}
		if sec.Body == "" {
			t.Errorf("section %q body is empty", sec.Heading)
		}
	}

	// Net Capital should appear in the first section.
	if !strings.Contains(report.Sections[0].Body, "500000") {
		t.Error("net capital not in risk section")
	}
}

func TestRegulatoryReporter_GenerateFINRACAT(t *testing.T) {
	rr := NewRegulatoryReporter()

	now := time.Now().UTC()
	trades := []TradeRecord{
		mkTrade("t1", "AAPL", 100, "signal", now),
	}

	report, err := rr.GenerateReport(ReportFINRACat, "2026-02-19", nil, nil, trades, nil)
	if err != nil {
		t.Fatalf("GenerateReport: %v", err)
	}

	if report.ReportType != ReportFINRACat {
		t.Errorf("type = %s, want finra_cat", report.ReportType)
	}
	if len(report.Sections) != 3 {
		t.Errorf("sections = %d, want 3", len(report.Sections))
	}
}

func TestRegulatoryReporter_GenerateSOC2(t *testing.T) {
	rr := NewRegulatoryReporter()

	compliance := []ComplianceState{
		{ControlID: "SEC-001", ControlName: "Encryption at rest", Status: "compliant", LastChecked: "2026-02-19"},
		{ControlID: "AV-001", ControlName: "Uptime SLA", Status: "compliant", LastChecked: "2026-02-19"},
	}

	kpis := &DailyKPIReport{
		TradeCount: 50,
		WinRate:    0.6,
		TotalPnL:   500,
		SharpeRatio: 1.5,
	}

	report, err := rr.GenerateReport(ReportSOC2, "2026-02-19", nil, compliance, nil, kpis)
	if err != nil {
		t.Fatalf("GenerateReport: %v", err)
	}

	if len(report.Sections) != 4 {
		t.Errorf("SOC2 sections = %d, want 4", len(report.Sections))
	}
}

func TestRegulatoryReporter_GenerateUnknownType(t *testing.T) {
	rr := NewRegulatoryReporter()

	_, err := rr.GenerateReport("nonexistent_report", "2026-02-19", nil, nil, nil, nil)
	if err == nil {
		t.Error("expected error for unknown report type")
	}
}

func TestRegulatoryReporter_AuditTrail(t *testing.T) {
	rr := NewRegulatoryReporter()

	_, _ = rr.GenerateReport(ReportSEC15c35, "2026-02-19",
		&RiskData{NetCapital: 100000}, nil, nil, nil)

	log := rr.AuditLog()
	if len(log) != 1 {
		t.Fatalf("audit log = %d entries, want 1", len(log))
	}

	if log[0].Action != "report_generated" {
		t.Errorf("action = %q, want report_generated", log[0].Action)
	}
	if log[0].ReportType != string(ReportSEC15c35) {
		t.Errorf("report type = %q, want sec_15c3_5", log[0].ReportType)
	}
}

func TestRegulatoryReporter_ReportHistory(t *testing.T) {
	rr := NewRegulatoryReporter()

	for i := 0; i < 3; i++ {
		_, _ = rr.GenerateReport(ReportSEC15c35, "2026-02-19",
			&RiskData{NetCapital: float64(i * 100000)}, nil, nil, nil)
	}

	reports := rr.Reports()
	if len(reports) != 3 {
		t.Errorf("report count = %d, want 3", len(reports))
	}
}

func TestRegulatoryReporter_ReportJSON(t *testing.T) {
	rr := NewRegulatoryReporter()

	report, _ := rr.GenerateReport(ReportSEC15c35, "2026-02-19",
		&RiskData{NetCapital: 500000}, nil, nil, nil)

	data, err := rr.ReportJSON(report)
	if err != nil {
		t.Fatalf("ReportJSON: %v", err)
	}

	var parsed RegulatoryReport
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if parsed.ReportType != ReportSEC15c35 {
		t.Errorf("parsed type = %s", parsed.ReportType)
	}
}

func TestRegulatoryReporter_Schedule(t *testing.T) {
	rr := NewRegulatoryReporter()

	rr.AddSchedule(ReportSchedule{
		ReportType: ReportSEC15c35,
		Frequency:  "daily",
		TimeOfDay:  "16:45",
		Enabled:    true,
		Recipients: []string{"compliance@example.com"},
	})

	schedules := rr.Schedules()
	if len(schedules) != 1 {
		t.Fatalf("schedules = %d, want 1", len(schedules))
	}
	if schedules[0].TimeOfDay != "16:45" {
		t.Errorf("time = %q, want 16:45", schedules[0].TimeOfDay)
	}
}

func TestRegulatoryReporter_DueSchedules(t *testing.T) {
	rr := NewRegulatoryReporter()

	rr.AddSchedule(ReportSchedule{
		ReportType: ReportSEC15c35,
		TimeOfDay:  "16:45",
		Enabled:    true,
	})
	rr.AddSchedule(ReportSchedule{
		ReportType: ReportFINRACat,
		TimeOfDay:  "09:00",
		Enabled:    true,
	})
	rr.AddSchedule(ReportSchedule{
		ReportType: ReportSOC2,
		TimeOfDay:  "16:45",
		Enabled:    false, // disabled
	})

	// Simulate 4:45 PM ET.
	etLoc, _ := time.LoadLocation("America/New_York")
	checkTime := time.Date(2026, 2, 19, 16, 45, 0, 0, etLoc)

	due := rr.DueSchedules(checkTime)
	if len(due) != 1 {
		t.Fatalf("due schedules = %d, want 1", len(due))
	}
	if due[0].ReportType != ReportSEC15c35 {
		t.Errorf("due type = %s, want sec_15c3_5", due[0].ReportType)
	}
}

func TestFormatRiskSection_Nil(t *testing.T) {
	body := formatRiskSection(nil, "table")
	if body != "No risk data available." {
		t.Errorf("nil risk: %q", body)
	}
}

func TestFormatComplianceSection_Empty(t *testing.T) {
	body := formatComplianceSection(nil, "list")
	if body != "No compliance controls assessed." {
		t.Errorf("empty compliance: %q", body)
	}
}

func TestFormatTradesSection_Empty(t *testing.T) {
	body := formatTradesSection(nil, "table")
	if body != "No trade records available." {
		t.Errorf("empty trades: %q", body)
	}
}

func TestFormatKPISection_Nil(t *testing.T) {
	body := formatKPISection(nil, "table")
	if body != "No KPI data available." {
		t.Errorf("nil KPI: %q", body)
	}
}

func TestFormatRiskSection_Table(t *testing.T) {
	data := &RiskData{
		NetCapital:      500000,
		RequiredCapital: 250000,
		ExcessCapital:   250000,
	}
	body := formatRiskSection(data, "table")
	if !strings.Contains(body, "Net Capital") {
		t.Error("risk table missing Net Capital")
	}
	if !strings.Contains(body, "500000") {
		t.Error("risk table missing value")
	}
}

func TestFormatComplianceSection_List(t *testing.T) {
	controls := []ComplianceState{
		{ControlID: "C1", ControlName: "Test", Status: "compliant", LastChecked: "2026-01-01"},
	}
	body := formatComplianceSection(controls, "list")
	if !strings.Contains(body, "COMPLIANT") {
		t.Error("compliance list missing status")
	}
}

func TestFormatTradesSection_Table(t *testing.T) {
	now := time.Now().UTC()
	trades := []TradeRecord{mkTrade("t1", "AAPL", 100, "signal", now)}
	body := formatTradesSection(trades, "table")
	if !strings.Contains(body, "AAPL") {
		t.Error("trades table missing symbol")
	}
}

func TestFormatKPISection_Table(t *testing.T) {
	kpis := &DailyKPIReport{
		TradeCount: 50,
		WinRate:    0.6,
		TotalPnL:   500,
	}
	body := formatKPISection(kpis, "table")
	if !strings.Contains(body, "Trade Count") {
		t.Error("KPI table missing Trade Count")
	}
	if !strings.Contains(body, "60.0%") {
		t.Error("KPI table missing win rate percentage")
	}
}

func TestRegulatoryReporter_AuditLogCap(t *testing.T) {
	rr := NewRegulatoryReporter()
	rr.maxAudit = 5

	for i := 0; i < 10; i++ {
		_, _ = rr.GenerateReport(ReportSEC15c35, "2026-02-19",
			&RiskData{NetCapital: float64(i)}, nil, nil, nil)
	}

	if len(rr.AuditLog()) != 5 {
		t.Errorf("audit log = %d, want 5 (capped)", len(rr.AuditLog()))
	}
}

func TestRegulatoryReporter_ReportCap(t *testing.T) {
	rr := NewRegulatoryReporter()
	rr.maxReports = 3

	for i := 0; i < 5; i++ {
		_, _ = rr.GenerateReport(ReportSEC15c35, "2026-02-19",
			&RiskData{NetCapital: float64(i)}, nil, nil, nil)
	}

	if len(rr.Reports()) != 3 {
		t.Errorf("reports = %d, want 3 (capped)", len(rr.Reports()))
	}
}

func TestNewRegulatoryReporter(t *testing.T) {
	rr := NewRegulatoryReporter()
	if rr == nil {
		t.Fatal("NewRegulatoryReporter returned nil")
	}
	if len(rr.TemplateNames()) == 0 {
		t.Error("no built-in templates registered")
	}
	if len(rr.AuditLog()) != 0 {
		t.Error("new reporter should have empty audit log")
	}
}
