package network

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Helpers: build synthetic FIX messages
// ---------------------------------------------------------------------------

// buildFIXMessage constructs a FIX message from tag-value pairs using SOH delimiter.
func buildFIXMessage(pairs [][2]string) []byte {
	var buf bytes.Buffer
	for _, p := range pairs {
		buf.WriteString(p[0])
		buf.WriteByte('=')
		buf.WriteString(p[1])
		buf.WriteByte(SOH)
	}
	return buf.Bytes()
}

// buildFIXMessagePipe constructs a FIX message using pipe delimiter.
func buildFIXMessagePipe(pairs [][2]string) []byte {
	var buf bytes.Buffer
	for _, p := range pairs {
		buf.WriteString(p[0])
		buf.WriteByte('=')
		buf.WriteString(p[1])
		buf.WriteByte('|')
	}
	return buf.Bytes()
}

// ---------------------------------------------------------------------------
// Tests: FIX protocol decoder — basic
// ---------------------------------------------------------------------------

func TestDecodeFIX_NewOrderSingle(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"},
		{"9", "100"},
		{"35", "D"},
		{"34", "42"},
		{"49", "CLIENT1"},
		{"56", "EXCHANGE"},
		{"11", "ORD-001"},
		{"55", "AAPL"},
		{"54", "1"},
		{"38", "100"},
		{"44", "150.25"},
		{"40", "2"},
		{"52", "20240115-12:30:45.123"},
		{"10", "128"},
	})

	decoded, consumed, err := DecodeFIX(msg)
	if err != nil {
		t.Fatalf("DecodeFIX: %v", err)
	}
	if consumed == 0 {
		t.Fatal("consumed 0 bytes")
	}
	if decoded.Protocol != ProtocolFIX {
		t.Errorf("Protocol: got %s, want FIX", decoded.Protocol)
	}
	if decoded.MsgType != "NewOrderSingle" {
		t.Errorf("MsgType: got %s, want NewOrderSingle", decoded.MsgType)
	}
	if decoded.SequenceNum != 42 {
		t.Errorf("SequenceNum: got %d, want 42", decoded.SequenceNum)
	}
	if decoded.Timestamp.IsZero() {
		t.Error("Timestamp should not be zero")
	}

	tests := []struct {
		field string
		want  string
	}{
		{"ClOrdID", "ORD-001"},
		{"Symbol", "AAPL"},
		{"Side", "1"},
		{"SideName", "Buy"},
		{"OrderQty", "100"},
		{"Price", "150.25"},
		{"SenderCompID", "CLIENT1"},
		{"TargetCompID", "EXCHANGE"},
		{"BeginString", "FIX.4.4"},
	}

	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			got, ok := decoded.Fields[tt.field]
			if !ok {
				t.Fatalf("field %s not found", tt.field)
			}
			if got != tt.want {
				t.Errorf("%s: got %q, want %q", tt.field, got, tt.want)
			}
		})
	}
}

func TestDecodeFIX_ExecutionReport(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIX.4.2"},
		{"9", "150"},
		{"35", "8"},
		{"34", "100"},
		{"49", "EXCHANGE"},
		{"56", "CLIENT1"},
		{"17", "EXEC-001"},
		{"37", "ORD-001"},
		{"55", "MSFT"},
		{"54", "2"},
		{"39", "2"},
		{"150", "F"},
		{"151", "0"},
		{"14", "500"},
		{"31", "310.50"},
		{"32", "500"},
		{"60", "20240115-14:00:00"},
		{"10", "042"},
	})

	decoded, _, err := DecodeFIX(msg)
	if err != nil {
		t.Fatalf("DecodeFIX: %v", err)
	}
	if decoded.MsgType != "ExecutionReport" {
		t.Errorf("MsgType: got %s, want ExecutionReport", decoded.MsgType)
	}
	if decoded.Fields["ExecID"] != "EXEC-001" {
		t.Errorf("ExecID: got %s", decoded.Fields["ExecID"])
	}
	if decoded.Fields["SideName"] != "Sell" {
		t.Errorf("SideName: got %s, want Sell", decoded.Fields["SideName"])
	}
}

