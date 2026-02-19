package network

import (
	"math"
	"testing"
)

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — basic add/query
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_AddAndSnapshot(t *testing.T) {
	obb := NewOrderBookBuilder()

	// Add bids.
	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)
	obb.AddOrder(2, 'B', 200, "AAPL", 149.99)
	obb.AddOrder(3, 'B', 50, "AAPL", 150.00)  // same level as order 1

	// Add asks.
	obb.AddOrder(4, 'S', 300, "AAPL", 150.05)
	obb.AddOrder(5, 'S', 100, "AAPL", 150.10)

	snap, err := obb.Snapshot("AAPL")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	// Check bids: 2 levels.
	if len(snap.Bids) != 2 {
		t.Fatalf("Bids levels: got %d, want 2", len(snap.Bids))
	}
	// Best bid should be $150.00 with quantity 150 (100 + 50).
	if snap.Bids[0].Price != 150.00 {
		t.Errorf("Best bid price: got %f, want 150.00", snap.Bids[0].Price)
	}
	if snap.Bids[0].Quantity != 150 {
		t.Errorf("Best bid qty: got %d, want 150", snap.Bids[0].Quantity)
	}
	if snap.Bids[0].Orders != 2 {
		t.Errorf("Best bid orders: got %d, want 2", snap.Bids[0].Orders)
	}

	// Check asks: 2 levels.
	if len(snap.Asks) != 2 {
		t.Fatalf("Ask levels: got %d, want 2", len(snap.Asks))
	}
	// Best ask should be $150.05.
	if snap.Asks[0].Price != 150.05 {
		t.Errorf("Best ask price: got %f, want 150.05", snap.Asks[0].Price)
	}

	// BBO.
	if snap.BBO.BidPrice != 150.00 {
		t.Errorf("BBO bid: got %f, want 150.00", snap.BBO.BidPrice)
	}
	if snap.BBO.AskPrice != 150.05 {
		t.Errorf("BBO ask: got %f, want 150.05", snap.BBO.AskPrice)
	}
	if math.Abs(snap.BBO.Spread-0.05) > 0.001 {
		t.Errorf("BBO spread: got %f, want 0.05", snap.BBO.Spread)
	}

	// Total quantities.
	if snap.TotalBidQty != 350 { // 100 + 200 + 50
		t.Errorf("TotalBidQty: got %d, want 350", snap.TotalBidQty)
	}
	if snap.TotalAskQty != 400 { // 300 + 100
		t.Errorf("TotalAskQty: got %d, want 400", snap.TotalAskQty)
	}

	// Order count.
	if snap.OrderCount != 5 {
		t.Errorf("OrderCount: got %d, want 5", snap.OrderCount)
	}
}

