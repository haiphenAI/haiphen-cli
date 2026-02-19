package platform

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// ReportType identifies the kind of regulatory report.
type ReportType string

const (
	ReportSEC15c35  ReportType = "sec_15c3_5"
	ReportFINRACat  ReportType = "finra_cat"
	ReportSOC2      ReportType = "soc2_controls"
	ReportCustom    ReportType = "custom"
)

// ReportSchedule defines when a recurring report should be generated.
type ReportSchedule struct {
	ReportType ReportType `json:"report_type"`
	Frequency  string     `json:"frequency"` // "daily", "weekly", "monthly"
	TimeOfDay  string     `json:"time_of_day"` // "16:45" (HH:MM in ET)
	Enabled    bool       `json:"enabled"`
	Recipients []string   `json:"recipients,omitempty"`
}

// ComplianceState represents the current compliance status.
type ComplianceState struct {
	ControlID   string `json:"control_id"`
	ControlName string `json:"control_name"`
	Status      string `json:"status"` // "compliant", "non_compliant", "not_assessed"
	LastChecked string `json:"last_checked"`
	Evidence    string `json:"evidence,omitempty"`
}

// RiskData represents risk metrics for regulatory reporting.
type RiskData struct {
	Date            string  `json:"date"`
	NetCapital      float64 `json:"net_capital"`
	RequiredCapital float64 `json:"required_capital"`
	ExcessCapital   float64 `json:"excess_capital"`
	LeverageRatio   float64 `json:"leverage_ratio"`
	VaR95           float64 `json:"var_95"`
	MaxDrawdown     float64 `json:"max_drawdown"`
}

// AuditEntry records a single action for the audit trail.
type AuditEntry struct {
	Timestamp  string `json:"timestamp"`
	Action     string `json:"action"`
	Actor      string `json:"actor"`
	ReportType string `json:"report_type"`
	Detail     string `json:"detail,omitempty"`
}

// RegulatoryReport holds the output of a report generation.
type RegulatoryReport struct {
	ReportType  ReportType        `json:"report_type"`
	Title       string            `json:"title"`
	Date        string            `json:"date"`
	GeneratedAt string            `json:"generated_at"`
	Sections    []ReportSection   `json:"sections"`
	Metadata    map[string]string `json:"metadata,omitempty"`
}

// ReportSection is a single section within a regulatory report.
type ReportSection struct {
	Heading string `json:"heading"`
	Body    string `json:"body"`
}

// ReportTemplate defines the structure for a report type.
type ReportTemplate struct {
	ReportType ReportType      `json:"report_type"`
	Title      string          `json:"title"`
	Sections   []SectionDef    `json:"sections"`
}

// SectionDef defines a section in a report template.
type SectionDef struct {
	Heading    string `json:"heading"`
	DataSource string `json:"data_source"` // "risk", "compliance", "trades", "kpi"
	Format     string `json:"format,omitempty"` // "table", "paragraph", "list"
}

// RegulatoryReporter generates regulatory filings and maintains an audit trail.
type RegulatoryReporter struct {
	mu         sync.RWMutex
	templates  map[ReportType]*ReportTemplate
	schedules  []ReportSchedule
	auditLog   []AuditEntry
	reports    []RegulatoryReport
	maxAudit   int
	maxReports int
}

// NewRegulatoryReporter creates a reporter with built-in templates.
func NewRegulatoryReporter() *RegulatoryReporter {
	rr := &RegulatoryReporter{
		templates:  make(map[ReportType]*ReportTemplate),
		maxAudit:   1000,
		maxReports: 100,
	}

	// Register built-in templates.
	rr.templates[ReportSEC15c35] = &ReportTemplate{
		ReportType: ReportSEC15c35,
		Title:      "SEC Rule 15c3-5 Risk Management Controls Report",
		Sections: []SectionDef{
			{Heading: "Net Capital Computation", DataSource: "risk", Format: "table"},
			{Heading: "Pre-Trade Risk Controls", DataSource: "compliance", Format: "list"},
			{Heading: "Credit Risk Limits", DataSource: "risk", Format: "table"},
			{Heading: "Market Access Controls", DataSource: "compliance", Format: "paragraph"},
			{Heading: "Trading Activity Summary", DataSource: "trades", Format: "table"},
		},
	}

	rr.templates[ReportFINRACat] = &ReportTemplate{
		ReportType: ReportFINRACat,
		Title:      "FINRA Consolidated Audit Trail Report",
		Sections: []SectionDef{
			{Heading: "Order Events", DataSource: "trades", Format: "table"},
			{Heading: "Execution Details", DataSource: "trades", Format: "table"},
			{Heading: "Routing Information", DataSource: "compliance", Format: "list"},
		},
	}

	rr.templates[ReportSOC2] = &ReportTemplate{
		ReportType: ReportSOC2,
		Title:      "SOC 2 Type II Controls Assessment",
		Sections: []SectionDef{
			{Heading: "Security Controls", DataSource: "compliance", Format: "list"},
			{Heading: "Availability Controls", DataSource: "compliance", Format: "list"},
			{Heading: "Processing Integrity", DataSource: "kpi", Format: "table"},
			{Heading: "Confidentiality Controls", DataSource: "compliance", Format: "list"},
		},
	}

	return rr
}