func TestDecodeFIX_Logon(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"},
		{"9", "50"},
		{"35", "A"},
		{"34", "1"},
		{"49", "CLIENT"},
		{"56", "SERVER"},
		{"98", "0"},
		{"108", "30"},
		{"10", "001"},
	})

	decoded, _, err := DecodeFIX(msg)
	if err != nil {
		t.Fatalf("DecodeFIX: %v", err)
	}
	if decoded.MsgType != "Logon" {
		t.Errorf("MsgType: got %s, want Logon", decoded.MsgType)
	}
	if decoded.Fields["HeartBtInt"] != "30" {
		t.Errorf("HeartBtInt: got %s", decoded.Fields["HeartBtInt"])
	}
}

func TestDecodeFIX_Heartbeat(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"},
		{"9", "30"},
		{"35", "0"},
		{"34", "5"},
		{"49", "CLIENT"},
		{"56", "SERVER"},
		{"10", "099"},
	})

	decoded, _, err := DecodeFIX(msg)
	if err != nil {
		t.Fatalf("DecodeFIX: %v", err)
	}
	if decoded.MsgType != "Heartbeat" {
		t.Errorf("MsgType: got %s, want Heartbeat", decoded.MsgType)
	}
}

func TestDecodeFIX_PipeDelimited(t *testing.T) {
	msg := buildFIXMessagePipe([][2]string{
		{"8", "FIX.4.4"},
		{"9", "50"},
		{"35", "D"},
		{"11", "TEST-123"},
		{"55", "GOOG"},
		{"54", "1"},
		{"38", "200"},
		{"44", "2800.00"},
		{"10", "999"},
	})

	decoded, _, err := DecodeFIX(msg)
	if err != nil {
		t.Fatalf("DecodeFIX pipe: %v", err)
	}
	if decoded.MsgType != "NewOrderSingle" {
		t.Errorf("MsgType: got %s, want NewOrderSingle", decoded.MsgType)
	}
	if decoded.Fields["Symbol"] != "GOOG" {
		t.Errorf("Symbol: got %s", decoded.Fields["Symbol"])
	}
}

// ---------------------------------------------------------------------------
// Tests: FIX protocol decoder — edge cases
// ---------------------------------------------------------------------------

func TestDecodeFIX_Empty(t *testing.T) {
	_, _, err := DecodeFIX([]byte{})
	if err == nil {
		t.Fatal("expected error for empty data")
	}
}

func TestDecodeFIX_NoChecksum(t *testing.T) {
	msg := []byte("8=FIX.4.4\x019=10\x0135=D\x01")
	_, _, err := DecodeFIX(msg)
	if err == nil {
		t.Fatal("expected error for missing checksum")
	}
	if !strings.Contains(err.Error(), "fragmented") {
		t.Errorf("error should mention fragmented: %v", err)
	}
}

func TestDecodeFIX_FIX50(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIXT.1.1"},
		{"9", "80"},
		{"35", "D"},
		{"1128", "9"},
		{"34", "1"},
		{"49", "SENDER"},
		{"56", "TARGET"},
		{"55", "AMZN"},
		{"10", "050"},
	})

	decoded, _, err := DecodeFIX(msg)
	if err != nil {
		t.Fatalf("DecodeFIX FIX5.0: %v", err)
	}
	if decoded.Fields["BeginString"] != "FIXT.1.1" {
		t.Errorf("BeginString: got %s", decoded.Fields["BeginString"])
	}
	if decoded.Fields["ApplVerID"] != "9" {
		t.Errorf("ApplVerID: got %s", decoded.Fields["ApplVerID"])
	}
}

func TestDecodeFIX_UnknownMsgType(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"},
		{"9", "30"},
		{"35", "ZZ"},
		{"34", "1"},
		{"49", "A"},
		{"56", "B"},
		{"10", "000"},
	})

	decoded, _, err := DecodeFIX(msg)
	if err != nil {
		t.Fatalf("DecodeFIX: %v", err)
	}
	// Unknown MsgType should be preserved as-is.
	if decoded.MsgType != "ZZ" {
		t.Errorf("MsgType: got %s, want ZZ", decoded.MsgType)
	}
}

// ---------------------------------------------------------------------------
// Tests: FIX TCP Reassembler
// ---------------------------------------------------------------------------