func TestOrderBookBuilder_EmptyBook(t *testing.T) {
	obb := NewOrderBookBuilder()
	snap, err := obb.Snapshot("UNKNOWN")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(snap.Bids) != 0 || len(snap.Asks) != 0 {
		t.Error("expected empty book")
	}
	if snap.BBO.Spread != 0 {
		t.Errorf("empty BBO spread: got %f", snap.BBO.Spread)
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — delete
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_Delete(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)
	obb.AddOrder(2, 'B', 200, "AAPL", 150.00)

	err := obb.DeleteOrder(1)
	if err != nil {
		t.Fatalf("DeleteOrder: %v", err)
	}

	snap, _ := obb.Snapshot("AAPL")
	if len(snap.Bids) != 1 {
		t.Fatalf("Bids: got %d, want 1", len(snap.Bids))
	}
	if snap.Bids[0].Quantity != 200 {
		t.Errorf("Remaining qty: got %d, want 200", snap.Bids[0].Quantity)
	}
}

func TestOrderBookBuilder_DeleteNotFound(t *testing.T) {
	obb := NewOrderBookBuilder()
	err := obb.DeleteOrder(999)
	if err == nil {
		t.Fatal("expected error for unknown order")
	}
}

func TestOrderBookBuilder_DeleteRemovesLevel(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)

	obb.DeleteOrder(1)

	snap, _ := obb.Snapshot("AAPL")
	if len(snap.Bids) != 0 {
		t.Fatalf("Bids: got %d, want 0 (level should be removed)", len(snap.Bids))
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — cancel (partial)
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_Cancel(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)

	// Cancel 30 shares.
	err := obb.CancelOrder(1, 30)
	if err != nil {
		t.Fatalf("CancelOrder: %v", err)
	}

	snap, _ := obb.Snapshot("AAPL")
	if snap.BBO.BidSize != 70 {
		t.Errorf("BidSize after cancel: got %d, want 70", snap.BBO.BidSize)
	}
}

func TestOrderBookBuilder_CancelFull(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)

	// Cancel all shares.
	obb.CancelOrder(1, 100)

	snap, _ := obb.Snapshot("AAPL")
	if len(snap.Bids) != 0 {
		t.Errorf("Bids after full cancel: got %d, want 0", len(snap.Bids))
	}
	if obb.OrderCount() != 0 {
		t.Errorf("OrderCount: got %d, want 0", obb.OrderCount())
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — execute
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_Execute(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'S', 500, "MSFT", 310.50)

	// Partial execution.
	err := obb.ExecuteOrder(1, 200)
	if err != nil {
		t.Fatalf("ExecuteOrder: %v", err)
	}

	snap, _ := obb.Snapshot("MSFT")
	if snap.BBO.AskSize != 300 {
		t.Errorf("AskSize after exec: got %d, want 300", snap.BBO.AskSize)
	}
}

func TestOrderBookBuilder_ExecuteFull(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'S', 500, "MSFT", 310.50)

	// Full execution.
	obb.ExecuteOrder(1, 500)

	snap, _ := obb.Snapshot("MSFT")
	if len(snap.Asks) != 0 {
		t.Errorf("Asks after full exec: got %d, want 0", len(snap.Asks))
	}
}

