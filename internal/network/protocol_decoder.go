// Package network provides protocol decoders for financial trading protocols.
// Supports FIX 4.2/4.4/5.0 tag-value pairs, NASDAQ ITCH 5.0 binary format,
// and OUCH 4.2 order entry protocol.
package network

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Protocol enumeration
// ---------------------------------------------------------------------------

// Protocol identifies a decoded message's wire protocol.
type Protocol string

const (
	ProtocolFIX  Protocol = "FIX"
	ProtocolITCH Protocol = "ITCH"
	ProtocolOUCH Protocol = "OUCH"
)

// ---------------------------------------------------------------------------
// DecodedMessage: unified output of all protocol decoders
// ---------------------------------------------------------------------------

// DecodedMessage is the unified output of all protocol decoders.
type DecodedMessage struct {
	Protocol    Protocol          // FIX, ITCH, or OUCH
	MsgType     string            // e.g. "NewOrderSingle", "AddOrder", "EnterOrder"
	Fields      map[string]string // human-readable field name -> string value
	RawLength   int               // original byte length consumed
	SequenceNum int64             // protocol-level sequence number (-1 if absent)
	Timestamp   time.Time         // message timestamp if available
}

// ---------------------------------------------------------------------------
// FIX protocol decoder
// ---------------------------------------------------------------------------

// FIX field tag -> human-readable name mapping (covers 4.2/4.4/5.0 common fields).
var fixTagNames = map[int]string{
	7:   "BeginSeqNo",
	8:   "BeginString",
	9:   "BodyLength",
	10:  "CheckSum",
	11:  "ClOrdID",
	14:  "CumQty",
	15:  "Currency",
	16:  "EndSeqNo",
	17:  "ExecID",
	20:  "ExecTransType",
	21:  "HandlInst",
	22:  "SecurityIDSource",
	31:  "LastPx",
	32:  "LastQty",
	34:  "MsgSeqNum",
	35:  "MsgType",
	36:  "NewSeqNo",
	37:  "OrderID",
	38:  "OrderQty",
	39:  "OrdStatus",
	40:  "OrdType",
	41:  "OrigClOrdID",
	43:  "PossDupFlag",
	44:  "Price",
	45:  "RefSeqNum",
	47:  "Rule80A",
	48:  "SecurityID",
	49:  "SenderCompID",
	50:  "SenderSubID",
	52:  "SendingTime",
	54:  "Side",
	55:  "Symbol",
	56:  "TargetCompID",
	57:  "TargetSubID",
	58:  "Text",
	59:  "TimeInForce",
	60:  "TransactTime",
	63:  "SettlType",
	64:  "SettlDate",
	75:  "TradeDate",
	76:  "ExecBroker",
	97:  "PossResend",
	98:  "EncryptMethod",
	99:  "StopPx",
	100: "ExDestination",
	102: "CxlRejReason",
	103: "OrdRejReason",
	108: "HeartBtInt",
	109: "ClientID",
	110: "MinQty",
	112: "TestReqID",
	123: "GapFillFlag",
	141: "ResetSeqNumFlag",
	150: "ExecType",
	151: "LeavesQty",
	167: "SecurityType",
	207: "SecurityExchange",
	369: "LastMsgSeqNumProcessed",
	371: "RefTagID",
	372: "RefMsgType",
	373: "SessionRejectReason",
	434: "CxlRejResponseTo",
	453: "NoPartyIDs",
	526: "SecondaryClOrdID",
	527: "SecondaryExecID",
	584: "MassStatusReqID",
	1128: "ApplVerID",
	1129: "CstmApplVerID",
}