// RegisterTemplate adds or replaces a report template.
func (rr *RegulatoryReporter) RegisterTemplate(tmpl ReportTemplate) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	rr.templates[tmpl.ReportType] = &tmpl
}

// AddSchedule registers a report schedule.
func (rr *RegulatoryReporter) AddSchedule(sched ReportSchedule) {
	rr.mu.Lock()
	defer rr.mu.Unlock()
	rr.schedules = append(rr.schedules, sched)
}

// Schedules returns a copy of all report schedules.
func (rr *RegulatoryReporter) Schedules() []ReportSchedule {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	out := make([]ReportSchedule, len(rr.schedules))
	copy(out, rr.schedules)
	return out
}

// GenerateReport creates a report from template and input data.
func (rr *RegulatoryReporter) GenerateReport(
	reportType ReportType,
	date string,
	riskData *RiskData,
	compliance []ComplianceState,
	trades []TradeRecord,
	kpis *DailyKPIReport,
) (*RegulatoryReport, error) {
	rr.mu.Lock()
	defer rr.mu.Unlock()

	tmpl, ok := rr.templates[reportType]
	if !ok {
		return nil, fmt.Errorf("unknown report type: %s", reportType)
	}

	report := &RegulatoryReport{
		ReportType:  reportType,
		Title:       tmpl.Title,
		Date:        date,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Metadata: map[string]string{
			"generator": "haiphen-cli/regulatory-reporter",
			"version":   "1.0",
		},
	}

	for _, secDef := range tmpl.Sections {
		section := ReportSection{
			Heading: secDef.Heading,
		}

		switch secDef.DataSource {
		case "risk":
			section.Body = formatRiskSection(riskData, secDef.Format)
		case "compliance":
			section.Body = formatComplianceSection(compliance, secDef.Format)
		case "trades":
			section.Body = formatTradesSection(trades, secDef.Format)
		case "kpi":
			section.Body = formatKPISection(kpis, secDef.Format)
		default:
			section.Body = "No data available."
		}

		report.Sections = append(report.Sections, section)
	}

	// Store report.
	rr.reports = append(rr.reports, *report)
	if len(rr.reports) > rr.maxReports {
		rr.reports = rr.reports[len(rr.reports)-rr.maxReports:]
	}

	// Audit entry.
	rr.recordAudit(AuditEntry{
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		Action:     "report_generated",
		Actor:      "system",
		ReportType: string(reportType),
		Detail:     fmt.Sprintf("date=%s sections=%d", date, len(report.Sections)),
	})

	return report, nil
}

// Reports returns copies of all generated reports.
func (rr *RegulatoryReporter) Reports() []RegulatoryReport {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	out := make([]RegulatoryReport, len(rr.reports))
	copy(out, rr.reports)
	return out
}

// AuditLog returns a copy of the audit trail.
func (rr *RegulatoryReporter) AuditLog() []AuditEntry {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	out := make([]AuditEntry, len(rr.auditLog))
	copy(out, rr.auditLog)
	return out
}

// TemplateNames returns available template types.
func (rr *RegulatoryReporter) TemplateNames() []string {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	names := make([]string, 0, len(rr.templates))
	for k := range rr.templates {
		names = append(names, string(k))
	}
	sort.Strings(names)
	return names
}

// ReportJSON returns a report as formatted JSON bytes.
func (rr *RegulatoryReporter) ReportJSON(report *RegulatoryReport) ([]byte, error) {
	return json.MarshalIndent(report, "", "  ")
}

// DueSchedules returns schedules that are due at the given time.
func (rr *RegulatoryReporter) DueSchedules(now time.Time) []ReportSchedule {
	rr.mu.RLock()
	defer rr.mu.RUnlock()

	etLoc, err := time.LoadLocation("America/New_York")
	if err != nil {
		etLoc = time.FixedZone("ET", -5*3600)
	}

	nowET := now.In(etLoc)
	currentTime := nowET.Format("15:04")

	var due []ReportSchedule
	for _, sched := range rr.schedules {
		if !sched.Enabled {
			continue
		}
		if sched.TimeOfDay == currentTime {
			due = append(due, sched)
		}
	}
	return due
}

// ---------- internal ----------

func (rr *RegulatoryReporter) recordAudit(entry AuditEntry) {
	rr.auditLog = append(rr.auditLog, entry)
	if len(rr.auditLog) > rr.maxAudit {
		rr.auditLog = rr.auditLog[len(rr.auditLog)-rr.maxAudit:]
	}
}

