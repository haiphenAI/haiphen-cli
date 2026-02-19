package network

import (
	"fmt"
	"sort"
	"sync"
)

// ---------------------------------------------------------------------------
// PriceLevel: a single level in the order book
// ---------------------------------------------------------------------------

// PriceLevel represents a single price level in an L2 order book.
type PriceLevel struct {
	Price    float64 `json:"price"`
	Quantity uint64  `json:"quantity"`
	Orders   int     `json:"orders"` // number of orders at this level
}

// ---------------------------------------------------------------------------
// Order: an individual tracked order (L3 detail)
// ---------------------------------------------------------------------------

// Order represents a single tracked order in the book.
type Order struct {
	OrderRef uint64
	Side     byte    // 'B' or 'S'
	Price    float64 // price in dollars
	Shares   uint64  // remaining shares
	Symbol   string
}

// ---------------------------------------------------------------------------
// BBO: best bid and offer
// ---------------------------------------------------------------------------

// BBO represents the best bid and offer for a symbol.
type BBO struct {
	BidPrice  float64 `json:"bid_price"`
	BidSize   uint64  `json:"bid_size"`
	AskPrice  float64 `json:"ask_price"`
	AskSize   uint64  `json:"ask_size"`
	Spread    float64 `json:"spread"`
	SpreadBPS float64 `json:"spread_bps"` // spread in basis points
}

// ---------------------------------------------------------------------------
// BookSnapshot: a point-in-time view of the order book
// ---------------------------------------------------------------------------

// BookSnapshot is a point-in-time view of an L2 order book for a symbol.
type BookSnapshot struct {
	Symbol     string       `json:"symbol"`
	Bids       []PriceLevel `json:"bids"`  // sorted descending by price (best bid first)
	Asks       []PriceLevel `json:"asks"`  // sorted ascending by price (best ask first)
	BBO        BBO          `json:"bbo"`
	TotalBidQty uint64      `json:"total_bid_qty"`
	TotalAskQty uint64      `json:"total_ask_qty"`
	OrderCount  int         `json:"order_count"`
}

// ---------------------------------------------------------------------------
// OrderBookBuilder: reconstructs L2/L3 books from ITCH/OUCH messages
// ---------------------------------------------------------------------------

// OrderBookBuilder reconstructs order books from ITCH/OUCH feed messages.
// It maintains per-symbol books with price-level aggregation.
type OrderBookBuilder struct {
	mu     sync.RWMutex
	orders map[uint64]*Order          // orderRef -> Order
	books  map[string]*symbolBook     // symbol -> book
	stats  OrderBookStats
}

// OrderBookStats tracks processing statistics.
type OrderBookStats struct {
	AddCount     int `json:"add_count"`
	DeleteCount  int `json:"delete_count"`
	CancelCount  int `json:"cancel_count"`
	ReplaceCount int `json:"replace_count"`
	ExecuteCount int `json:"execute_count"`
	ErrorCount   int `json:"error_count"`
}

// symbolBook is the internal book for a single symbol.
type symbolBook struct {
	bidLevels map[float64]*priceLevel // price -> level
	askLevels map[float64]*priceLevel
}

type priceLevel struct {
	quantity uint64
	orders   int
}

// NewOrderBookBuilder creates a new order book builder.
func NewOrderBookBuilder() *OrderBookBuilder {
	return &OrderBookBuilder{
		orders: make(map[uint64]*Order),
		books:  make(map[string]*symbolBook),
	}
}

func (obb *OrderBookBuilder) getOrCreateBook(symbol string) *symbolBook {
	book, ok := obb.books[symbol]
	if !ok {
		book = &symbolBook{
			bidLevels: make(map[float64]*priceLevel),
			askLevels: make(map[float64]*priceLevel),
		}
		obb.books[symbol] = book
	}
	return book
}

// ---------------------------------------------------------------------------
// Core operations
// ---------------------------------------------------------------------------

// AddOrder adds a new order to the book.
func (obb *OrderBookBuilder) AddOrder(orderRef uint64, side byte, shares uint64, symbol string, price float64) {
	obb.mu.Lock()
	defer obb.mu.Unlock()

	// If order already exists, ignore (duplicate).
	if _, exists := obb.orders[orderRef]; exists {
		return
	}

	order := &Order{
		OrderRef: orderRef,
		Side:     side,
		Price:    price,
		Shares:   shares,
		Symbol:   symbol,
	}
	obb.orders[orderRef] = order
	obb.stats.AddCount++

	book := obb.getOrCreateBook(symbol)
	levels := book.bidLevels
	if side == 'S' {
		levels = book.askLevels
	}

	lvl, ok := levels[price]
	if !ok {
		lvl = &priceLevel{}
		levels[price] = lvl
	}
	lvl.quantity += shares
	lvl.orders++
}