// FIX MsgType (tag 35) -> human-readable name.
var fixMsgTypeNames = map[string]string{
	"0": "Heartbeat",
	"1": "TestRequest",
	"2": "ResendRequest",
	"3": "Reject",
	"4": "SequenceReset",
	"5": "Logout",
	"8": "ExecutionReport",
	"9": "OrderCancelReject",
	"A": "Logon",
	"D": "NewOrderSingle",
	"E": "NewOrderList",
	"F": "OrderCancelRequest",
	"G": "OrderCancelReplaceRequest",
	"H": "OrderStatusRequest",
	"J": "AllocationInstruction",
	"R": "QuoteRequest",
	"S": "Quote",
	"V": "MarketDataRequest",
	"W": "MarketDataSnapshotFullRefresh",
	"X": "MarketDataIncrementalRefresh",
	"Y": "MarketDataRequestReject",
	"Z": "QuoteCancel",
	"AA": "DerivativeSecurityList",
	"AB": "NewOrderMultileg",
	"AG": "QuoteResponse",
	"AN": "RequestForPositions",
	"AP": "PositionReport",
	"BE": "UserRequest",
	"BF": "UserResponse",
}

// FIX Side (tag 54) values.
var fixSideNames = map[string]string{
	"1": "Buy",
	"2": "Sell",
	"3": "BuyMinus",
	"4": "SellPlus",
	"5": "SellShort",
	"6": "SellShortExempt",
}

// SOH is the FIX field delimiter (ASCII 0x01).
const SOH = byte(0x01)

// DecodeFIX parses a FIX message from raw bytes.
// It handles both SOH-delimited and pipe-delimited (for debugging) formats.
// Returns the decoded message and number of bytes consumed.
func DecodeFIX(data []byte) (DecodedMessage, int, error) {
	if len(data) == 0 {
		return DecodedMessage{}, 0, fmt.Errorf("fix: empty data")
	}

	// Determine delimiter: SOH (0x01) or pipe (|) for human-readable.
	delim := SOH
	if bytes.IndexByte(data, SOH) < 0 && bytes.IndexByte(data, '|') >= 0 {
		delim = '|'
	}

	// Find the end of the message: look for tag 10 (checksum).
	msgEnd := findFIXMessageEnd(data, delim)
	if msgEnd < 0 {
		return DecodedMessage{}, 0, fmt.Errorf("fix: no checksum tag (10=) found — possibly fragmented")
	}

	raw := data[:msgEnd]
	fields := make(map[string]string)
	var seqNum int64 = -1
	var msgType string
	var ts time.Time

	// Parse tag=value pairs.
	pos := 0
	for pos < len(raw) {
		// Find '='
		eqIdx := bytes.IndexByte(raw[pos:], '=')
		if eqIdx < 0 {
			break
		}
		tagStr := string(raw[pos : pos+eqIdx])
		pos += eqIdx + 1

		// Find delimiter
		delimIdx := bytes.IndexByte(raw[pos:], delim)
		var val string
		if delimIdx < 0 {
			val = string(raw[pos:])
			pos = len(raw)
		} else {
			val = string(raw[pos : pos+delimIdx])
			pos += delimIdx + 1
		}

		tagNum, err := strconv.Atoi(tagStr)
		if err != nil {
			fields[tagStr] = val
			continue
		}

		name, ok := fixTagNames[tagNum]
		if !ok {
			name = fmt.Sprintf("Tag%d", tagNum)
		}
		fields[name] = val

		switch tagNum {
		case 34:
			seqNum, _ = strconv.ParseInt(val, 10, 64)
		case 35:
			msgType = val
		case 52: // SendingTime
			ts = parseFIXTimestamp(val)
		case 60: // TransactTime — use if SendingTime not set
			if ts.IsZero() {
				ts = parseFIXTimestamp(val)
			}
		case 54: // Side — add human-readable
			if sideName, ok := fixSideNames[val]; ok {
				fields["SideName"] = sideName
			}
		}
	}

	typeName := msgType
	if n, ok := fixMsgTypeNames[msgType]; ok {
		typeName = n
	}

	return DecodedMessage{
		Protocol:    ProtocolFIX,
		MsgType:     typeName,
		Fields:      fields,
		RawLength:   msgEnd,
		SequenceNum: seqNum,
		Timestamp:   ts,
	}, msgEnd, nil
}

