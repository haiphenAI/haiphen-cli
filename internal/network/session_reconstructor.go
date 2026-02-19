package network

import (
	"fmt"
	"sort"
	"strconv"
	"time"
)

// ---------------------------------------------------------------------------
// FIX Session State Machine
// ---------------------------------------------------------------------------

// SessionStatus represents the current state of a FIX session.
type SessionStatus string

const (
	SessionDisconnected SessionStatus = "disconnected"
	SessionConnecting   SessionStatus = "connecting"
	SessionLoggedOn     SessionStatus = "logged_on"
	SessionLoggedOut    SessionStatus = "logged_out"
	SessionResending    SessionStatus = "resending"
)

// SequenceGap represents a detected gap in message sequence numbers.
type SequenceGap struct {
	Direction string `json:"direction"` // "inbound" or "outbound"
	From      int64  `json:"from"`      // first missing sequence number
	To        int64  `json:"to"`        // last missing sequence number (inclusive)
	Count     int64  `json:"count"`     // number of missing messages
	DetectedAt time.Time `json:"detected_at"`
}

// SessionEvent records a significant event in the session timeline.
type SessionEvent struct {
	Timestamp time.Time `json:"timestamp"`
	EventType string    `json:"event_type"` // "logon", "logout", "gap_detected", "heartbeat", etc.
	Detail    string    `json:"detail"`
	SeqNum    int64     `json:"seq_num,omitempty"`
}

// SessionState is the complete reconstructed state of a FIX session.
type SessionState struct {
	Status            SessionStatus  `json:"status"`
	SenderCompID      string         `json:"sender_comp_id"`
	TargetCompID      string         `json:"target_comp_id"`
	BeginString       string         `json:"begin_string"` // e.g. "FIX.4.4"
	SeqIn             int64          `json:"seq_in"`              // highest inbound sequence number seen
	SeqOut            int64          `json:"seq_out"`             // highest outbound sequence number seen
	Gaps              []SequenceGap  `json:"gaps"`
	HeartbeatInterval time.Duration  `json:"heartbeat_interval"`
	RejectCount       int            `json:"reject_count"`
	ResendCount       int            `json:"resend_count"`
	DuplicateCount    int            `json:"duplicate_count"`
	GapFillCount      int            `json:"gap_fill_count"`
	MessageCount      int            `json:"message_count"`
	Timeline          []SessionEvent `json:"timeline"`
	LastActivity      time.Time      `json:"last_activity"`
	LogonTime         time.Time      `json:"logon_time"`
	LogoutTime        time.Time      `json:"logout_time"`
}

// ---------------------------------------------------------------------------
// SessionReconstructor
// ---------------------------------------------------------------------------

// SessionReconstructor tracks FIX session state by processing decoded FIX messages.
type SessionReconstructor struct {
	// Session identification (from first Logon or any message).
	senderCompID string
	targetCompID string
	beginString  string

	// Sequence tracking (separately for inbound/outbound).
	seqIn  int64 // highest inbound seq seen
	seqOut int64 // highest outbound seq seen

	// Inbound and outbound sequence numbers we have seen.
	seenInbound  map[int64]bool
	seenOutbound map[int64]bool

	// Detected gaps.
	gaps []SequenceGap

	// Session state.
	status            SessionStatus
	heartbeatInterval time.Duration
	rejectCount       int
	resendCount       int
	duplicateCount    int
	gapFillCount      int
	messageCount      int

	// Timeline.
	timeline     []SessionEvent
	lastActivity time.Time
	logonTime    time.Time
	logoutTime   time.Time

	// Heartbeat monitoring.
	lastHeartbeatIn  time.Time
	lastHeartbeatOut time.Time
}

// NewSessionReconstructor creates a new FIX session reconstructor.
func NewSessionReconstructor() *SessionReconstructor {
	return &SessionReconstructor{
		status:       SessionDisconnected,
		seenInbound:  make(map[int64]bool),
		seenOutbound: make(map[int64]bool),
	}
}