func TestFIXReassembler_SingleComplete(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"},
		{"9", "30"},
		{"35", "0"},
		{"34", "1"},
		{"49", "A"},
		{"56", "B"},
		{"10", "000"},
	})

	r := NewFIXReassembler()
	msgs, err := r.Feed(msg)
	if err != nil {
		t.Fatalf("Feed: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message, got %d", len(msgs))
	}
	if msgs[0].MsgType != "Heartbeat" {
		t.Errorf("MsgType: got %s", msgs[0].MsgType)
	}
}

func TestFIXReassembler_Fragmented(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"},
		{"9", "40"},
		{"35", "D"},
		{"34", "1"},
		{"49", "C"},
		{"56", "S"},
		{"55", "TSLA"},
		{"10", "128"},
	})

	// Split the message into three fragments.
	mid1 := len(msg) / 3
	mid2 := 2 * len(msg) / 3

	r := NewFIXReassembler()

	// First fragment: should produce no messages.
	msgs, err := r.Feed(msg[:mid1])
	if err != nil {
		t.Fatalf("Feed 1: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("expected 0 messages after fragment 1, got %d", len(msgs))
	}

	// Second fragment: still incomplete.
	msgs, err = r.Feed(msg[mid1:mid2])
	if err != nil {
		t.Fatalf("Feed 2: %v", err)
	}
	if len(msgs) != 0 {
		t.Fatalf("expected 0 messages after fragment 2, got %d", len(msgs))
	}

	// Third fragment: now complete.
	msgs, err = r.Feed(msg[mid2:])
	if err != nil {
		t.Fatalf("Feed 3: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("expected 1 message after fragment 3, got %d", len(msgs))
	}
	if msgs[0].Fields["Symbol"] != "TSLA" {
		t.Errorf("Symbol: got %s", msgs[0].Fields["Symbol"])
	}
}

func TestFIXReassembler_MultipleMessages(t *testing.T) {
	msg1 := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"}, {"9", "30"}, {"35", "0"}, {"34", "1"}, {"49", "A"}, {"56", "B"}, {"10", "001"},
	})
	msg2 := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"}, {"9", "30"}, {"35", "1"}, {"34", "2"}, {"49", "A"}, {"56", "B"}, {"112", "test"}, {"10", "002"},
	})

	combined := append(msg1, msg2...)
	r := NewFIXReassembler()
	msgs, err := r.Feed(combined)
	if err != nil {
		t.Fatalf("Feed: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(msgs))
	}
	if msgs[0].MsgType != "Heartbeat" {
		t.Errorf("msg1 type: got %s", msgs[0].MsgType)
	}
	if msgs[1].MsgType != "TestRequest" {
		t.Errorf("msg2 type: got %s", msgs[1].MsgType)
	}
}

// ---------------------------------------------------------------------------
// Helpers: build synthetic ITCH messages
// ---------------------------------------------------------------------------

// buildITCHTimestamp writes a 6-byte ITCH timestamp (nanoseconds from midnight).
func buildITCHTimestamp(nsFromMidnight uint64) []byte {
	b := make([]byte, 6)
	b[0] = byte(nsFromMidnight >> 40)
	b[1] = byte(nsFromMidnight >> 32)
	b[2] = byte(nsFromMidnight >> 24)
	b[3] = byte(nsFromMidnight >> 16)
	b[4] = byte(nsFromMidnight >> 8)
	b[5] = byte(nsFromMidnight)
	return b
}

// buildITCHAddOrder creates a 36-byte ITCH AddOrder message.
func buildITCHAddOrder(orderRef uint64, side byte, shares uint32, stock string, priceRaw uint32, nsTS uint64) []byte {
	msg := make([]byte, 36)
	msg[0] = ITCHAddOrder
	copy(msg[1:7], buildITCHTimestamp(nsTS))
	binary.BigEndian.PutUint64(msg[7:15], orderRef)
	msg[15] = side
	binary.BigEndian.PutUint32(msg[16:20], shares)
	copy(msg[20:28], padRight(stock, 8))
	binary.BigEndian.PutUint32(msg[28:32], priceRaw)
	return msg
}

// buildITCHOrderExecuted creates a 31-byte ITCH OrderExecuted message.
func buildITCHOrderExecuted(orderRef uint64, execShares uint32, matchNum uint64, nsTS uint64) []byte {
	msg := make([]byte, 31)
	msg[0] = ITCHOrderExecuted
	copy(msg[1:7], buildITCHTimestamp(nsTS))
	binary.BigEndian.PutUint64(msg[7:15], orderRef)
	binary.BigEndian.PutUint32(msg[15:19], execShares)
	binary.BigEndian.PutUint64(msg[19:27], matchNum)
	return msg
}