func formatRiskSection(data *RiskData, format string) string {
	if data == nil {
		return "No risk data available."
	}

	var sb strings.Builder
	switch format {
	case "table":
		sb.WriteString(fmt.Sprintf("%-25s %15s\n", "Metric", "Value"))
		sb.WriteString(strings.Repeat("-", 42) + "\n")
		sb.WriteString(fmt.Sprintf("%-25s %15.2f\n", "Net Capital", data.NetCapital))
		sb.WriteString(fmt.Sprintf("%-25s %15.2f\n", "Required Capital", data.RequiredCapital))
		sb.WriteString(fmt.Sprintf("%-25s %15.2f\n", "Excess Capital", data.ExcessCapital))
		sb.WriteString(fmt.Sprintf("%-25s %15.4f\n", "Leverage Ratio", data.LeverageRatio))
		sb.WriteString(fmt.Sprintf("%-25s %15.2f\n", "VaR (95%)", data.VaR95))
		sb.WriteString(fmt.Sprintf("%-25s %15.2f\n", "Max Drawdown", data.MaxDrawdown))
	default:
		sb.WriteString(fmt.Sprintf("Net Capital: $%.2f, Required: $%.2f, Excess: $%.2f",
			data.NetCapital, data.RequiredCapital, data.ExcessCapital))
	}
	return sb.String()
}

func formatComplianceSection(controls []ComplianceState, format string) string {
	if len(controls) == 0 {
		return "No compliance controls assessed."
	}

	var sb strings.Builder
	switch format {
	case "list":
		for _, c := range controls {
			status := c.Status
			sb.WriteString(fmt.Sprintf("- [%s] %s: %s (last checked: %s)\n",
				strings.ToUpper(status), c.ControlID, c.ControlName, c.LastChecked))
		}
	case "table":
		sb.WriteString(fmt.Sprintf("%-12s %-30s %-15s %s\n", "ID", "Control", "Status", "Last Checked"))
		sb.WriteString(strings.Repeat("-", 70) + "\n")
		for _, c := range controls {
			sb.WriteString(fmt.Sprintf("%-12s %-30s %-15s %s\n",
				c.ControlID, c.ControlName, c.Status, c.LastChecked))
		}
	default:
		for _, c := range controls {
			sb.WriteString(fmt.Sprintf("Control %s (%s): %s. ", c.ControlID, c.ControlName, c.Status))
		}
	}
	return sb.String()
}

func formatTradesSection(trades []TradeRecord, format string) string {
	if len(trades) == 0 {
		return "No trade records available."
	}

	var sb strings.Builder
	switch format {
	case "table":
		sb.WriteString(fmt.Sprintf("%-10s %-8s %-6s %8s %10s %10s %s\n",
			"Trade ID", "Symbol", "Side", "Qty", "Entry", "Exit", "P&L"))
		sb.WriteString(strings.Repeat("-", 65) + "\n")
		for _, t := range trades {
			id := t.TradeID
			if len(id) > 10 {
				id = id[:8] + ".."
			}
			sb.WriteString(fmt.Sprintf("%-10s %-8s %-6s %8.0f %10.2f %10.2f %+.2f\n",
				id, t.Symbol, t.Side, t.Qty, t.EntryPrice, t.ExitPrice, t.PnL))
		}
	default:
		sb.WriteString(fmt.Sprintf("%d trades recorded.", len(trades)))
	}
	return sb.String()
}

func formatKPISection(kpis *DailyKPIReport, format string) string {
	if kpis == nil {
		return "No KPI data available."
	}

	var sb strings.Builder
	switch format {
	case "table":
		sb.WriteString(fmt.Sprintf("%-25s %15s\n", "KPI", "Value"))
		sb.WriteString(strings.Repeat("-", 42) + "\n")
		sb.WriteString(fmt.Sprintf("%-25s %15d\n", "Trade Count", kpis.TradeCount))
		sb.WriteString(fmt.Sprintf("%-25s %14.1f%%\n", "Win Rate", kpis.WinRate*100))
		sb.WriteString(fmt.Sprintf("%-25s %15.2f\n", "Total P&L", kpis.TotalPnL))
		sb.WriteString(fmt.Sprintf("%-25s %15.2f\n", "Avg P&L", kpis.AvgPnL))
		sb.WriteString(fmt.Sprintf("%-25s %15.4f\n", "Sharpe Ratio", kpis.SharpeRatio))
		sb.WriteString(fmt.Sprintf("%-25s %15.4f\n", "Profit Factor", kpis.ProfitFactor))
	default:
		sb.WriteString(fmt.Sprintf("Trades: %d, Win Rate: %.1f%%, P&L: $%.2f",
			kpis.TradeCount, kpis.WinRate*100, kpis.TotalPnL))
	}
	return sb.String()
}