// ProcessMessage processes a single decoded FIX message and updates session state.
// The `direction` parameter specifies whether this is an "inbound" (from counterparty)
// or "outbound" (from us) message. If direction is empty, it is inferred from
// SenderCompID/TargetCompID if session IDs are established.
func (sr *SessionReconstructor) ProcessMessage(msg DecodedMessage, direction string) {
	if msg.Protocol != ProtocolFIX {
		return
	}

	sr.messageCount++

	// Extract key fields.
	sender := msg.Fields["SenderCompID"]
	target := msg.Fields["TargetCompID"]
	beginStr := msg.Fields["BeginString"]

	// Establish session identity from first message.
	if sr.senderCompID == "" && sender != "" {
		if direction == "outbound" || direction == "" {
			sr.senderCompID = sender
			sr.targetCompID = target
		} else {
			sr.senderCompID = target
			sr.targetCompID = sender
		}
	}
	if sr.beginString == "" && beginStr != "" {
		sr.beginString = beginStr
	}

	// Infer direction from SenderCompID.
	if direction == "" {
		if sender == sr.senderCompID {
			direction = "outbound"
		} else {
			direction = "inbound"
		}
	}

	// Timestamp.
	ts := msg.Timestamp
	if !ts.IsZero() {
		sr.lastActivity = ts
	}

	// Handle specific message types.
	msgType := msg.Fields["MsgType"]
	if msgType == "" {
		// Use the decoded MsgType field
		msgType = msgTypeToCode(msg.MsgType)
	}

	// Process Logon first (may reset sequence numbers before we track them).
	if msgType == "A" {
		sr.handleLogon(msg, direction, ts)
	}

	// Sequence number tracking (after potential reset by Logon).
	if msg.SequenceNum > 0 {
		sr.trackSequence(msg.SequenceNum, direction, ts)
	}

	switch msgType {
	case "A": // Logon — already handled above
		// no-op
	case "5": // Logout
		sr.handleLogout(msg, direction, ts)
	case "0": // Heartbeat
		sr.handleHeartbeat(direction, ts)
	case "1": // TestRequest
		sr.addEvent(ts, "test_request", fmt.Sprintf("TestRequest %s", direction))
	case "2": // ResendRequest
		sr.handleResendRequest(msg, direction, ts)
	case "4": // SequenceReset
		sr.handleSequenceReset(msg, direction, ts)
	case "3": // Reject
		sr.rejectCount++
		reason := msg.Fields["Text"]
		if reason == "" {
			reason = msg.Fields["SessionRejectReason"]
		}
		sr.addEvent(ts, "reject", fmt.Sprintf("Session reject %s: %s", direction, reason))
	}
}

// trackSequence records a sequence number and detects gaps.
func (sr *SessionReconstructor) trackSequence(seq int64, direction string, ts time.Time) {
	if direction == "inbound" {
		// Check for duplicates.
		if sr.seenInbound[seq] {
			sr.duplicateCount++
			sr.addEvent(ts, "duplicate", fmt.Sprintf("Duplicate inbound seq %d", seq))
			return
		}
		sr.seenInbound[seq] = true

		// Check for gap: if we expect seq > seqIn+1 and haven't seen them.
		if sr.seqIn > 0 && seq > sr.seqIn+1 {
			gap := SequenceGap{
				Direction:  "inbound",
				From:       sr.seqIn + 1,
				To:         seq - 1,
				Count:      seq - sr.seqIn - 1,
				DetectedAt: ts,
			}
			sr.gaps = append(sr.gaps, gap)
			sr.addEvent(ts, "gap_detected", fmt.Sprintf("Inbound gap: seq %d-%d (%d msgs)", gap.From, gap.To, gap.Count))
		}
		if seq > sr.seqIn {
			sr.seqIn = seq
		}
	} else {
		if sr.seenOutbound[seq] {
			sr.duplicateCount++
			sr.addEvent(ts, "duplicate", fmt.Sprintf("Duplicate outbound seq %d", seq))
			return
		}
		sr.seenOutbound[seq] = true

		if sr.seqOut > 0 && seq > sr.seqOut+1 {
			gap := SequenceGap{
				Direction:  "outbound",
				From:       sr.seqOut + 1,
				To:         seq - 1,
				Count:      seq - sr.seqOut - 1,
				DetectedAt: ts,
			}
			sr.gaps = append(sr.gaps, gap)
			sr.addEvent(ts, "gap_detected", fmt.Sprintf("Outbound gap: seq %d-%d (%d msgs)", gap.From, gap.To, gap.Count))
		}
		if seq > sr.seqOut {
			sr.seqOut = seq
		}
	}
}

// handleLogon processes a FIX Logon message.
func (sr *SessionReconstructor) handleLogon(msg DecodedMessage, direction string, ts time.Time) {
	sr.status = SessionLoggedOn
	if sr.logonTime.IsZero() {
		sr.logonTime = ts
	}

	// Extract HeartBtInt.
	if hbi, ok := msg.Fields["HeartBtInt"]; ok {
		if seconds, err := strconv.Atoi(hbi); err == nil {
			sr.heartbeatInterval = time.Duration(seconds) * time.Second
		}
	}

	// Check ResetSeqNumFlag.
	if msg.Fields["ResetSeqNumFlag"] == "Y" {
		sr.addEvent(ts, "seq_reset", "Sequence numbers reset via Logon ResetSeqNumFlag")
		sr.seqIn = 0
		sr.seqOut = 0
		sr.seenInbound = make(map[int64]bool)
		sr.seenOutbound = make(map[int64]bool)
	}

	sr.addEvent(ts, "logon", fmt.Sprintf("Logon %s: %s -> %s (HBI=%s)",
		direction, msg.Fields["SenderCompID"], msg.Fields["TargetCompID"], msg.Fields["HeartBtInt"]))
}