// buildITCHOrderDelete creates a 19-byte ITCH OrderDelete message.
func buildITCHOrderDelete(orderRef uint64, nsTS uint64) []byte {
	msg := make([]byte, 19)
	msg[0] = ITCHOrderDelete
	copy(msg[1:7], buildITCHTimestamp(nsTS))
	binary.BigEndian.PutUint64(msg[7:15], orderRef)
	return msg
}

// buildITCHOrderCancel creates a 23-byte ITCH OrderCancel message.
func buildITCHOrderCancel(orderRef uint64, cancelledShares uint32, nsTS uint64) []byte {
	msg := make([]byte, 23)
	msg[0] = ITCHOrderCancel
	copy(msg[1:7], buildITCHTimestamp(nsTS))
	binary.BigEndian.PutUint64(msg[7:15], orderRef)
	binary.BigEndian.PutUint32(msg[15:19], cancelledShares)
	return msg
}

// buildITCHOrderReplace creates a 35-byte ITCH OrderReplace message.
func buildITCHOrderReplace(origRef, newRef uint64, shares uint32, priceRaw uint32, nsTS uint64) []byte {
	msg := make([]byte, 35)
	msg[0] = ITCHOrderReplace
	copy(msg[1:7], buildITCHTimestamp(nsTS))
	binary.BigEndian.PutUint64(msg[7:15], origRef)
	binary.BigEndian.PutUint64(msg[15:23], newRef)
	binary.BigEndian.PutUint32(msg[23:27], shares)
	binary.BigEndian.PutUint32(msg[27:31], priceRaw)
	return msg
}

func padRight(s string, n int) []byte {
	b := make([]byte, n)
	copy(b, s)
	for i := len(s); i < n; i++ {
		b[i] = ' '
	}
	return b
}

// ---------------------------------------------------------------------------
// Tests: ITCH protocol decoder — basic
// ---------------------------------------------------------------------------

func TestDecodeITCH_AddOrder(t *testing.T) {
	// Price = $150.2500 -> 1502500
	msg := buildITCHAddOrder(12345, 'B', 100, "AAPL", 1502500, 34_200_000_000_000) // 9:30:00 AM

	decoded, consumed, err := DecodeITCH(msg)
	if err != nil {
		t.Fatalf("DecodeITCH: %v", err)
	}
	if consumed != 36 {
		t.Errorf("consumed: got %d, want 36", consumed)
	}
	if decoded.Protocol != ProtocolITCH {
		t.Errorf("Protocol: got %s", decoded.Protocol)
	}
	if decoded.MsgType != "AddOrder" {
		t.Errorf("MsgType: got %s, want AddOrder", decoded.MsgType)
	}

	tests := []struct {
		field string
		want  string
	}{
		{"OrderRefNum", "12345"},
		{"Side", "B"},
		{"Shares", "100"},
		{"Stock", "AAPL"},
		{"Price", "150.2500"},
	}

	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			got := decoded.Fields[tt.field]
			if got != tt.want {
				t.Errorf("%s: got %q, want %q", tt.field, got, tt.want)
			}
		})
	}
}

func TestDecodeITCH_OrderExecuted(t *testing.T) {
	msg := buildITCHOrderExecuted(12345, 50, 99999, 34_200_500_000_000)

	decoded, consumed, err := DecodeITCH(msg)
	if err != nil {
		t.Fatalf("DecodeITCH: %v", err)
	}
	if consumed != 31 {
		t.Errorf("consumed: got %d, want 31", consumed)
	}
	if decoded.MsgType != "OrderExecuted" {
		t.Errorf("MsgType: got %s", decoded.MsgType)
	}
	if decoded.Fields["ExecutedShares"] != "50" {
		t.Errorf("ExecutedShares: got %s", decoded.Fields["ExecutedShares"])
	}
	if decoded.Fields["MatchNumber"] != "99999" {
		t.Errorf("MatchNumber: got %s", decoded.Fields["MatchNumber"])
	}
}

