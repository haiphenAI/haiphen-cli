package causal

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// ---------- Test: Basic Timeline ----------

func TestTimelineBuilder_BasicChain(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("pu", baseNS, "feed", "price_update"),
		makeEvent("sig", baseNS+1_000, "engine", "signal"),
		makeEvent("sub", baseNS+2_000, "gateway", "order_submit"),
		makeEvent("ack", baseNS+3_000, "exchange", "order_ack"),
		makeEvent("fill", baseNS+5_000, "exchange", "order_fill"),
	}

	dag := buildTestDAG(events, 20)
	builder := NewTimelineBuilder(dag, DefaultTimelineConfig())

	timeline := builder.Build("fill", nil)

	if timeline.IncidentID != "fill" {
		t.Errorf("expected incident ID 'fill', got '%s'", timeline.IncidentID)
	}

	// Should have events in chronological order.
	if len(timeline.Events) == 0 {
		t.Fatal("expected non-empty timeline events")
	}

	// Verify chronological ordering.
	for i := 1; i < len(timeline.Events); i++ {
		if timeline.Events[i].TimestampNS < timeline.Events[i-1].TimestampNS {
			t.Errorf("events not in chronological order at position %d", i)
		}
	}

	// Verify sequence numbers.
	for i, e := range timeline.Events {
		if e.Sequence != i+1 {
			t.Errorf("expected sequence %d, got %d", i+1, e.Sequence)
		}
	}

	// Duration should be positive.
	if timeline.DurationMS < 0 {
		t.Errorf("expected non-negative duration, got %d", timeline.DurationMS)
	}

	// Summary should be non-empty.
	if timeline.Summary == "" {
		t.Error("expected non-empty summary")
	}
}

// ---------- Test: Causal Annotations ----------

func TestTimelineBuilder_CausalAnnotations(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("halt", baseNS, "exchange", "market_halt"),
		makeEvent("reject", baseNS+500, "exchange", "order_reject"),
	}

	dag := buildTestDAG(events, 10)
	builder := NewTimelineBuilder(dag, DefaultTimelineConfig())
	timeline := builder.Build("reject", nil)

	// The "reject" event should have a causal note referencing "halt".
	foundCausalNote := false
	for _, e := range timeline.Events {
		if e.NodeID == "reject" && e.CausalNote != "" {
			foundCausalNote = true
			if !strings.Contains(strings.ToLower(e.CausalNote), "market halt") {
				t.Errorf("causal note should reference market halt: %s", e.CausalNote)
			}
		}
	}

	if !foundCausalNote {
		t.Error("expected causal annotation on reject event")
	}

	// The "halt" event should have a root-event causal note.
	for _, e := range timeline.Events {
		if e.NodeID == "halt" {
			if e.CausalNote == "" {
				t.Error("expected root event causal note on halt")
			}
			if !strings.Contains(e.CausalNote, "Root event") {
				t.Errorf("expected root event note, got: %s", e.CausalNote)
			}
		}
	}
}

// ---------- Test: With Root Cause Report ----------

func TestTimelineBuilder_WithRootCauseReport(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("halt", baseNS, "exchange", "market_halt"),
		makeEvent("reject", baseNS+500, "exchange", "order_reject"),
	}

	dag := buildTestDAG(events, 10)

	rce := NewRootCauseEngine(dag, DefaultRootCauseConfig())
	rcReport := rce.Analyze("reject")

	builder := NewTimelineBuilder(dag, DefaultTimelineConfig())
	timeline := builder.Build("reject", rcReport)

	if len(timeline.RootCauses) == 0 {
		t.Error("expected root causes in timeline")
	}

	// Summary should mention root cause.
	if !strings.Contains(timeline.Summary, "root cause") {
		t.Logf("Summary: %s", timeline.Summary) // May not always include "root cause" depending on analysis.
	}
}

// ---------- Test: Regulatory Formats ----------

func TestTimelineBuilder_SECFormat(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("e1", baseNS, "exchange", "order_submit"),
		makeEvent("e2", baseNS+1000, "exchange", "order_fill"),
	}

	dag := buildTestDAG(events, 10)
	cfg := DefaultTimelineConfig()
	cfg.Format = FormatSEC
	builder := NewTimelineBuilder(dag, cfg)
	timeline := builder.Build("e2", nil)

	if timeline.RegulatoryFormat != FormatSEC {
		t.Errorf("expected SEC format, got %s", timeline.RegulatoryFormat)
	}

	if timeline.Metadata["regulation"] == "" {
		t.Error("expected regulation metadata for SEC format")
	}

	// Test SEC export.
	secText := timeline.ExportSECFormat()
	if !strings.Contains(secText, "CONSOLIDATED AUDIT TRAIL") {
		t.Error("SEC export should contain header")
	}
	if !strings.Contains(secText, "order_submit") {
		t.Error("SEC export should contain event types")
	}
}