// handleLogout processes a FIX Logout message.
func (sr *SessionReconstructor) handleLogout(msg DecodedMessage, direction string, ts time.Time) {
	sr.status = SessionLoggedOut
	sr.logoutTime = ts
	reason := msg.Fields["Text"]
	sr.addEvent(ts, "logout", fmt.Sprintf("Logout %s: %s", direction, reason))
}

// handleHeartbeat processes a FIX Heartbeat message.
func (sr *SessionReconstructor) handleHeartbeat(direction string, ts time.Time) {
	if direction == "inbound" {
		sr.lastHeartbeatIn = ts
	} else {
		sr.lastHeartbeatOut = ts
	}
	sr.addEvent(ts, "heartbeat", fmt.Sprintf("Heartbeat %s", direction))
}

// handleResendRequest processes a FIX ResendRequest.
func (sr *SessionReconstructor) handleResendRequest(msg DecodedMessage, direction string, ts time.Time) {
	sr.resendCount++
	sr.status = SessionResending
	beginSeq := msg.Fields["BeginSeqNo"]
	endSeq := msg.Fields["EndSeqNo"]
	sr.addEvent(ts, "resend_request", fmt.Sprintf("ResendRequest %s: seq %s-%s", direction, beginSeq, endSeq))
}

// handleSequenceReset processes a FIX SequenceReset.
func (sr *SessionReconstructor) handleSequenceReset(msg DecodedMessage, direction string, ts time.Time) {
	gapFill := msg.Fields["GapFillFlag"] == "Y"
	newSeq := msg.Fields["NewSeqNo"]

	if gapFill {
		sr.gapFillCount++
		sr.addEvent(ts, "gap_fill", fmt.Sprintf("GapFill %s: new seq %s", direction, newSeq))
	} else {
		sr.addEvent(ts, "seq_reset", fmt.Sprintf("SequenceReset %s: new seq %s", direction, newSeq))
		// Hard reset: update expected sequence.
		if newSeqNum, err := strconv.ParseInt(newSeq, 10, 64); err == nil {
			if direction == "inbound" {
				sr.seqIn = newSeqNum - 1
			} else {
				sr.seqOut = newSeqNum - 1
			}
		}
	}
}

func (sr *SessionReconstructor) addEvent(ts time.Time, eventType, detail string) {
	sr.timeline = append(sr.timeline, SessionEvent{
		Timestamp: ts,
		EventType: eventType,
		Detail:    detail,
	})
}

// State returns the current session state.
func (sr *SessionReconstructor) State() SessionState {
	return SessionState{
		Status:            sr.status,
		SenderCompID:      sr.senderCompID,
		TargetCompID:      sr.targetCompID,
		BeginString:       sr.beginString,
		SeqIn:             sr.seqIn,
		SeqOut:            sr.seqOut,
		Gaps:              sr.gaps,
		HeartbeatInterval: sr.heartbeatInterval,
		RejectCount:       sr.rejectCount,
		ResendCount:       sr.resendCount,
		DuplicateCount:    sr.duplicateCount,
		GapFillCount:      sr.gapFillCount,
		MessageCount:      sr.messageCount,
		Timeline:          sr.timeline,
		LastActivity:      sr.lastActivity,
		LogonTime:         sr.logonTime,
		LogoutTime:        sr.logoutTime,
	}
}

// MissingSequences returns all sequence numbers in detected gaps.
func (sr *SessionReconstructor) MissingSequences() []int64 {
	var missing []int64
	for _, gap := range sr.gaps {
		for seq := gap.From; seq <= gap.To; seq++ {
			missing = append(missing, seq)
		}
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i] < missing[j] })
	return missing
}

// HeartbeatHealthy checks if heartbeats are being received within
// the expected interval (with a tolerance of 2x).
func (sr *SessionReconstructor) HeartbeatHealthy(now time.Time) bool {
	if sr.heartbeatInterval <= 0 {
		return true // no heartbeat interval known
	}
	if sr.lastHeartbeatIn.IsZero() {
		return true // no heartbeats received yet (session may be new)
	}
	return now.Sub(sr.lastHeartbeatIn) < sr.heartbeatInterval*2
}

// msgTypeToCode converts a human-readable MsgType name back to the FIX code.
func msgTypeToCode(name string) string {
	for code, n := range fixMsgTypeNames {
		if n == name {
			return code
		}
	}
	return name
}