func TestDecodeITCH_OrderDelete(t *testing.T) {
	msg := buildITCHOrderDelete(67890, 34_201_000_000_000)

	decoded, _, err := DecodeITCH(msg)
	if err != nil {
		t.Fatalf("DecodeITCH: %v", err)
	}
	if decoded.MsgType != "OrderDelete" {
		t.Errorf("MsgType: got %s", decoded.MsgType)
	}
	if decoded.Fields["OrderRefNum"] != "67890" {
		t.Errorf("OrderRefNum: got %s", decoded.Fields["OrderRefNum"])
	}
}

func TestDecodeITCH_OrderReplace(t *testing.T) {
	msg := buildITCHOrderReplace(100, 200, 300, 1510000, 34_202_000_000_000) // $151.0000

	decoded, _, err := DecodeITCH(msg)
	if err != nil {
		t.Fatalf("DecodeITCH: %v", err)
	}
	if decoded.MsgType != "OrderReplace" {
		t.Errorf("MsgType: got %s", decoded.MsgType)
	}
	if decoded.Fields["OrigOrderRefNum"] != "100" {
		t.Errorf("OrigOrderRefNum: got %s", decoded.Fields["OrigOrderRefNum"])
	}
	if decoded.Fields["NewOrderRefNum"] != "200" {
		t.Errorf("NewOrderRefNum: got %s", decoded.Fields["NewOrderRefNum"])
	}
	if decoded.Fields["Price"] != "151.0000" {
		t.Errorf("Price: got %s", decoded.Fields["Price"])
	}
}

// ---------------------------------------------------------------------------
// Tests: ITCH protocol decoder — edge cases
// ---------------------------------------------------------------------------

func TestDecodeITCH_Empty(t *testing.T) {
	_, _, err := DecodeITCH([]byte{})
	if err == nil {
		t.Fatal("expected error for empty data")
	}
}

func TestDecodeITCH_UnknownType(t *testing.T) {
	_, _, err := DecodeITCH([]byte{0xFF})
	if err == nil {
		t.Fatal("expected error for unknown type")
	}
}

func TestDecodeITCH_TruncatedAddOrder(t *testing.T) {
	msg := buildITCHAddOrder(1, 'B', 1, "X", 10000, 0)
	_, _, err := DecodeITCH(msg[:20]) // Truncate
	if err == nil {
		t.Fatal("expected error for truncated AddOrder")
	}
}

func TestDecodeITCH_SystemEvent(t *testing.T) {
	msg := make([]byte, 12)
	msg[0] = ITCHSystemEvent
	copy(msg[1:7], buildITCHTimestamp(0))
	msg[7] = 'O' // Start of Market Hours

	decoded, _, err := DecodeITCH(msg)
	if err != nil {
		t.Fatalf("DecodeITCH: %v", err)
	}
	if decoded.MsgType != "SystemEvent" {
		t.Errorf("MsgType: got %s", decoded.MsgType)
	}
	if decoded.Fields["EventCode"] != "O" {
		t.Errorf("EventCode: got %s", decoded.Fields["EventCode"])
	}
}

// ---------------------------------------------------------------------------
// Tests: ITCH stream decoder
// ---------------------------------------------------------------------------

func TestDecodeITCHStream_MultipleMessages(t *testing.T) {
	var stream []byte
	stream = append(stream, buildITCHAddOrder(1, 'B', 100, "AAPL", 1500000, 1000)...)
	stream = append(stream, buildITCHOrderExecuted(1, 100, 1, 2000)...)
	stream = append(stream, buildITCHOrderDelete(2, 3000)...)

	msgs, err := DecodeITCHStream(stream)
	if err != nil {
		t.Fatalf("DecodeITCHStream: %v", err)
	}
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(msgs))
	}
	if msgs[0].MsgType != "AddOrder" {
		t.Errorf("msg0: got %s", msgs[0].MsgType)
	}
	if msgs[1].MsgType != "OrderExecuted" {
		t.Errorf("msg1: got %s", msgs[1].MsgType)
	}
	if msgs[2].MsgType != "OrderDelete" {
		t.Errorf("msg2: got %s", msgs[2].MsgType)
	}
}

// ---------------------------------------------------------------------------
// Helpers: build synthetic OUCH messages
// ---------------------------------------------------------------------------