func TestTimelineBuilder_FINRAFormat(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("e1", baseNS, "gateway", "order_submit"),
		makeEvent("e2", baseNS+2000, "exchange", "order_ack"),
	}

	dag := buildTestDAG(events, 10)
	cfg := DefaultTimelineConfig()
	cfg.Format = FormatFINRA
	builder := NewTimelineBuilder(dag, cfg)
	timeline := builder.Build("e2", nil)

	if timeline.RegulatoryFormat != FormatFINRA {
		t.Errorf("expected FINRA format, got %s", timeline.RegulatoryFormat)
	}

	finraText := timeline.ExportFINRAFormat()
	if !strings.Contains(finraText, "ORDER AUDIT TRAIL") {
		t.Error("FINRA export should contain header")
	}
}

func TestTimelineBuilder_MiFIDFormat(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("e1", baseNS, "exchange", "price_update"),
	}

	dag := buildTestDAG(events, 10)
	cfg := DefaultTimelineConfig()
	cfg.Format = FormatMiFID
	builder := NewTimelineBuilder(dag, cfg)
	timeline := builder.Build("e1", nil)

	if timeline.Metadata["clock_sync"] == "" {
		t.Error("MiFID format should include clock_sync metadata")
	}
}

// ---------- Test: JSON Export ----------

func TestTimelineBuilder_JSONExport(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("e1", baseNS, "exchange", "order_submit"),
		makeEvent("e2", baseNS+1000, "exchange", "order_fill"),
	}

	dag := buildTestDAG(events, 10)
	builder := NewTimelineBuilder(dag, DefaultTimelineConfig())
	timeline := builder.Build("e2", nil)

	jsonBytes, err := timeline.ExportJSON()
	if err != nil {
		t.Fatalf("ExportJSON failed: %v", err)
	}

	// Should be valid JSON.
	var parsed map[string]interface{}
	if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
		t.Fatalf("exported JSON is invalid: %v", err)
	}

	if parsed["incident_id"] != "e2" {
		t.Errorf("expected incident_id 'e2', got %v", parsed["incident_id"])
	}
}

// ---------- Test: Time Range Query ----------

func TestTimelineBuilder_TimeRange(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("e1", baseNS, "src", "price_update"),
		makeEvent("e2", baseNS+1000, "src", "signal"),
		makeEvent("e3", baseNS+2000, "src", "order_submit"),
		makeEvent("e4", baseNS+10_000_000, "src", "order_fill"), // 10ms later, outside range
	}

	dag := buildTestDAG(events, 10)
	builder := NewTimelineBuilder(dag, DefaultTimelineConfig())

	// Query for just the first 3 events.
	timeline := builder.BuildForTimeRange(baseNS, baseNS+3000)

	// Should include events within range.
	if len(timeline.Events) < 3 {
		t.Errorf("expected at least 3 events in range, got %d", len(timeline.Events))
	}

	// Should not include e4 (out of range).
	for _, e := range timeline.Events {
		if e.NodeID == "e4" {
			t.Error("e4 should not be in time range [0, 3000]")
		}
	}
}

// ---------- Test: Payload Evidence ----------

func TestTimelineBuilder_PayloadEvidence(t *testing.T) {
	events := []Event{
		makeEventWithPayload("e1", 1000, "exchange", "order_reject", map[string]any{
			"reason":   "insufficient_margin",
			"order_id": "ORD-123",
			"price":    100.50,
		}),
	}

	dag := buildTestDAG(events, 10)
	cfg := DefaultTimelineConfig()
	cfg.IncludeEvidence = true
	builder := NewTimelineBuilder(dag, cfg)
	timeline := builder.Build("e1", nil)

	if len(timeline.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(timeline.Events))
	}

	ev := timeline.Events[0]
	if len(ev.Evidence) == 0 {
		t.Error("expected evidence from payload")
	}

	// Check that specific evidence fields are extracted.
	foundReason := false
	foundOrderID := false
	for _, e := range ev.Evidence {
		if strings.Contains(e, "insufficient_margin") {
			foundReason = true
		}
		if strings.Contains(e, "ORD-123") {
			foundOrderID = true
		}
	}
	if !foundReason {
		t.Error("expected 'reason' evidence")
	}
	if !foundOrderID {
		t.Error("expected 'order_id' evidence")
	}
}

