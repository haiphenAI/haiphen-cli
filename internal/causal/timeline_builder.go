package causal

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ---------- Timeline Types ----------

// RegulatoryFormat specifies the output format.
type RegulatoryFormat string

const (
	FormatSEC    RegulatoryFormat = "sec"
	FormatFINRA  RegulatoryFormat = "finra"
	FormatMiFID  RegulatoryFormat = "mifid_ii"
	FormatJSON   RegulatoryFormat = "json"
)

// TimelineEvent represents a single entry in the incident timeline.
type TimelineEvent struct {
	Sequence    int              `json:"sequence"`
	TimestampNS int64            `json:"timestamp_ns"`
	Timestamp   string           `json:"timestamp"` // ISO 8601
	EventType   string           `json:"event_type"`
	Source      string           `json:"source"`
	Description string           `json:"description"`
	CausalNote  string           `json:"causal_note,omitempty"`
	Evidence    []string         `json:"evidence,omitempty"`
	Severity    string           `json:"severity,omitempty"`
	NodeID      string           `json:"node_id"`
	CausedBy    []string         `json:"caused_by,omitempty"`   // upstream node IDs
	LeadsTo     []string         `json:"leads_to,omitempty"`    // downstream node IDs
}

// IncidentTimeline is the complete timeline for an incident.
type IncidentTimeline struct {
	IncidentID       string            `json:"incident_id"`
	TimeRangeStart   string            `json:"time_range_start"`
	TimeRangeEnd     string            `json:"time_range_end"`
	DurationMS       int64             `json:"duration_ms"`
	Events           []TimelineEvent   `json:"events"`
	Summary          string            `json:"summary"`
	RegulatoryFormat RegulatoryFormat  `json:"regulatory_format"`
	RootCauses       []string          `json:"root_causes,omitempty"`
	Metadata         map[string]string `json:"metadata,omitempty"`
}

// TimelineConfig controls the timeline builder parameters.
type TimelineConfig struct {
	// Format is the regulatory output format.
	Format RegulatoryFormat
	// IncludeEvidence adds supporting evidence strings from event payloads.
	IncludeEvidence bool
	// MaxEvents limits the timeline to N events.
	MaxEvents int
}

// DefaultTimelineConfig returns sensible defaults.
func DefaultTimelineConfig() TimelineConfig {
	return TimelineConfig{
		Format:          FormatJSON,
		IncludeEvidence: true,
		MaxEvents:       1000,
	}
}

// TimelineBuilder constructs incident timelines from DAGs and root cause reports.
type TimelineBuilder struct {
	config TimelineConfig
	dag    *CausalDAG
}

// NewTimelineBuilder creates a builder for the given DAG.
func NewTimelineBuilder(dag *CausalDAG, cfg TimelineConfig) *TimelineBuilder {
	return &TimelineBuilder{
		config: cfg,
		dag:    dag,
	}
}

// ---------- Building ----------

// Build constructs an IncidentTimeline for the specified incident node,
// optionally enriched with root cause analysis results.
func (tb *TimelineBuilder) Build(incidentID string, rootCauseReport *RootCauseReport) *IncidentTimeline {
	timeline := &IncidentTimeline{
		IncidentID:       incidentID,
		RegulatoryFormat: tb.config.Format,
		Metadata:         make(map[string]string),
	}

	// Determine which nodes to include: all ancestors of the incident + the incident itself.
	nodeIDs := tb.collectRelevantNodes(incidentID)
	if len(nodeIDs) == 0 {
		timeline.Summary = "No events found for incident."
		return timeline
	}

	// Build timeline events in chronological order.
	events := tb.buildEvents(nodeIDs)

	// Limit events.
	if len(events) > tb.config.MaxEvents {
		events = events[:tb.config.MaxEvents]
	}

	timeline.Events = events

	// Compute time range.
	if len(events) > 0 {
		timeline.TimeRangeStart = events[0].Timestamp
		timeline.TimeRangeEnd = events[len(events)-1].Timestamp
		timeline.DurationMS = (events[len(events)-1].TimestampNS - events[0].TimestampNS) / 1_000_000
	}

	// Add root cause information.
	if rootCauseReport != nil {
		for _, c := range rootCauseReport.Causes {
			timeline.RootCauses = append(timeline.RootCauses, c.EventID)
		}
	}

	// Build summary.
	timeline.Summary = tb.buildSummary(timeline, rootCauseReport)

	// Add regulatory metadata.
	tb.addRegulatoryMetadata(timeline)

	return timeline
}