func TestOrderBookBuilder_ExecuteNotFound(t *testing.T) {
	obb := NewOrderBookBuilder()
	err := obb.ExecuteOrder(999, 100)
	if err == nil {
		t.Fatal("expected error for unknown order")
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — replace
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_Replace(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)

	// Replace: new order at different price and quantity.
	err := obb.ReplaceOrder(1, 2, 200, 150.50)
	if err != nil {
		t.Fatalf("ReplaceOrder: %v", err)
	}

	snap, _ := obb.Snapshot("AAPL")
	if len(snap.Bids) != 1 {
		t.Fatalf("Bids: got %d, want 1", len(snap.Bids))
	}
	if snap.Bids[0].Price != 150.50 {
		t.Errorf("New price: got %f, want 150.50", snap.Bids[0].Price)
	}
	if snap.Bids[0].Quantity != 200 {
		t.Errorf("New qty: got %d, want 200", snap.Bids[0].Quantity)
	}
}

func TestOrderBookBuilder_ReplaceNotFound(t *testing.T) {
	obb := NewOrderBookBuilder()
	err := obb.ReplaceOrder(999, 1000, 100, 150.00)
	if err == nil {
		t.Fatal("expected error for unknown order")
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — multiple symbols
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_MultipleSymbols(t *testing.T) {
	obb := NewOrderBookBuilder()

	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)
	obb.AddOrder(2, 'S', 200, "AAPL", 150.05)
	obb.AddOrder(3, 'B', 300, "MSFT", 310.00)
	obb.AddOrder(4, 'S', 400, "MSFT", 310.50)
	obb.AddOrder(5, 'B', 500, "GOOG", 2800.00)

	symbols := obb.Symbols()
	if len(symbols) != 3 {
		t.Fatalf("Symbols: got %d, want 3", len(symbols))
	}

	aaplSnap, _ := obb.Snapshot("AAPL")
	if aaplSnap.OrderCount != 2 {
		t.Errorf("AAPL orders: got %d, want 2", aaplSnap.OrderCount)
	}

	msftSnap, _ := obb.Snapshot("MSFT")
	if msftSnap.OrderCount != 2 {
		t.Errorf("MSFT orders: got %d, want 2", msftSnap.OrderCount)
	}

	googSnap, _ := obb.Snapshot("GOOG")
	if googSnap.OrderCount != 1 {
		t.Errorf("GOOG orders: got %d, want 1", googSnap.OrderCount)
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — BBO spread calculation
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_SpreadBPS(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)
	obb.AddOrder(2, 'S', 100, "AAPL", 150.10)

	bbo, _ := obb.GetBBO("AAPL")
	// Spread = $0.10, mid = $150.05, BPS = (0.10/150.05)*10000 = ~6.66
	if math.Abs(bbo.SpreadBPS-6.665) > 0.1 {
		t.Errorf("SpreadBPS: got %f, want ~6.665", bbo.SpreadBPS)
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — ProcessITCHMessage integration
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_ProcessITCHMessage(t *testing.T) {
	obb := NewOrderBookBuilder()

	// Build ITCH messages via the protocol decoder.
	addMsg := buildITCHAddOrder(100, 'B', 500, "AAPL", 1500000, 1000) // $150.0000
	decoded, _, err := DecodeITCH(addMsg)
	if err != nil {
		t.Fatalf("DecodeITCH: %v", err)
	}

	err = obb.ProcessITCHMessage(decoded)
	if err != nil {
		t.Fatalf("ProcessITCHMessage: %v", err)
	}

	snap, _ := obb.Snapshot("AAPL")
	if snap.BBO.BidPrice != 150.0 {
		t.Errorf("BidPrice: got %f, want 150.0", snap.BBO.BidPrice)
	}
	if snap.BBO.BidSize != 500 {
		t.Errorf("BidSize: got %d, want 500", snap.BBO.BidSize)
	}

	// Execute 200 shares.
	execMsg := buildITCHOrderExecuted(100, 200, 1, 2000)
	execDecoded, _, _ := DecodeITCH(execMsg)
	obb.ProcessITCHMessage(execDecoded)

	snap, _ = obb.Snapshot("AAPL")
	if snap.BBO.BidSize != 300 {
		t.Errorf("BidSize after exec: got %d, want 300", snap.BBO.BidSize)
	}

	// Delete remaining.
	delMsg := buildITCHOrderDelete(100, 3000)
	delDecoded, _, _ := DecodeITCH(delMsg)
	obb.ProcessITCHMessage(delDecoded)

	snap, _ = obb.Snapshot("AAPL")
	if len(snap.Bids) != 0 {
		t.Errorf("Bids after delete: got %d, want 0", len(snap.Bids))
	}
}

func TestOrderBookBuilder_ProcessITCHReplace(t *testing.T) {
	obb := NewOrderBookBuilder()

	// Add an order.
	addMsg := buildITCHAddOrder(100, 'S', 1000, "MSFT", 3100000, 1000) // $310.0000
	decoded, _, _ := DecodeITCH(addMsg)
	obb.ProcessITCHMessage(decoded)

	// Replace it.
	replMsg := buildITCHOrderReplace(100, 200, 500, 3105000, 2000) // $310.5000
	replDecoded, _, _ := DecodeITCH(replMsg)
	obb.ProcessITCHMessage(replDecoded)

	snap, _ := obb.Snapshot("MSFT")
	if len(snap.Asks) != 1 {
		t.Fatalf("Asks: got %d, want 1", len(snap.Asks))
	}
	if snap.Asks[0].Price != 310.5 {
		t.Errorf("Ask price: got %f, want 310.5", snap.Asks[0].Price)
	}
	if snap.Asks[0].Quantity != 500 {
		t.Errorf("Ask qty: got %d, want 500", snap.Asks[0].Quantity)
	}
}

func TestOrderBookBuilder_ProcessITCHCancel(t *testing.T) {
	obb := NewOrderBookBuilder()

	addMsg := buildITCHAddOrder(100, 'B', 1000, "GOOG", 28000000, 1000) // $2800.0000
	decoded, _, _ := DecodeITCH(addMsg)
	obb.ProcessITCHMessage(decoded)

	// Partial cancel of 300 shares.
	cancelMsg := buildITCHOrderCancel(100, 300, 2000)
	cancelDecoded, _, _ := DecodeITCH(cancelMsg)
	obb.ProcessITCHMessage(cancelDecoded)

	snap, _ := obb.Snapshot("GOOG")
	if snap.BBO.BidSize != 700 {
		t.Errorf("BidSize after cancel: got %d, want 700", snap.BBO.BidSize)
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — stats
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_Stats(t *testing.T) {
	obb := NewOrderBookBuilder()

	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)
	obb.AddOrder(2, 'S', 200, "AAPL", 150.05)
	obb.ExecuteOrder(1, 50)
	obb.CancelOrder(2, 100)
	obb.DeleteOrder(1)

	stats := obb.Stats()
	if stats.AddCount != 2 {
		t.Errorf("AddCount: got %d, want 2", stats.AddCount)
	}
	if stats.ExecuteCount != 1 {
		t.Errorf("ExecuteCount: got %d, want 1", stats.ExecuteCount)
	}
	if stats.CancelCount != 1 {
		t.Errorf("CancelCount: got %d, want 1", stats.CancelCount)
	}
	if stats.DeleteCount != 1 {
		t.Errorf("DeleteCount: got %d, want 1", stats.DeleteCount)
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — duplicate add ignored
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_DuplicateAdd(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'B', 100, "AAPL", 150.00)
	obb.AddOrder(1, 'B', 200, "AAPL", 150.00) // duplicate, should be ignored

	snap, _ := obb.Snapshot("AAPL")
	if snap.BBO.BidSize != 100 {
		t.Errorf("BidSize: got %d, want 100 (duplicate should be ignored)", snap.BBO.BidSize)
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — bid/ask ordering
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_BidOrdering(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'B', 100, "X", 10.00)
	obb.AddOrder(2, 'B', 100, "X", 12.00)
	obb.AddOrder(3, 'B', 100, "X", 11.00)

	snap, _ := obb.Snapshot("X")
	// Bids should be sorted descending.
	if snap.Bids[0].Price != 12.00 {
		t.Errorf("Best bid: got %f, want 12.00", snap.Bids[0].Price)
	}
	if snap.Bids[1].Price != 11.00 {
		t.Errorf("Second bid: got %f, want 11.00", snap.Bids[1].Price)
	}
	if snap.Bids[2].Price != 10.00 {
		t.Errorf("Third bid: got %f, want 10.00", snap.Bids[2].Price)
	}
}

func TestOrderBookBuilder_AskOrdering(t *testing.T) {
	obb := NewOrderBookBuilder()
	obb.AddOrder(1, 'S', 100, "X", 12.00)
	obb.AddOrder(2, 'S', 100, "X", 10.00)
	obb.AddOrder(3, 'S', 100, "X", 11.00)

	snap, _ := obb.Snapshot("X")
	// Asks should be sorted ascending.
	if snap.Asks[0].Price != 10.00 {
		t.Errorf("Best ask: got %f, want 10.00", snap.Asks[0].Price)
	}
	if snap.Asks[1].Price != 11.00 {
		t.Errorf("Second ask: got %f, want 11.00", snap.Asks[1].Price)
	}
	if snap.Asks[2].Price != 12.00 {
		t.Errorf("Third ask: got %f, want 12.00", snap.Asks[2].Price)
	}
}

// ---------------------------------------------------------------------------
// Tests: OrderBookBuilder — non-ITCH messages ignored
// ---------------------------------------------------------------------------

func TestOrderBookBuilder_IgnoresNonITCH(t *testing.T) {
	obb := NewOrderBookBuilder()
	err := obb.ProcessITCHMessage(DecodedMessage{
		Protocol: ProtocolFIX,
		MsgType:  "NewOrderSingle",
	})
	if err != nil {
		t.Fatalf("expected nil error for non-ITCH, got %v", err)
	}
	if obb.OrderCount() != 0 {
		t.Errorf("OrderCount: got %d, want 0", obb.OrderCount())
	}
}