// DeleteOrder removes an order from the book entirely.
func (obb *OrderBookBuilder) DeleteOrder(orderRef uint64) error {
	obb.mu.Lock()
	defer obb.mu.Unlock()

	order, ok := obb.orders[orderRef]
	if !ok {
		obb.stats.ErrorCount++
		return fmt.Errorf("order %d not found", orderRef)
	}

	obb.removeFromBook(order)
	delete(obb.orders, orderRef)
	obb.stats.DeleteCount++
	return nil
}

// CancelOrder reduces the quantity of an order (partial cancel).
func (obb *OrderBookBuilder) CancelOrder(orderRef uint64, cancelledShares uint64) error {
	obb.mu.Lock()
	defer obb.mu.Unlock()

	order, ok := obb.orders[orderRef]
	if !ok {
		obb.stats.ErrorCount++
		return fmt.Errorf("order %d not found", orderRef)
	}

	book := obb.getOrCreateBook(order.Symbol)
	levels := book.bidLevels
	if order.Side == 'S' {
		levels = book.askLevels
	}

	if lvl, ok := levels[order.Price]; ok {
		if cancelledShares > lvl.quantity {
			cancelledShares = lvl.quantity
		}
		lvl.quantity -= cancelledShares
	}

	if cancelledShares >= order.Shares {
		// Fully cancelled — remove order.
		order.Shares = 0
		obb.removeOrderFromLevel(order)
		delete(obb.orders, orderRef)
	} else {
		order.Shares -= cancelledShares
	}

	obb.stats.CancelCount++
	return nil
}

// ExecuteOrder processes an execution (fill) against an order.
func (obb *OrderBookBuilder) ExecuteOrder(orderRef uint64, executedShares uint64) error {
	obb.mu.Lock()
	defer obb.mu.Unlock()

	order, ok := obb.orders[orderRef]
	if !ok {
		obb.stats.ErrorCount++
		return fmt.Errorf("order %d not found", orderRef)
	}

	book := obb.getOrCreateBook(order.Symbol)
	levels := book.bidLevels
	if order.Side == 'S' {
		levels = book.askLevels
	}

	if lvl, ok := levels[order.Price]; ok {
		if executedShares > lvl.quantity {
			executedShares = lvl.quantity
		}
		lvl.quantity -= executedShares
	}

	if executedShares >= order.Shares {
		// Fully executed — remove order.
		order.Shares = 0
		obb.removeOrderFromLevel(order)
		delete(obb.orders, orderRef)
	} else {
		order.Shares -= executedShares
	}

	obb.stats.ExecuteCount++
	return nil
}

// ReplaceOrder replaces an existing order with new parameters.
func (obb *OrderBookBuilder) ReplaceOrder(origOrderRef, newOrderRef uint64, newShares uint64, newPrice float64) error {
	obb.mu.Lock()
	defer obb.mu.Unlock()

	origOrder, ok := obb.orders[origOrderRef]
	if !ok {
		obb.stats.ErrorCount++
		return fmt.Errorf("original order %d not found", origOrderRef)
	}

	// Remove the original order from the book.
	obb.removeFromBook(origOrder)
	delete(obb.orders, origOrderRef)

	// Add the replacement.
	newOrder := &Order{
		OrderRef: newOrderRef,
		Side:     origOrder.Side,
		Price:    newPrice,
		Shares:   newShares,
		Symbol:   origOrder.Symbol,
	}
	obb.orders[newOrderRef] = newOrder

	book := obb.getOrCreateBook(newOrder.Symbol)
	levels := book.bidLevels
	if newOrder.Side == 'S' {
		levels = book.askLevels
	}
	lvl, ok := levels[newPrice]
	if !ok {
		lvl = &priceLevel{}
		levels[newPrice] = lvl
	}
	lvl.quantity += newShares
	lvl.orders++

	obb.stats.ReplaceCount++
	return nil
}

// ---------------------------------------------------------------------------
// Internal helpers
// ---------------------------------------------------------------------------

