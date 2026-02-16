package etrade

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/haiphen/haiphen-cli/internal/broker"
)

func (c *Client) CreateOrder(ctx context.Context, req broker.OrderRequest) (*broker.Order, error) {
	clientOrderID := fmt.Sprintf("haiphen-%d", generateOrderNonce())

	previewReq := buildPreviewRequest(req, clientOrderID)

	// Step 1: Preview the order.
	var previewResp etradePreviewResponse
	path := fmt.Sprintf("/v1/accounts/%s/orders/preview", c.accountIDKey)
	if err := c.doJSON(ctx, "POST", path, previewReq, &previewResp); err != nil {
		return nil, fmt.Errorf("preview order: %w", err)
	}

	if len(previewResp.PreviewOrderResponse.PreviewIds) == 0 {
		return nil, fmt.Errorf("etrade: no preview ID returned")
	}

	// Step 2: Place the order using the preview ID.
	placeReq := etradePlaceRequest{
		OrderType:     "EQ",
		ClientOrderID: clientOrderID,
		PreviewIds:    previewResp.PreviewOrderResponse.PreviewIds,
		Order:         previewReq.Order,
	}

	var placeResp etradePlaceResponse
	placePath := fmt.Sprintf("/v1/accounts/%s/orders/place", c.accountIDKey)
	if err := c.doJSON(ctx, "POST", placePath, placeReq, &placeResp); err != nil {
		return nil, fmt.Errorf("place order: %w", err)
	}

	orderID := strconv.FormatInt(placeResp.PlaceOrderResponse.OrderID, 10)
	status := "new"
	if len(placeResp.PlaceOrderResponse.Order) > 0 {
		status = strings.ToLower(placeResp.PlaceOrderResponse.Order[0].Status)
		if status == "" {
			status = "new"
		}
	}

	return &broker.Order{
		OrderID: orderID,
		Symbol:  req.Symbol,
		Qty:     req.Qty,
		Side:    req.Side,
		Type:    req.Type,
		TIF:     req.TIF,
		Status:  status,
	}, nil
}

func (c *Client) CancelOrder(ctx context.Context, orderID string) error {
	oid, err := strconv.ParseInt(orderID, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid order ID %q: %w", orderID, err)
	}

	body := map[string]any{
		"CancelOrderRequest": map[string]any{
			"orderId": oid,
		},
	}

	path := fmt.Sprintf("/v1/accounts/%s/orders/cancel", c.accountIDKey)
	if err := c.doJSON(ctx, "PUT", path, body, nil); err != nil {
		return fmt.Errorf("cancel order %s: %w", orderID, err)
	}
	return nil
}

func (c *Client) CancelAllOrders(ctx context.Context) (int, error) {
	orders, err := c.GetOrders(ctx, "open", 100)
	if err != nil {
		return 0, err
	}

	cancelled := 0
	for _, o := range orders {
		if o.Status == "new" || o.Status == "open" || o.Status == "partially_filled" {
			if err := c.CancelOrder(ctx, o.OrderID); err == nil {
				cancelled++
			}
		}
	}
	return cancelled, nil
}

func (c *Client) GetOrders(ctx context.Context, status string, limit int) ([]broker.Order, error) {
	path := fmt.Sprintf("/v1/accounts/%s/orders", c.accountIDKey)

	// Build query params.
	var params []string
	if status == "open" {
		params = append(params, "status=OPEN")
	} else if status == "closed" {
		params = append(params, "status=EXECUTED")
	}
	if limit > 0 {
		params = append(params, fmt.Sprintf("count=%d", limit))
	}
	if len(params) > 0 {
		path += "?" + strings.Join(params, "&")
	}

	var resp etradeOrdersResponse
	if err := c.doJSON(ctx, "GET", path, nil, &resp); err != nil {
		// E-Trade returns error when no orders; treat as empty.
		if strings.Contains(err.Error(), "no order") || strings.Contains(err.Error(), "204") || strings.Contains(err.Error(), "1026") {
			return nil, nil
		}
		return nil, err
	}

	orders := make([]broker.Order, len(resp.OrdersResponse.Order))
	for i, o := range resp.OrdersResponse.Order {
		orders[i] = o.toBrokerOrder()
	}
	return orders, nil
}

func (c *Client) GetOrderByID(ctx context.Context, orderID string) (*broker.Order, error) {
	if orderID == "" {
		return nil, fmt.Errorf("order ID is required")
	}

	// E-Trade doesn't have a single-order endpoint; filter from all orders.
	orders, err := c.GetOrders(ctx, "all", 100)
	if err != nil {
		return nil, err
	}

	for _, o := range orders {
		if o.OrderID == orderID {
			return &o, nil
		}
	}
	return nil, fmt.Errorf("order %s not found", orderID)
}

// --- helpers ---

func buildPreviewRequest(req broker.OrderRequest, clientOrderID string) etradePreviewRequest {
	order := etradePreviewOrder{
		AllOrNone:     "false",
		PriceType:     toETradePriceType(req.Type),
		OrderTerm:     toETradeOrderTerm(req.TIF),
		MarketSession: "REGULAR",
		Instrument: []etradeOrderInstrument{
			{
				Product: struct {
					SecurityType string `json:"securityType"`
					Symbol       string `json:"symbol"`
				}{
					SecurityType: "EQ",
					Symbol:       strings.ToUpper(req.Symbol),
				},
				OrderAction:  toETradeSide(req.Side),
				QuantityType: "QUANTITY",
				Quantity:     strconv.FormatFloat(req.Qty, 'f', 0, 64),
			},
		},
	}

	if req.LimitPrice > 0 {
		order.LimitPrice = strconv.FormatFloat(req.LimitPrice, 'f', 2, 64)
	}
	if req.StopPrice > 0 {
		order.StopPrice = strconv.FormatFloat(req.StopPrice, 'f', 2, 64)
	}

	return etradePreviewRequest{
		OrderType:     "EQ",
		ClientOrderID: clientOrderID,
		Order:         []etradePreviewOrder{order},
	}
}

func generateOrderNonce() int64 {
	return time.Now().UnixNano() % 1000000000
}