// BuildForTimeRange constructs a timeline for all events in a time range.
func (tb *TimelineBuilder) BuildForTimeRange(startNS, endNS int64) *IncidentTimeline {
	var nodeIDs []string
	for id, node := range tb.dag.Nodes {
		if node.Event.TimestampNS >= startNS && node.Event.TimestampNS <= endNS {
			nodeIDs = append(nodeIDs, id)
		}
	}

	timeline := &IncidentTimeline{
		IncidentID:       fmt.Sprintf("range_%d_%d", startNS, endNS),
		RegulatoryFormat: tb.config.Format,
		Metadata:         make(map[string]string),
	}

	events := tb.buildEvents(nodeIDs)
	if len(events) > tb.config.MaxEvents {
		events = events[:tb.config.MaxEvents]
	}
	timeline.Events = events

	if len(events) > 0 {
		timeline.TimeRangeStart = events[0].Timestamp
		timeline.TimeRangeEnd = events[len(events)-1].Timestamp
		timeline.DurationMS = (events[len(events)-1].TimestampNS - events[0].TimestampNS) / 1_000_000
	}

	timeline.Summary = tb.buildSummary(timeline, nil)
	tb.addRegulatoryMetadata(timeline)

	return timeline
}

// ---------- Internal Methods ----------

// collectRelevantNodes finds the incident + all its transitive ancestors.
func (tb *TimelineBuilder) collectRelevantNodes(incidentID string) []string {
	node := tb.dag.Nodes[incidentID]
	if node == nil {
		return nil
	}

	ancestors := tb.dag.Ancestors(incidentID)
	nodeIDs := make([]string, 0, len(ancestors)+1)
	nodeIDs = append(nodeIDs, ancestors...)
	nodeIDs = append(nodeIDs, incidentID)

	return nodeIDs
}

// buildEvents creates TimelineEvent entries for the given node IDs,
// sorted chronologically.
func (tb *TimelineBuilder) buildEvents(nodeIDs []string) []TimelineEvent {
	// Build forward and reverse edge maps for causal annotations.
	forwardEdges := make(map[string][]string)
	reverseEdges := make(map[string][]string)
	for _, e := range tb.dag.Edges {
		forwardEdges[e.FromID] = append(forwardEdges[e.FromID], e.ToID)
		reverseEdges[e.ToID] = append(reverseEdges[e.ToID], e.FromID)
	}

	// Collect node IDs as a set for filtering.
	nodeSet := make(map[string]bool, len(nodeIDs))
	for _, id := range nodeIDs {
		nodeSet[id] = true
	}

	// Build events.
	events := make([]TimelineEvent, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		node := tb.dag.Nodes[id]
		if node == nil {
			continue
		}

		te := TimelineEvent{
			TimestampNS: node.Event.TimestampNS,
			Timestamp:   nsToISO(node.Event.TimestampNS),
			EventType:   node.Event.EventType,
			Source:       node.Event.Source,
			NodeID:       id,
		}

		// Description from payload or event type.
		te.Description = tb.describeEvent(node)

		// Causal annotations.
		causedBy := reverseEdges[id]
		leadsTo := forwardEdges[id]

		// Filter to only nodes in our set.
		te.CausedBy = filterToSet(causedBy, nodeSet)
		te.LeadsTo = filterToSet(leadsTo, nodeSet)

		if len(te.CausedBy) > 0 {
			te.CausalNote = tb.buildCausalNote(te.CausedBy, id)
		} else if node.InDegree == 0 {
			te.CausalNote = "Root event: no identified causal predecessors"
		}

		// Severity from payload or defaults.
		te.Severity = tb.inferSeverity(node)

		// Evidence from payload.
		if tb.config.IncludeEvidence && node.Event.Payload != nil {
			te.Evidence = tb.extractEvidence(node)
		}

		events = append(events, te)
	}

	// Sort by timestamp, then by event type for stability.
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].TimestampNS != events[j].TimestampNS {
			return events[i].TimestampNS < events[j].TimestampNS
		}
		return events[i].EventType < events[j].EventType
	})

	// Assign sequence numbers.
	for i := range events {
		events[i].Sequence = i + 1
	}

	return events
}