// buildOUCHEnterOrder creates a 49-byte OUCH EnterOrder.
func buildOUCHEnterOrder(token string, side byte, shares uint32, symbol string, priceRaw uint32, tif uint32) []byte {
	msg := make([]byte, 49)
	msg[0] = OUCHEnterOrder
	copy(msg[1:15], padRight(token, 14))
	msg[15] = side
	binary.BigEndian.PutUint32(msg[16:20], shares)
	copy(msg[20:28], padRight(symbol, 8))
	binary.BigEndian.PutUint32(msg[28:32], priceRaw)
	binary.BigEndian.PutUint32(msg[32:36], tif)
	msg[36] = 'Y' // display
	return msg
}

// buildOUCHOrderAccepted creates a 66-byte OUCH OrderAccepted.
func buildOUCHOrderAccepted(ts uint64, token string, side byte, shares uint32, symbol string, priceRaw uint32, orderRef uint64) []byte {
	msg := make([]byte, 66)
	msg[0] = OUCHOrderAccepted
	binary.BigEndian.PutUint64(msg[1:9], ts)
	copy(msg[9:23], padRight(token, 14))
	msg[23] = side
	binary.BigEndian.PutUint32(msg[24:28], shares)
	copy(msg[28:36], padRight(symbol, 8))
	binary.BigEndian.PutUint32(msg[36:40], priceRaw)
	binary.BigEndian.PutUint64(msg[40:48], orderRef)
	msg[48] = 'L' // Live
	return msg
}

// buildOUCHOrderExecuted creates a 40-byte OUCH OrderExecuted.
func buildOUCHOrderExecuted(ts uint64, token string, shares uint32, priceRaw uint32, matchNum uint64) []byte {
	msg := make([]byte, 40)
	msg[0] = 'E' // OrderExecuted
	binary.BigEndian.PutUint64(msg[1:9], ts)
	copy(msg[9:23], padRight(token, 14))
	binary.BigEndian.PutUint32(msg[23:27], shares)
	binary.BigEndian.PutUint32(msg[27:31], priceRaw)
	binary.BigEndian.PutUint64(msg[31:39], matchNum)
	return msg
}

// ---------------------------------------------------------------------------
// Tests: OUCH protocol decoder — basic
// ---------------------------------------------------------------------------

func TestDecodeOUCH_EnterOrder(t *testing.T) {
	msg := buildOUCHEnterOrder("TOKEN001", 'B', 500, "MSFT", 3105000, 0) // $310.5000

	decoded, consumed, err := DecodeOUCH(msg)
	if err != nil {
		t.Fatalf("DecodeOUCH: %v", err)
	}
	if consumed != 49 {
		t.Errorf("consumed: got %d, want 49", consumed)
	}
	if decoded.Protocol != ProtocolOUCH {
		t.Errorf("Protocol: got %s", decoded.Protocol)
	}
	if decoded.MsgType != "EnterOrder" {
		t.Errorf("MsgType: got %s, want EnterOrder", decoded.MsgType)
	}

	tests := []struct {
		field string
		want  string
	}{
		{"OrderToken", "TOKEN001"},
		{"Side", "B"},
		{"Shares", "500"},
		{"Symbol", "MSFT"},
		{"Price", "310.5000"},
	}

	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			got := decoded.Fields[tt.field]
			if got != tt.want {
				t.Errorf("%s: got %q, want %q", tt.field, got, tt.want)
			}
		})
	}
}

func TestDecodeOUCH_OrderAccepted(t *testing.T) {
	msg := buildOUCHOrderAccepted(34_200_000_000_000, "TOKEN001", 'B', 500, "MSFT", 3105000, 42)

	decoded, consumed, err := DecodeOUCH(msg)
	if err != nil {
		t.Fatalf("DecodeOUCH: %v", err)
	}
	if consumed != 66 {
		t.Errorf("consumed: got %d, want 66", consumed)
	}
	if decoded.MsgType != "OrderAccepted" {
		t.Errorf("MsgType: got %s", decoded.MsgType)
	}
	if decoded.Fields["OrderRefNum"] != "42" {
		t.Errorf("OrderRefNum: got %s", decoded.Fields["OrderRefNum"])
	}
	if decoded.Fields["OrderState"] != "L" {
		t.Errorf("OrderState: got %s", decoded.Fields["OrderState"])
	}
}