// findFIXMessageEnd finds the end of a FIX message by locating "10=xxx<delim>".
func findFIXMessageEnd(data []byte, delim byte) int {
	// Search for "10=" as tag start.
	target := []byte("10=")
	idx := 0
	for {
		pos := bytes.Index(data[idx:], target)
		if pos < 0 {
			return -1
		}
		absPos := idx + pos
		// Verify the character before is the delimiter or start of data.
		if absPos == 0 || data[absPos-1] == delim {
			// Find the delimiter after the value.
			endIdx := bytes.IndexByte(data[absPos+3:], delim)
			if endIdx < 0 {
				// Checksum is the last field; message ends at data boundary.
				return len(data)
			}
			return absPos + 3 + endIdx + 1
		}
		idx = absPos + 1
	}
}

// parseFIXTimestamp parses FIX timestamps like "20240115-12:30:45" or
// "20240115-12:30:45.123" or "20240115-12:30:45.123456".
func parseFIXTimestamp(s string) time.Time {
	layouts := []string{
		"20060102-15:04:05.999999999",
		"20060102-15:04:05.999999",
		"20060102-15:04:05.999",
		"20060102-15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// ---------------------------------------------------------------------------
// FIX TCP Reassembler — handles fragmented FIX messages across TCP segments
// ---------------------------------------------------------------------------

// FIXReassembler buffers TCP payloads and extracts complete FIX messages.
type FIXReassembler struct {
	buf bytes.Buffer
}

// NewFIXReassembler creates a new FIX TCP reassembler.
func NewFIXReassembler() *FIXReassembler {
	return &FIXReassembler{}
}

// Feed adds a TCP segment payload and returns any complete FIX messages found.
func (r *FIXReassembler) Feed(data []byte) ([]DecodedMessage, error) {
	r.buf.Write(data)
	var messages []DecodedMessage

	for {
		bufBytes := r.buf.Bytes()
		if len(bufBytes) == 0 {
			break
		}

		// FIX messages start with "8=FIX" or "8=FIXT".
		startIdx := bytes.Index(bufBytes, []byte("8=FIX"))
		if startIdx < 0 {
			// No FIX message start found; discard everything except last 4 bytes.
			keep := 4
			if r.buf.Len() < keep {
				keep = r.buf.Len()
			}
			tail := make([]byte, keep)
			copy(tail, bufBytes[len(bufBytes)-keep:])
			r.buf.Reset()
			r.buf.Write(tail)
			break
		}

		// Discard bytes before the message start.
		if startIdx > 0 {
			r.buf.Next(startIdx)
			bufBytes = r.buf.Bytes()
		}

		msg, consumed, err := DecodeFIX(bufBytes)
		if err != nil {
			// Message incomplete; wait for more data.
			break
		}

		messages = append(messages, msg)
		r.buf.Next(consumed)
	}

	return messages, nil
}

// Remaining returns the number of bytes still buffered.
func (r *FIXReassembler) Remaining() int {
	return r.buf.Len()
}

// ---------------------------------------------------------------------------
// ITCH 5.0 protocol decoder (NASDAQ TotalView)
// ---------------------------------------------------------------------------

// ITCH message types.
const (
	ITCHSystemEvent       byte = 'S'
	ITCHStockDirectory    byte = 'R'
	ITCHStockTradingAction byte = 'H'
	ITCHRegSHO            byte = 'Y'
	ITCHMarketParticipant byte = 'L'
	ITCHMWCBDecline       byte = 'V'
	ITCHMWCBStatus        byte = 'W'
	ITCHAddOrder          byte = 'A'
	ITCHAddOrderMPID      byte = 'F'
	ITCHOrderExecuted     byte = 'E'
	ITCHOrderExecutedPrice byte = 'C'
	ITCHOrderCancel       byte = 'X'
	ITCHOrderDelete       byte = 'D'
	ITCHOrderReplace      byte = 'U'
	ITCHTrade             byte = 'P'
	ITCHCrossTrade        byte = 'Q'
	ITCHBrokenTrade       byte = 'B'
	ITCHNOII             byte = 'I'
)

// itchMsgTypeNames maps ITCH message type byte to human-readable name.
var itchMsgTypeNames = map[byte]string{
	ITCHSystemEvent:        "SystemEvent",
	ITCHStockDirectory:     "StockDirectory",
	ITCHStockTradingAction: "StockTradingAction",
	ITCHRegSHO:             "RegSHORestriction",
	ITCHMarketParticipant:  "MarketParticipantPosition",
	ITCHMWCBDecline:        "MWCBDeclineLevel",
	ITCHMWCBStatus:         "MWCBStatus",
	ITCHAddOrder:           "AddOrder",
	ITCHAddOrderMPID:       "AddOrderMPID",
	ITCHOrderExecuted:      "OrderExecuted",
	ITCHOrderExecutedPrice: "OrderExecutedWithPrice",
	ITCHOrderCancel:        "OrderCancel",
	ITCHOrderDelete:        "OrderDelete",
	ITCHOrderReplace:       "OrderReplace",
	ITCHTrade:              "Trade",
	ITCHCrossTrade:         "CrossTrade",
	ITCHBrokenTrade:        "BrokenTrade",
	ITCHNOII:               "NOII",
}

// itchMsgSizes maps ITCH 5.0 message type to its fixed size (excluding the
// 2-byte length prefix used in the MoldUDP64 framing).
var itchMsgSizes = map[byte]int{
	ITCHSystemEvent:        12,
	ITCHStockDirectory:     39,
	ITCHStockTradingAction: 25,
	ITCHRegSHO:             20,
	ITCHMarketParticipant:  26,
	ITCHMWCBDecline:        35,
	ITCHMWCBStatus:         12,
	ITCHAddOrder:           36,
	ITCHAddOrderMPID:       40,
	ITCHOrderExecuted:      31,
	ITCHOrderExecutedPrice: 36,
	ITCHOrderCancel:        23,
	ITCHOrderDelete:        19,
	ITCHOrderReplace:       35,
	ITCHTrade:              44,
	ITCHCrossTrade:         40,
	ITCHBrokenTrade:        19,
	ITCHNOII:               50,
}

// DecodeITCH decodes a single ITCH 5.0 message from raw bytes.
// The data should start at the message type byte (no length prefix).
func DecodeITCH(data []byte) (DecodedMessage, int, error) {
	if len(data) < 1 {
		return DecodedMessage{}, 0, fmt.Errorf("itch: empty data")
	}

	msgType := data[0]
	size, ok := itchMsgSizes[msgType]
	if !ok {
		return DecodedMessage{}, 0, fmt.Errorf("itch: unknown message type 0x%02X ('%c')", msgType, msgType)
	}

	if len(data) < size {
		return DecodedMessage{}, 0, fmt.Errorf("itch: need %d bytes for %s, have %d",
			size, itchMsgTypeNames[msgType], len(data))
	}

	typeName := itchMsgTypeNames[msgType]
	fields := make(map[string]string)
	var ts time.Time

	// All ITCH messages have a 6-byte nanosecond timestamp at offset 1.
	if size >= 7 {
		nsFromMidnight := readITCHTimestamp(data[1:7])
		fields["TimestampNS"] = strconv.FormatUint(nsFromMidnight, 10)
		// Represent as duration from midnight for display.
		ts = time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(nsFromMidnight))
	}

	switch msgType {
	case ITCHAddOrder: // 'A': 36 bytes
		fields["OrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)
		fields["Side"] = string(data[15])
		fields["Shares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[16:20])), 10)
		fields["Stock"] = strings.TrimRight(string(data[20:28]), " ")
		fields["Price"] = formatITCHPrice(binary.BigEndian.Uint32(data[28:32]))
		// bytes 32-35: reserved

	case ITCHAddOrderMPID: // 'F': 40 bytes
		fields["OrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)
		fields["Side"] = string(data[15])
		fields["Shares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[16:20])), 10)
		fields["Stock"] = strings.TrimRight(string(data[20:28]), " ")
		fields["Price"] = formatITCHPrice(binary.BigEndian.Uint32(data[28:32]))
		fields["MPID"] = strings.TrimRight(string(data[32:36]), " ")

	case ITCHOrderExecuted: // 'E': 31 bytes
		fields["OrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)
		fields["ExecutedShares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[15:19])), 10)
		fields["MatchNumber"] = strconv.FormatUint(binary.BigEndian.Uint64(data[19:27]), 10)

	case ITCHOrderExecutedPrice: // 'C': 36 bytes
		fields["OrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)
		fields["ExecutedShares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[15:19])), 10)
		fields["MatchNumber"] = strconv.FormatUint(binary.BigEndian.Uint64(data[19:27]), 10)
		fields["Printable"] = string(data[27])
		fields["Price"] = formatITCHPrice(binary.BigEndian.Uint32(data[28:32]))

	case ITCHOrderCancel: // 'X': 23 bytes
		fields["OrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)
		fields["CancelledShares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[15:19])), 10)

	case ITCHOrderDelete: // 'D': 19 bytes
		fields["OrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)

	case ITCHOrderReplace: // 'U': 35 bytes
		fields["OrigOrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)
		fields["NewOrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[15:23]), 10)
		fields["Shares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[23:27])), 10)
		fields["Price"] = formatITCHPrice(binary.BigEndian.Uint32(data[27:31]))

	case ITCHTrade: // 'P': 44 bytes
		fields["OrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)
		fields["Side"] = string(data[15])
		fields["Shares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[16:20])), 10)
		fields["Stock"] = strings.TrimRight(string(data[20:28]), " ")
		fields["Price"] = formatITCHPrice(binary.BigEndian.Uint32(data[28:32]))
		fields["MatchNumber"] = strconv.FormatUint(binary.BigEndian.Uint64(data[32:40]), 10)

	case ITCHCrossTrade: // 'Q': 40 bytes
		fields["Shares"] = strconv.FormatUint(binary.BigEndian.Uint64(data[7:15]), 10)
		fields["Stock"] = strings.TrimRight(string(data[15:23]), " ")
		fields["CrossPrice"] = formatITCHPrice(binary.BigEndian.Uint32(data[23:27]))
		fields["MatchNumber"] = strconv.FormatUint(binary.BigEndian.Uint64(data[27:35]), 10)
		fields["CrossType"] = string(data[35])

	case ITCHSystemEvent: // 'S': 12 bytes
		if len(data) >= 8 {
			fields["EventCode"] = string(data[7])
		}

	case ITCHStockDirectory: // 'R': 39 bytes
		fields["Stock"] = strings.TrimRight(string(data[7:15]), " ")
		fields["MarketCategory"] = string(data[15])

	default:
		fields["RawType"] = fmt.Sprintf("%c", msgType)
	}

	return DecodedMessage{
		Protocol:    ProtocolITCH,
		MsgType:     typeName,
		Fields:      fields,
		RawLength:   size,
		SequenceNum: -1, // ITCH messages carry sequence in MoldUDP framing, not here
		Timestamp:   ts,
	}, size, nil
}

// readITCHTimestamp reads a 6-byte big-endian nanoseconds-since-midnight value.
func readITCHTimestamp(b []byte) uint64 {
	if len(b) < 6 {
		return 0
	}
	// 6 bytes, big-endian, zero-padded on the left.
	return uint64(b[0])<<40 | uint64(b[1])<<32 | uint64(b[2])<<24 |
		uint64(b[3])<<16 | uint64(b[4])<<8 | uint64(b[5])
}

// formatITCHPrice formats an ITCH price (fixed-point, 4 decimal places).
func formatITCHPrice(raw uint32) string {
	dollars := raw / 10000
	cents := raw % 10000
	return fmt.Sprintf("%d.%04d", dollars, cents)
}

// DecodeITCHStream decodes multiple consecutive ITCH messages from a byte stream.
func DecodeITCHStream(data []byte) ([]DecodedMessage, error) {
	var msgs []DecodedMessage
	offset := 0
	for offset < len(data) {
		msg, consumed, err := DecodeITCH(data[offset:])
		if err != nil {
			break // partial message at end
		}
		msgs = append(msgs, msg)
		offset += consumed
	}
	return msgs, nil
}

// ---------------------------------------------------------------------------
// OUCH 4.2 protocol decoder (Direct edge / NASDAQ order entry)
// ---------------------------------------------------------------------------

// OUCH message types (inbound to exchange).
const (
	OUCHEnterOrder         byte = 'O'
	OUCHReplaceOrder       byte = 'U'
	OUCHCancelOrder        byte = 'X'
	OUCHModifyOrder        byte = 'M'
)

// OUCH message types (outbound from exchange).
const (
	OUCHSystemEvent     byte = 'S'
	OUCHOrderAccepted   byte = 'A'
	OUCHOrderReplaced   byte = 'U' // Note: same as inbound replace
	OUCHOrderCanceled   byte = 'C'
	OUCHOrderAIQCanceled byte = 'D'
	OUCHOrderExecuted   byte = 'E'
	OUCHBrokenTrade     byte = 'B'
	OUCHOrderRejected   byte = 'J'
	OUCHCancelPending   byte = 'P'
	OUCHCancelReject    byte = 'I'
)

// ouchMsgTypeNames maps OUCH message type to human-readable name.
var ouchMsgTypeNames = map[byte]string{
	'O': "EnterOrder",
	'A': "OrderAccepted",
	'U': "ReplaceOrder",
	'E': "OrderExecuted",
	'C': "OrderCanceled",
	'X': "CancelOrder",
	'D': "OrderAIQCanceled",
	'J': "OrderRejected",
	'P': "CancelPending",
	'I': "CancelReject",
	'B': "BrokenTrade",
	'S': "SystemEvent",
	'M': "ModifyOrder",
}

// DecodeOUCH decodes a single OUCH message.
// OUCH messages are typically framed with a 2-byte length prefix (SoupBinTCP),
// but this function decodes from the message type byte.
func DecodeOUCH(data []byte) (DecodedMessage, int, error) {
	if len(data) < 1 {
		return DecodedMessage{}, 0, fmt.Errorf("ouch: empty data")
	}

	msgType := data[0]
	typeName, ok := ouchMsgTypeNames[msgType]
	if !ok {
		return DecodedMessage{}, 0, fmt.Errorf("ouch: unknown message type 0x%02X ('%c')", msgType, msgType)
	}

	fields := make(map[string]string)
	var consumed int

	switch msgType {
	case 'O': // EnterOrder: 49 bytes
		if len(data) < 49 {
			return DecodedMessage{}, 0, fmt.Errorf("ouch: EnterOrder needs 49 bytes, have %d", len(data))
		}
		fields["OrderToken"] = strings.TrimRight(string(data[1:15]), " ")
		fields["Side"] = string(data[15])
		fields["Shares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[16:20])), 10)
		fields["Symbol"] = strings.TrimRight(string(data[20:28]), " ")
		fields["Price"] = formatITCHPrice(binary.BigEndian.Uint32(data[28:32]))
		fields["TimeInForce"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[32:36])), 10)
		fields["Display"] = string(data[36])
		consumed = 49

	case 'A': // OrderAccepted: 66 bytes
		if len(data) < 66 {
			return DecodedMessage{}, 0, fmt.Errorf("ouch: OrderAccepted needs 66 bytes, have %d", len(data))
		}
		fields["TimestampNS"] = strconv.FormatUint(binary.BigEndian.Uint64(data[1:9]), 10)
		fields["OrderToken"] = strings.TrimRight(string(data[9:23]), " ")
		fields["Side"] = string(data[23])
		fields["Shares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[24:28])), 10)
		fields["Symbol"] = strings.TrimRight(string(data[28:36]), " ")
		fields["Price"] = formatITCHPrice(binary.BigEndian.Uint32(data[36:40]))
		fields["OrderRefNum"] = strconv.FormatUint(binary.BigEndian.Uint64(data[40:48]), 10)
		fields["OrderState"] = string(data[48])
		consumed = 66

	case 'E': // OrderExecuted: 40 bytes
		if len(data) < 40 {
			return DecodedMessage{}, 0, fmt.Errorf("ouch: OrderExecuted needs 40 bytes, have %d", len(data))
		}
		fields["TimestampNS"] = strconv.FormatUint(binary.BigEndian.Uint64(data[1:9]), 10)
		fields["OrderToken"] = strings.TrimRight(string(data[9:23]), " ")
		fields["ExecutedShares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[23:27])), 10)
		fields["ExecutionPrice"] = formatITCHPrice(binary.BigEndian.Uint32(data[27:31]))
		fields["MatchNumber"] = strconv.FormatUint(binary.BigEndian.Uint64(data[31:39]), 10)
		consumed = 40

	case 'C': // OrderCanceled: 28 bytes
		if len(data) < 28 {
			return DecodedMessage{}, 0, fmt.Errorf("ouch: OrderCanceled needs 28 bytes, have %d", len(data))
		}
		fields["TimestampNS"] = strconv.FormatUint(binary.BigEndian.Uint64(data[1:9]), 10)
		fields["OrderToken"] = strings.TrimRight(string(data[9:23]), " ")
		fields["DecrementShares"] = strconv.FormatUint(uint64(binary.BigEndian.Uint32(data[23:27])), 10)
		fields["Reason"] = string(data[27])
		consumed = 28

	case 'X': // CancelOrder: 15 bytes
		if len(data) < 15 {
			return DecodedMessage{}, 0, fmt.Errorf("ouch: CancelOrder needs 15 bytes, have %d", len(data))
		}
		fields["OrderToken"] = strings.TrimRight(string(data[1:15]), " ")
		consumed = 15

	case 'J': // OrderRejected: 24 bytes
		if len(data) < 24 {
			return DecodedMessage{}, 0, fmt.Errorf("ouch: OrderRejected needs 24 bytes, have %d", len(data))
		}
		fields["TimestampNS"] = strconv.FormatUint(binary.BigEndian.Uint64(data[1:9]), 10)
		fields["OrderToken"] = strings.TrimRight(string(data[9:23]), " ")
		fields["Reason"] = string(data[23])
		consumed = 24

	default:
		// For unrecognized but valid types, consume 1 byte.
		consumed = 1
	}

	return DecodedMessage{
		Protocol:    ProtocolOUCH,
		MsgType:     typeName,
		Fields:      fields,
		RawLength:   consumed,
		SequenceNum: -1,
	}, consumed, nil
}

// ---------------------------------------------------------------------------
// Auto-detect and decode
// ---------------------------------------------------------------------------

// DetectAndDecode tries to auto-detect the protocol from raw bytes and decode.
// It attempts FIX first (looks for "8=FIX"), then ITCH, then OUCH.
func DetectAndDecode(data []byte) (DecodedMessage, int, error) {
	if len(data) == 0 {
		return DecodedMessage{}, 0, fmt.Errorf("decode: empty data")
	}

	// FIX detection: starts with "8=FIX"
	if bytes.HasPrefix(data, []byte("8=FIX")) {
		return DecodeFIX(data)
	}

	// ITCH detection: first byte is a known ITCH message type
	if _, ok := itchMsgSizes[data[0]]; ok {
		return DecodeITCH(data)
	}

	// OUCH detection: first byte is a known OUCH message type
	if _, ok := ouchMsgTypeNames[data[0]]; ok {
		return DecodeOUCH(data)
	}

	return DecodedMessage{}, 0, fmt.Errorf("decode: unable to detect protocol from byte 0x%02X", data[0])
}