// removeFromBook removes an order's contribution from the price levels.
func (obb *OrderBookBuilder) removeFromBook(order *Order) {
	book, ok := obb.books[order.Symbol]
	if !ok {
		return
	}

	levels := book.bidLevels
	if order.Side == 'S' {
		levels = book.askLevels
	}

	if lvl, ok := levels[order.Price]; ok {
		if order.Shares > lvl.quantity {
			lvl.quantity = 0
		} else {
			lvl.quantity -= order.Shares
		}
		lvl.orders--
		if lvl.orders <= 0 || lvl.quantity == 0 {
			delete(levels, order.Price)
		}
	}
}

// removeOrderFromLevel decrements the order count at the level.
func (obb *OrderBookBuilder) removeOrderFromLevel(order *Order) {
	book, ok := obb.books[order.Symbol]
	if !ok {
		return
	}

	levels := book.bidLevels
	if order.Side == 'S' {
		levels = book.askLevels
	}

	if lvl, ok := levels[order.Price]; ok {
		lvl.orders--
		if lvl.orders <= 0 || lvl.quantity == 0 {
			delete(levels, order.Price)
		}
	}
}

// ---------------------------------------------------------------------------
// Querying
// ---------------------------------------------------------------------------

// Snapshot returns the current L2 order book for a symbol.
func (obb *OrderBookBuilder) Snapshot(symbol string) (BookSnapshot, error) {
	obb.mu.RLock()
	defer obb.mu.RUnlock()

	book, ok := obb.books[symbol]
	if !ok {
		return BookSnapshot{Symbol: symbol}, nil // empty book
	}

	bids := buildSortedLevels(book.bidLevels, true)  // descending
	asks := buildSortedLevels(book.askLevels, false) // ascending

	var totalBid, totalAsk uint64
	for _, b := range bids {
		totalBid += b.Quantity
	}
	for _, a := range asks {
		totalAsk += a.Quantity
	}

	bbo := computeBBO(bids, asks)

	// Count orders for this symbol.
	orderCount := 0
	for _, o := range obb.orders {
		if o.Symbol == symbol {
			orderCount++
		}
	}

	return BookSnapshot{
		Symbol:      symbol,
		Bids:        bids,
		Asks:        asks,
		BBO:         bbo,
		TotalBidQty: totalBid,
		TotalAskQty: totalAsk,
		OrderCount:  orderCount,
	}, nil
}

// GetBBO returns just the best bid and offer for a symbol.
func (obb *OrderBookBuilder) GetBBO(symbol string) (BBO, error) {
	obb.mu.RLock()
	defer obb.mu.RUnlock()

	book, ok := obb.books[symbol]
	if !ok {
		return BBO{}, nil
	}

	bids := buildSortedLevels(book.bidLevels, true)
	asks := buildSortedLevels(book.askLevels, false)
	return computeBBO(bids, asks), nil
}

// Symbols returns all symbols with active books.
func (obb *OrderBookBuilder) Symbols() []string {
	obb.mu.RLock()
	defer obb.mu.RUnlock()

	symbols := make([]string, 0, len(obb.books))
	for s := range obb.books {
		symbols = append(symbols, s)
	}
	sort.Strings(symbols)
	return symbols
}

// Stats returns processing statistics.
func (obb *OrderBookBuilder) Stats() OrderBookStats {
	obb.mu.RLock()
	defer obb.mu.RUnlock()
	return obb.stats
}

// OrderCount returns the total number of active orders across all symbols.
func (obb *OrderBookBuilder) OrderCount() int {
	obb.mu.RLock()
	defer obb.mu.RUnlock()
	return len(obb.orders)
}

// ---------------------------------------------------------------------------
// ProcessITCHMessage: apply a decoded ITCH message to the book
// ---------------------------------------------------------------------------

// ProcessITCHMessage applies a decoded ITCH message to the order book.
// This is the primary way to feed data from the protocol decoder into the book builder.
func (obb *OrderBookBuilder) ProcessITCHMessage(msg DecodedMessage) error {
	if msg.Protocol != ProtocolITCH {
		return nil // silently ignore non-ITCH
	}

	switch msg.MsgType {
	case "AddOrder", "AddOrderMPID":
		return obb.processAddOrder(msg)
	case "OrderExecuted":
		return obb.processOrderExecuted(msg)
	case "OrderExecutedWithPrice":
		return obb.processOrderExecuted(msg) // same logic
	case "OrderCancel":
		return obb.processOrderCancel(msg)
	case "OrderDelete":
		return obb.processOrderDelete(msg)
	case "OrderReplace":
		return obb.processOrderReplace(msg)
	}
	return nil
}