// describeEvent generates a human-readable description.
func (tb *TimelineBuilder) describeEvent(node *DAGNode) string {
	desc := formatEventType(node.Event.EventType)

	if node.Event.Payload != nil {
		if symbol, ok := node.Event.Payload["symbol"].(string); ok {
			desc += " for " + symbol
		}
		if price, ok := node.Event.Payload["price"].(float64); ok {
			desc += fmt.Sprintf(" at $%.2f", price)
		}
		if qty, ok := node.Event.Payload["quantity"].(float64); ok {
			desc += fmt.Sprintf(" x%.0f", qty)
		}
		if venue, ok := node.Event.Payload["venue"].(string); ok {
			desc += " on " + venue
		}
	}

	desc += fmt.Sprintf(" [source: %s]", node.Event.Source)
	return desc
}

// formatEventType converts snake_case to human-readable form.
func formatEventType(et string) string {
	words := strings.Split(et, "_")
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

// buildCausalNote creates a note explaining why this event occurred.
func (tb *TimelineBuilder) buildCausalNote(causedBy []string, nodeID string) string {
	if len(causedBy) == 0 {
		return ""
	}

	parts := make([]string, 0, len(causedBy))
	for _, parentID := range causedBy {
		parent := tb.dag.Nodes[parentID]
		if parent == nil {
			continue
		}
		// Find the edge confidence.
		conf := 0.0
		for _, e := range tb.dag.Edges {
			if e.FromID == parentID && e.ToID == nodeID {
				conf = e.Confidence
				break
			}
		}
		parts = append(parts, fmt.Sprintf(
			"%s from %s (confidence: %.0f%%)",
			formatEventType(parent.Event.EventType), parent.Event.Source, conf*100,
		))
	}

	if len(parts) == 1 {
		return "Caused by: " + parts[0]
	}
	return "Caused by: " + strings.Join(parts, "; ")
}

// inferSeverity determines severity from event type and payload.
func (tb *TimelineBuilder) inferSeverity(node *DAGNode) string {
	// Check payload first.
	if node.Event.Payload != nil {
		if sev, ok := node.Event.Payload["severity"].(string); ok {
			return sev
		}
	}

	// Domain-based severity.
	switch node.Event.EventType {
	case "market_halt", "security_event":
		return "critical"
	case "order_reject", "connectivity_loss", "power_event":
		return "high"
	case "config_change", "firmware_update", "service_degradation", "resource_exhaustion":
		return "medium"
	default:
		return "info"
	}
}

// extractEvidence pulls relevant evidence strings from the payload.
func (tb *TimelineBuilder) extractEvidence(node *DAGNode) []string {
	var evidence []string

	for key, val := range node.Event.Payload {
		switch key {
		case "reason", "error", "message", "detail", "description":
			if s, ok := val.(string); ok && s != "" {
				evidence = append(evidence, fmt.Sprintf("%s: %s", key, s))
			}
		case "order_id", "trade_id", "venue", "symbol":
			if s, ok := val.(string); ok && s != "" {
				evidence = append(evidence, fmt.Sprintf("%s=%s", key, s))
			}
		case "price", "quantity", "value":
			if f, ok := val.(float64); ok {
				evidence = append(evidence, fmt.Sprintf("%s=%.4f", key, f))
			}
		}
	}

	sort.Strings(evidence)
	return evidence
}

// buildSummary generates a summary of the timeline.
func (tb *TimelineBuilder) buildSummary(timeline *IncidentTimeline, rcReport *RootCauseReport) string {
	parts := []string{}

	parts = append(parts, fmt.Sprintf(
		"Incident timeline: %d events over %dms",
		len(timeline.Events), timeline.DurationMS,
	))

	// Count event types.
	typeCounts := make(map[string]int)
	for _, e := range timeline.Events {
		typeCounts[e.EventType]++
	}
	typeStrings := make([]string, 0, len(typeCounts))
	for t, c := range typeCounts {
		typeStrings = append(typeStrings, fmt.Sprintf("%d %s", c, t))
	}
	sort.Strings(typeStrings)
	if len(typeStrings) > 0 {
		parts = append(parts, "Event breakdown: "+strings.Join(typeStrings, ", "))
	}

	// Root cause summary.
	if rcReport != nil && len(rcReport.Causes) > 0 {
		parts = append(parts, fmt.Sprintf(
			"Primary root cause: %s from %s",
			rcReport.Causes[0].EventType, rcReport.Causes[0].Source,
		))
	}

	return strings.Join(parts, ". ") + "."
}

// addRegulatoryMetadata adds format-specific metadata.
func (tb *TimelineBuilder) addRegulatoryMetadata(timeline *IncidentTimeline) {
	timeline.Metadata["format"] = string(tb.config.Format)
	timeline.Metadata["generated_at"] = time.Now().UTC().Format(time.RFC3339)
	timeline.Metadata["event_count"] = fmt.Sprintf("%d", len(timeline.Events))

	switch tb.config.Format {
	case FormatSEC:
		timeline.Metadata["regulation"] = "SEC Rule 613 (Consolidated Audit Trail)"
		timeline.Metadata["report_type"] = "incident_reconstruction"
	case FormatFINRA:
		timeline.Metadata["regulation"] = "FINRA Rule 7440 (OATS)"
		timeline.Metadata["report_type"] = "order_audit_trail"
	case FormatMiFID:
		timeline.Metadata["regulation"] = "MiFID II Article 25(2) (Transaction Reporting)"
		timeline.Metadata["report_type"] = "transaction_timeline"
		timeline.Metadata["clock_sync"] = "UTC with microsecond precision"
	}
}

// ---------- Export ----------

// ExportJSON serializes the timeline to formatted JSON.
func (timeline *IncidentTimeline) ExportJSON() ([]byte, error) {
	return json.MarshalIndent(timeline, "", "  ")
}

// ExportSECFormat produces a SEC Rule 613-style text report.
func (timeline *IncidentTimeline) ExportSECFormat() string {
	var b strings.Builder

	b.WriteString("CONSOLIDATED AUDIT TRAIL — INCIDENT RECONSTRUCTION\n")
	b.WriteString(strings.Repeat("=", 60) + "\n")
	b.WriteString(fmt.Sprintf("Incident ID:  %s\n", timeline.IncidentID))
	b.WriteString(fmt.Sprintf("Time Range:   %s to %s\n", timeline.TimeRangeStart, timeline.TimeRangeEnd))
	b.WriteString(fmt.Sprintf("Duration:     %d ms\n", timeline.DurationMS))
	b.WriteString(fmt.Sprintf("Total Events: %d\n", len(timeline.Events)))
	b.WriteString(strings.Repeat("-", 60) + "\n\n")

	for _, e := range timeline.Events {
		b.WriteString(fmt.Sprintf("[%04d] %s\n", e.Sequence, e.Timestamp))
		b.WriteString(fmt.Sprintf("       Type:   %s\n", e.EventType))
		b.WriteString(fmt.Sprintf("       Source:  %s\n", e.Source))
		b.WriteString(fmt.Sprintf("       Detail:  %s\n", e.Description))
		if e.CausalNote != "" {
			b.WriteString(fmt.Sprintf("       Causal:  %s\n", e.CausalNote))
		}
		if len(e.Evidence) > 0 {
			b.WriteString(fmt.Sprintf("       Evidence: %s\n", strings.Join(e.Evidence, "; ")))
		}
		b.WriteString("\n")
	}

	b.WriteString(strings.Repeat("=", 60) + "\n")
	b.WriteString("Summary: " + timeline.Summary + "\n")

	return b.String()
}

// ExportFINRAFormat produces a FINRA OATS-style text report.
func (timeline *IncidentTimeline) ExportFINRAFormat() string {
	var b strings.Builder

	b.WriteString("ORDER AUDIT TRAIL SYSTEM — INCIDENT REPORT\n")
	b.WriteString(strings.Repeat("=", 60) + "\n")
	b.WriteString(fmt.Sprintf("Report ID:    %s\n", timeline.IncidentID))
	b.WriteString(fmt.Sprintf("Period:       %s — %s\n", timeline.TimeRangeStart, timeline.TimeRangeEnd))
	b.WriteString(strings.Repeat("-", 60) + "\n\n")

	// FINRA format: tab-delimited fields.
	b.WriteString("SEQ\tTIME\tTYPE\tSOURCE\tDESCRIPTION\n")
	for _, e := range timeline.Events {
		b.WriteString(fmt.Sprintf("%d\t%s\t%s\t%s\t%s\n",
			e.Sequence, e.Timestamp, e.EventType, e.Source, e.Description,
		))
	}

	return b.String()
}

// ---------- Utility ----------

// nsToISO converts nanosecond timestamp to ISO 8601 with microsecond precision.
func nsToISO(ns int64) string {
	t := time.Unix(0, ns).UTC()
	return t.Format("2006-01-02T15:04:05.000000Z")
}

// filterToSet returns only elements that exist in the set.
func filterToSet(ids []string, set map[string]bool) []string {
	var result []string
	for _, id := range ids {
		if set[id] {
			result = append(result, id)
		}
	}
	return result
}