func TestDecodeOUCH_OrderExecuted(t *testing.T) {
	msg := buildOUCHOrderExecuted(34_200_500_000_000, "TOKEN001", 500, 3106000, 99)

	decoded, _, err := DecodeOUCH(msg)
	if err != nil {
		t.Fatalf("DecodeOUCH: %v", err)
	}
	if decoded.MsgType != "OrderExecuted" {
		t.Errorf("MsgType: got %s", decoded.MsgType)
	}
	if decoded.Fields["ExecutedShares"] != "500" {
		t.Errorf("ExecutedShares: got %s", decoded.Fields["ExecutedShares"])
	}
	if decoded.Fields["ExecutionPrice"] != "310.6000" {
		t.Errorf("ExecutionPrice: got %s", decoded.Fields["ExecutionPrice"])
	}
}

// ---------------------------------------------------------------------------
// Tests: OUCH protocol decoder — edge cases
// ---------------------------------------------------------------------------

func TestDecodeOUCH_Empty(t *testing.T) {
	_, _, err := DecodeOUCH([]byte{})
	if err == nil {
		t.Fatal("expected error for empty data")
	}
}

func TestDecodeOUCH_UnknownType(t *testing.T) {
	_, _, err := DecodeOUCH([]byte{0xFF})
	if err == nil {
		t.Fatal("expected error for unknown type")
	}
}

func TestDecodeOUCH_TruncatedEnterOrder(t *testing.T) {
	msg := buildOUCHEnterOrder("T1", 'B', 1, "X", 10000, 0)
	_, _, err := DecodeOUCH(msg[:20])
	if err == nil {
		t.Fatal("expected error for truncated EnterOrder")
	}
}

func TestDecodeOUCH_CancelOrder(t *testing.T) {
	msg := make([]byte, 15)
	msg[0] = 'X'
	copy(msg[1:15], padRight("TOKEN001", 14))

	decoded, consumed, err := DecodeOUCH(msg)
	if err != nil {
		t.Fatalf("DecodeOUCH: %v", err)
	}
	if consumed != 15 {
		t.Errorf("consumed: got %d, want 15", consumed)
	}
	if decoded.MsgType != "CancelOrder" {
		t.Errorf("MsgType: got %s", decoded.MsgType)
	}
	if decoded.Fields["OrderToken"] != "TOKEN001" {
		t.Errorf("OrderToken: got %s", decoded.Fields["OrderToken"])
	}
}

// ---------------------------------------------------------------------------
// Tests: DetectAndDecode auto-detection
// ---------------------------------------------------------------------------

func TestDetectAndDecode_FIX(t *testing.T) {
	msg := buildFIXMessage([][2]string{
		{"8", "FIX.4.4"}, {"9", "30"}, {"35", "0"}, {"34", "1"},
		{"49", "A"}, {"56", "B"}, {"10", "000"},
	})

	decoded, _, err := DetectAndDecode(msg)
	if err != nil {
		t.Fatalf("DetectAndDecode: %v", err)
	}
	if decoded.Protocol != ProtocolFIX {
		t.Errorf("Protocol: got %s, want FIX", decoded.Protocol)
	}
}

func TestDetectAndDecode_ITCH(t *testing.T) {
	msg := buildITCHAddOrder(1, 'B', 100, "AAPL", 1500000, 1000)

	decoded, _, err := DetectAndDecode(msg)
	if err != nil {
		t.Fatalf("DetectAndDecode: %v", err)
	}
	if decoded.Protocol != ProtocolITCH {
		t.Errorf("Protocol: got %s, want ITCH", decoded.Protocol)
	}
}

func TestDetectAndDecode_OUCH(t *testing.T) {
	msg := buildOUCHEnterOrder("T1", 'B', 100, "GOOG", 1000000, 0)

	decoded, _, err := DetectAndDecode(msg)
	if err != nil {
		t.Fatalf("DetectAndDecode: %v", err)
	}
	if decoded.Protocol != ProtocolOUCH {
		t.Errorf("Protocol: got %s, want OUCH", decoded.Protocol)
	}
}

func TestDetectAndDecode_Unknown(t *testing.T) {
	_, _, err := DetectAndDecode([]byte{0xFF, 0xFE, 0xFD})
	if err == nil {
		t.Fatal("expected error for unknown protocol")
	}
}

func TestDetectAndDecode_Empty(t *testing.T) {
	_, _, err := DetectAndDecode([]byte{})
	if err == nil {
		t.Fatal("expected error for empty data")
	}
}