func (obb *OrderBookBuilder) processAddOrder(msg DecodedMessage) error {
	orderRef, err := parseUint64Field(msg.Fields, "OrderRefNum")
	if err != nil {
		return err
	}
	side := byte('B')
	if s, ok := msg.Fields["Side"]; ok && len(s) > 0 {
		side = s[0]
	}
	shares, err := parseUint64Field(msg.Fields, "Shares")
	if err != nil {
		return err
	}
	stock := msg.Fields["Stock"]
	price, err := parseFloat64Field(msg.Fields, "Price")
	if err != nil {
		return err
	}

	obb.AddOrder(orderRef, side, shares, stock, price)
	return nil
}

func (obb *OrderBookBuilder) processOrderExecuted(msg DecodedMessage) error {
	orderRef, err := parseUint64Field(msg.Fields, "OrderRefNum")
	if err != nil {
		return err
	}
	shares, err := parseUint64Field(msg.Fields, "ExecutedShares")
	if err != nil {
		return err
	}
	return obb.ExecuteOrder(orderRef, shares)
}

func (obb *OrderBookBuilder) processOrderCancel(msg DecodedMessage) error {
	orderRef, err := parseUint64Field(msg.Fields, "OrderRefNum")
	if err != nil {
		return err
	}
	shares, err := parseUint64Field(msg.Fields, "CancelledShares")
	if err != nil {
		return err
	}
	return obb.CancelOrder(orderRef, shares)
}

func (obb *OrderBookBuilder) processOrderDelete(msg DecodedMessage) error {
	orderRef, err := parseUint64Field(msg.Fields, "OrderRefNum")
	if err != nil {
		return err
	}
	return obb.DeleteOrder(orderRef)
}

func (obb *OrderBookBuilder) processOrderReplace(msg DecodedMessage) error {
	origRef, err := parseUint64Field(msg.Fields, "OrigOrderRefNum")
	if err != nil {
		return err
	}
	newRef, err := parseUint64Field(msg.Fields, "NewOrderRefNum")
	if err != nil {
		return err
	}
	shares, err := parseUint64Field(msg.Fields, "Shares")
	if err != nil {
		return err
	}
	price, err := parseFloat64Field(msg.Fields, "Price")
	if err != nil {
		return err
	}
	return obb.ReplaceOrder(origRef, newRef, shares, price)
}

// ---------------------------------------------------------------------------
// Utility functions
// ---------------------------------------------------------------------------

func buildSortedLevels(levels map[float64]*priceLevel, descending bool) []PriceLevel {
	result := make([]PriceLevel, 0, len(levels))
	for price, lvl := range levels {
		if lvl.quantity > 0 {
			result = append(result, PriceLevel{
				Price:    price,
				Quantity: lvl.quantity,
				Orders:   lvl.orders,
			})
		}
	}

	if descending {
		sort.Slice(result, func(i, j int) bool { return result[i].Price > result[j].Price })
	} else {
		sort.Slice(result, func(i, j int) bool { return result[i].Price < result[j].Price })
	}

	return result
}

func computeBBO(bids, asks []PriceLevel) BBO {
	bbo := BBO{}
	if len(bids) > 0 {
		bbo.BidPrice = bids[0].Price
		bbo.BidSize = bids[0].Quantity
	}
	if len(asks) > 0 {
		bbo.AskPrice = asks[0].Price
		bbo.AskSize = asks[0].Quantity
	}
	if bbo.BidPrice > 0 && bbo.AskPrice > 0 {
		bbo.Spread = bbo.AskPrice - bbo.BidPrice
		mid := (bbo.AskPrice + bbo.BidPrice) / 2
		if mid > 0 {
			bbo.SpreadBPS = (bbo.Spread / mid) * 10000
		}
	}
	return bbo
}

func parseUint64Field(fields map[string]string, name string) (uint64, error) {
	s, ok := fields[name]
	if !ok {
		return 0, fmt.Errorf("field %s not found", name)
	}
	var v uint64
	_, err := fmt.Sscanf(s, "%d", &v)
	return v, err
}

func parseFloat64Field(fields map[string]string, name string) (float64, error) {
	s, ok := fields[name]
	if !ok {
		return 0, fmt.Errorf("field %s not found", name)
	}
	var v float64
	_, err := fmt.Sscanf(s, "%f", &v)
	return v, err
}