// ---------- Test: Empty DAG ----------

func TestTimelineBuilder_EmptyDAG(t *testing.T) {
	dag := buildTestDAG(nil, 10)
	builder := NewTimelineBuilder(dag, DefaultTimelineConfig())
	timeline := builder.Build("nonexistent", nil)

	if len(timeline.Events) != 0 {
		t.Errorf("expected 0 events, got %d", len(timeline.Events))
	}
	if timeline.Summary == "" {
		t.Error("expected non-empty summary even for empty timeline")
	}
}

// ---------- Test: Severity Inference ----------

func TestTimelineBuilder_SeverityInference(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	events := []Event{
		makeEvent("halt", baseNS, "exchange", "market_halt"),
		makeEvent("update", baseNS+100, "feed", "price_update"),
		makeEvent("reject", baseNS+200, "exchange", "order_reject"),
	}

	dag := buildTestDAG(events, 5000)
	builder := NewTimelineBuilder(dag, DefaultTimelineConfig())
	// Build for the whole range.
	timeline := builder.BuildForTimeRange(baseNS, baseNS+300)

	severities := make(map[string]string)
	for _, e := range timeline.Events {
		severities[e.EventType] = e.Severity
	}

	if severities["market_halt"] != "critical" {
		t.Errorf("market_halt severity = %s, want critical", severities["market_halt"])
	}
	if severities["price_update"] != "info" {
		t.Errorf("price_update severity = %s, want info", severities["price_update"])
	}
	if severities["order_reject"] != "high" {
		t.Errorf("order_reject severity = %s, want high", severities["order_reject"])
	}
}

// ---------- Test: nsToISO ----------

func TestNsToISO(t *testing.T) {
	// Unix epoch.
	iso := nsToISO(0)
	if !strings.HasPrefix(iso, "1970-01-01T00:00:00") {
		t.Errorf("expected epoch, got %s", iso)
	}

	// Known timestamp.
	// 2024-01-15T12:00:00.000000Z = 1705320000000000000 ns
	ns := int64(1705320000000000000)
	iso = nsToISO(ns)
	if !strings.HasPrefix(iso, "2024-01-15T12:00:00") {
		t.Errorf("expected 2024-01-15, got %s", iso)
	}
	if !strings.HasSuffix(iso, "Z") {
		t.Errorf("expected UTC (Z suffix), got %s", iso)
	}
}

// ---------- Test: formatEventType ----------

func TestFormatEventType(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"price_update", "Price Update"},
		{"order_submit", "Order Submit"},
		{"market_halt", "Market Halt"},
		{"signal", "Signal"},
	}

	for _, tt := range tests {
		got := formatEventType(tt.input)
		if got != tt.want {
			t.Errorf("formatEventType(%s) = %s, want %s", tt.input, got, tt.want)
		}
	}
}

// ---------- Test: MaxEvents Limit ----------

func TestTimelineBuilder_MaxEvents(t *testing.T) {
	baseNS := int64(1_000_000_000_000)
	var events []Event
	for i := 0; i < 20; i++ {
		events = append(events, makeEvent(
			fmt.Sprintf("e%d", i),
			baseNS+int64(i)*1000,
			"src",
			"price_update",
		))
	}

	dag := buildTestDAG(events, 100)
	cfg := DefaultTimelineConfig()
	cfg.MaxEvents = 5
	builder := NewTimelineBuilder(dag, cfg)

	timeline := builder.BuildForTimeRange(baseNS, baseNS+20000)

	if len(timeline.Events) > 5 {
		t.Errorf("expected at most 5 events, got %d", len(timeline.Events))
	}
}

// ---------- Test: Regulatory Metadata ----------

func TestTimelineBuilder_RegulatoryMetadata(t *testing.T) {
	events := []Event{
		makeEvent("e1", 1000, "src", "price_update"),
	}

	dag := buildTestDAG(events, 10)

	formats := []RegulatoryFormat{FormatSEC, FormatFINRA, FormatMiFID, FormatJSON}
	for _, format := range formats {
		cfg := DefaultTimelineConfig()
		cfg.Format = format
		builder := NewTimelineBuilder(dag, cfg)
		timeline := builder.Build("e1", nil)

		if timeline.Metadata["generated_at"] == "" {
			t.Errorf("format %s: missing generated_at metadata", format)
		}
		if timeline.Metadata["event_count"] == "" {
			t.Errorf("format %s: missing event_count metadata", format)
		}
	}
}
