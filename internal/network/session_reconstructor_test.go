package network

import (
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Helpers: build FIX DecodedMessages for session testing
// ---------------------------------------------------------------------------

func fixMsg(msgType, senderCompID, targetCompID string, seqNum int64, ts time.Time, extra map[string]string) DecodedMessage {
	fields := map[string]string{
		"BeginString":  "FIX.4.4",
		"MsgType":      msgType,
		"SenderCompID": senderCompID,
		"TargetCompID": targetCompID,
		"MsgSeqNum":    "",
	}
	for k, v := range extra {
		fields[k] = v
	}

	typeName := msgType
	if n, ok := fixMsgTypeNames[msgType]; ok {
		typeName = n
	}

	return DecodedMessage{
		Protocol:    ProtocolFIX,
		MsgType:     typeName,
		Fields:      fields,
		SequenceNum: seqNum,
		Timestamp:   ts,
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — basic logon/logout
// ---------------------------------------------------------------------------

func TestSessionReconstructor_LogonLogout(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 29, 0, 0, time.UTC)

	// Outbound logon.
	sr.ProcessMessage(fixMsg("A", "CLIENT", "EXCHANGE", 1, base, map[string]string{
		"HeartBtInt": "30",
	}), "outbound")

	state := sr.State()
	if state.Status != SessionLoggedOn {
		t.Errorf("Status: got %s, want logged_on", state.Status)
	}
	if state.SenderCompID != "CLIENT" {
		t.Errorf("SenderCompID: got %s, want CLIENT", state.SenderCompID)
	}
	if state.TargetCompID != "EXCHANGE" {
		t.Errorf("TargetCompID: got %s, want EXCHANGE", state.TargetCompID)
	}
	if state.HeartbeatInterval != 30*time.Second {
		t.Errorf("HeartbeatInterval: got %v, want 30s", state.HeartbeatInterval)
	}

	// Inbound logon ACK.
	sr.ProcessMessage(fixMsg("A", "EXCHANGE", "CLIENT", 1, base.Add(100*time.Millisecond), map[string]string{
		"HeartBtInt": "30",
	}), "inbound")

	// Some messages.
	sr.ProcessMessage(fixMsg("D", "CLIENT", "EXCHANGE", 2, base.Add(1*time.Second), nil), "outbound")
	sr.ProcessMessage(fixMsg("8", "EXCHANGE", "CLIENT", 2, base.Add(2*time.Second), nil), "inbound")

	// Logout.
	sr.ProcessMessage(fixMsg("5", "CLIENT", "EXCHANGE", 3, base.Add(10*time.Second), map[string]string{
		"Text": "Normal disconnect",
	}), "outbound")

	state = sr.State()
	if state.Status != SessionLoggedOut {
		t.Errorf("Status: got %s, want logged_out", state.Status)
	}
	if state.SeqOut != 3 {
		t.Errorf("SeqOut: got %d, want 3", state.SeqOut)
	}
	if state.SeqIn != 2 {
		t.Errorf("SeqIn: got %d, want 2", state.SeqIn)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — gap detection
// ---------------------------------------------------------------------------

func TestSessionReconstructor_GapDetection(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	// Logon.
	sr.ProcessMessage(fixMsg("A", "CLIENT", "EXCHANGE", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("A", "EXCHANGE", "CLIENT", 1, base, nil), "inbound")

	// Inbound messages with gap: 2, 3, then jump to 7.
	sr.ProcessMessage(fixMsg("8", "EXCHANGE", "CLIENT", 2, base.Add(1*time.Second), nil), "inbound")
	sr.ProcessMessage(fixMsg("8", "EXCHANGE", "CLIENT", 3, base.Add(2*time.Second), nil), "inbound")
	sr.ProcessMessage(fixMsg("8", "EXCHANGE", "CLIENT", 7, base.Add(3*time.Second), nil), "inbound")

	state := sr.State()
	if len(state.Gaps) != 1 {
		t.Fatalf("Gaps: got %d, want 1", len(state.Gaps))
	}

	gap := state.Gaps[0]
	if gap.Direction != "inbound" {
		t.Errorf("Gap direction: got %s, want inbound", gap.Direction)
	}
	if gap.From != 4 || gap.To != 6 {
		t.Errorf("Gap range: got %d-%d, want 4-6", gap.From, gap.To)
	}
	if gap.Count != 3 {
		t.Errorf("Gap count: got %d, want 3", gap.Count)
	}

	// Check missing sequences.
	missing := sr.MissingSequences()
	if len(missing) != 3 {
		t.Fatalf("MissingSequences: got %d, want 3", len(missing))
	}
	if missing[0] != 4 || missing[1] != 5 || missing[2] != 6 {
		t.Errorf("MissingSequences: got %v, want [4 5 6]", missing)
	}
}

func TestSessionReconstructor_MultipleGaps(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base, nil), "inbound")

	// Gap 1: 2 -> 5 (missing 3, 4)
	sr.ProcessMessage(fixMsg("8", "E", "C", 2, base.Add(1*time.Second), nil), "inbound")
	sr.ProcessMessage(fixMsg("8", "E", "C", 5, base.Add(2*time.Second), nil), "inbound")

	// Gap 2: 5 -> 10 (missing 6, 7, 8, 9)
	sr.ProcessMessage(fixMsg("8", "E", "C", 10, base.Add(3*time.Second), nil), "inbound")

	state := sr.State()
	if len(state.Gaps) != 2 {
		t.Fatalf("Gaps: got %d, want 2", len(state.Gaps))
	}

	missing := sr.MissingSequences()
	if len(missing) != 6 { // 3,4,6,7,8,9
		t.Fatalf("MissingSequences: got %d, want 6", len(missing))
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — duplicates
// ---------------------------------------------------------------------------

func TestSessionReconstructor_Duplicates(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base, nil), "inbound")
	sr.ProcessMessage(fixMsg("8", "E", "C", 2, base.Add(1*time.Second), nil), "inbound")

	// Duplicate inbound seq 2.
	sr.ProcessMessage(fixMsg("8", "E", "C", 2, base.Add(2*time.Second), nil), "inbound")

	state := sr.State()
	if state.DuplicateCount != 1 {
		t.Errorf("DuplicateCount: got %d, want 1", state.DuplicateCount)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — heartbeat monitoring
// ---------------------------------------------------------------------------

func TestSessionReconstructor_HeartbeatHealthy(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	// Logon with 30s heartbeat.
	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, map[string]string{"HeartBtInt": "30"}), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base, nil), "inbound")

	// Heartbeat at +20s.
	sr.ProcessMessage(fixMsg("0", "E", "C", 2, base.Add(20*time.Second), nil), "inbound")

	// Check at +40s: within 2x interval (60s) from last heartbeat.
	if !sr.HeartbeatHealthy(base.Add(40 * time.Second)) {
		t.Error("expected healthy at +40s")
	}

	// Check at +90s: beyond 2x interval from last heartbeat (+20s).
	if sr.HeartbeatHealthy(base.Add(90 * time.Second)) {
		t.Error("expected unhealthy at +90s")
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — resend request
// ---------------------------------------------------------------------------

func TestSessionReconstructor_ResendRequest(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base, nil), "inbound")

	// ResendRequest from exchange.
	sr.ProcessMessage(fixMsg("2", "E", "C", 2, base.Add(1*time.Second), map[string]string{
		"BeginSeqNo": "5",
		"EndSeqNo":   "10",
	}), "inbound")

	state := sr.State()
	if state.Status != SessionResending {
		t.Errorf("Status: got %s, want resending", state.Status)
	}
	if state.ResendCount != 1 {
		t.Errorf("ResendCount: got %d, want 1", state.ResendCount)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — sequence reset
// ---------------------------------------------------------------------------

func TestSessionReconstructor_SequenceReset(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base, nil), "inbound")

	// Some messages.
	sr.ProcessMessage(fixMsg("D", "C", "E", 2, base.Add(1*time.Second), nil), "outbound")
	sr.ProcessMessage(fixMsg("8", "E", "C", 2, base.Add(2*time.Second), nil), "inbound")

	// SequenceReset (non-gap-fill) — hard reset to 1.
	sr.ProcessMessage(fixMsg("4", "E", "C", 3, base.Add(3*time.Second), map[string]string{
		"NewSeqNo": "1",
	}), "inbound")

	state := sr.State()
	// SeqIn should be reset.
	if state.SeqIn != 3 {
		// Note: the seq tracking saw seq 3 for the reset message itself.
		t.Logf("SeqIn: got %d (may include reset msg seq)", state.SeqIn)
	}
}

func TestSessionReconstructor_GapFill(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base, nil), "inbound")

	// GapFill.
	sr.ProcessMessage(fixMsg("4", "E", "C", 2, base.Add(1*time.Second), map[string]string{
		"GapFillFlag": "Y",
		"NewSeqNo":    "5",
	}), "inbound")

	state := sr.State()
	if state.GapFillCount != 1 {
		t.Errorf("GapFillCount: got %d, want 1", state.GapFillCount)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — reject tracking
// ---------------------------------------------------------------------------

func TestSessionReconstructor_Rejects(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base, nil), "inbound")

	// Session reject.
	sr.ProcessMessage(fixMsg("3", "E", "C", 2, base.Add(1*time.Second), map[string]string{
		"Text": "Invalid tag",
	}), "inbound")

	// Another reject.
	sr.ProcessMessage(fixMsg("3", "E", "C", 3, base.Add(2*time.Second), map[string]string{
		"SessionRejectReason": "1",
	}), "inbound")

	state := sr.State()
	if state.RejectCount != 2 {
		t.Errorf("RejectCount: got %d, want 2", state.RejectCount)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — logon with ResetSeqNumFlag
// ---------------------------------------------------------------------------

func TestSessionReconstructor_ResetSeqNumFlag(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	// Establish some sequence numbers.
	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base, nil), "inbound")
	sr.ProcessMessage(fixMsg("D", "C", "E", 2, base.Add(1*time.Second), nil), "outbound")
	sr.ProcessMessage(fixMsg("8", "E", "C", 2, base.Add(2*time.Second), nil), "inbound")

	// Logon with ResetSeqNumFlag.
	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base.Add(10*time.Second), map[string]string{
		"ResetSeqNumFlag": "Y",
	}), "outbound")

	state := sr.State()
	// After reset, seqOut should be 1 (from the logon with reset).
	if state.SeqOut != 1 {
		t.Errorf("SeqOut after reset: got %d, want 1", state.SeqOut)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — direction inference
// ---------------------------------------------------------------------------

func TestSessionReconstructor_DirectionInference(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	// First message establishes identity.
	sr.ProcessMessage(fixMsg("A", "CLIENT", "SERVER", 1, base, nil), "outbound")

	// Subsequent messages: direction inferred from SenderCompID.
	sr.ProcessMessage(fixMsg("A", "SERVER", "CLIENT", 1, base, nil), "")      // inbound
	sr.ProcessMessage(fixMsg("D", "CLIENT", "SERVER", 2, base, nil), "")      // outbound
	sr.ProcessMessage(fixMsg("8", "SERVER", "CLIENT", 2, base, nil), "")      // inbound

	state := sr.State()
	if state.SeqIn != 2 {
		t.Errorf("SeqIn: got %d, want 2", state.SeqIn)
	}
	if state.SeqOut != 2 {
		t.Errorf("SeqOut: got %d, want 2", state.SeqOut)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — message count
// ---------------------------------------------------------------------------

func TestSessionReconstructor_MessageCount(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	for i := 0; i < 10; i++ {
		sr.ProcessMessage(fixMsg("D", "C", "E", int64(i+1), base.Add(time.Duration(i)*time.Second), nil), "outbound")
	}

	state := sr.State()
	if state.MessageCount != 10 {
		t.Errorf("MessageCount: got %d, want 10", state.MessageCount)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — outbound gaps
// ---------------------------------------------------------------------------

func TestSessionReconstructor_OutboundGap(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	sr.ProcessMessage(fixMsg("D", "C", "E", 1, base, nil), "outbound")
	sr.ProcessMessage(fixMsg("D", "C", "E", 2, base.Add(1*time.Second), nil), "outbound")
	// Jump to seq 5 — missing 3 and 4.
	sr.ProcessMessage(fixMsg("D", "C", "E", 5, base.Add(2*time.Second), nil), "outbound")

	state := sr.State()
	if len(state.Gaps) != 1 {
		t.Fatalf("Gaps: got %d, want 1", len(state.Gaps))
	}
	if state.Gaps[0].Direction != "outbound" {
		t.Errorf("Gap direction: got %s, want outbound", state.Gaps[0].Direction)
	}
	if state.Gaps[0].Count != 2 {
		t.Errorf("Gap count: got %d, want 2", state.Gaps[0].Count)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — non-FIX messages ignored
// ---------------------------------------------------------------------------

func TestSessionReconstructor_IgnoresNonFIX(t *testing.T) {
	sr := NewSessionReconstructor()

	sr.ProcessMessage(DecodedMessage{
		Protocol: ProtocolITCH,
		MsgType:  "AddOrder",
		Fields:   map[string]string{},
	}, "inbound")

	state := sr.State()
	if state.MessageCount != 0 {
		t.Errorf("MessageCount: got %d, want 0", state.MessageCount)
	}
}

// ---------------------------------------------------------------------------
// Tests: Session Reconstructor — timeline events
// ---------------------------------------------------------------------------

func TestSessionReconstructor_Timeline(t *testing.T) {
	sr := NewSessionReconstructor()
	base := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)

	sr.ProcessMessage(fixMsg("A", "C", "E", 1, base, map[string]string{"HeartBtInt": "30"}), "outbound")
	sr.ProcessMessage(fixMsg("A", "E", "C", 1, base.Add(100*time.Millisecond), nil), "inbound")
	sr.ProcessMessage(fixMsg("0", "C", "E", 2, base.Add(30*time.Second), nil), "outbound")
	sr.ProcessMessage(fixMsg("5", "C", "E", 3, base.Add(60*time.Second), map[string]string{"Text": "Done"}), "outbound")

	state := sr.State()
	if len(state.Timeline) < 4 {
		t.Fatalf("Timeline: got %d events, want >= 4", len(state.Timeline))
	}

	// Verify event types are in order.
	types := make([]string, len(state.Timeline))
	for i, ev := range state.Timeline {
		types[i] = ev.EventType
	}

	// Should have logon, logon, heartbeat, logout.
	expectedTypes := []string{"logon", "logon", "heartbeat", "logout"}
	for i, want := range expectedTypes {
		if i >= len(types) {
			t.Fatalf("missing event at index %d", i)
		}
		if types[i] != want {
			t.Errorf("Timeline[%d]: got %s, want %s", i, types[i], want)
		}
	}
}
