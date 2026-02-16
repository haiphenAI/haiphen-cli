package etrade

import (
	"context"
	"time"

	"github.com/haiphen/haiphen-cli/internal/broker"
)

// StreamUpdates polls E-Trade orders every 5 seconds and emits events
// when order statuses change. E-Trade has no WebSocket API, so polling
// is the only option.
func (c *Client) StreamUpdates(ctx context.Context, events chan<- broker.StreamEvent) error {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	// Track previous order states for diffing.
	prev := make(map[string]string) // orderID → status

	// Initial fetch to seed state.
	orders, err := c.GetOrders(ctx, "all", 50)
	if err == nil {
		for _, o := range orders {
			prev[o.OrderID] = o.Status
		}
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			orders, err := c.GetOrders(ctx, "all", 50)
			if err != nil {
				continue // transient error, retry next tick
			}

			for _, o := range orders {
				oldStatus, seen := prev[o.OrderID]
				if !seen || oldStatus != o.Status {
					// New order or status change — emit event.
					event := broker.StreamEvent{
						Type:      mapStatusToEventType(o.Status),
						Symbol:    o.Symbol,
						Side:      o.Side,
						Qty:       o.Qty,
						Price:     o.FilledAvgPrice,
						Status:    o.Status,
						OrderID:   o.OrderID,
						Timestamp: time.Now(),
					}
					select {
					case events <- event:
					case <-ctx.Done():
						return ctx.Err()
					}
					prev[o.OrderID] = o.Status
				}
			}
		}
	}
}

// mapStatusToEventType converts a normalized order status to a stream event type.
func mapStatusToEventType(status string) string {
	switch status {
	case "filled":
		return "fill"
	case "partially_filled":
		return "partial_fill"
	case "cancelled":
		return "canceled"
	case "new", "open":
		return "new"
	case "rejected":
		return "rejected"
	case "expired":
		return "expired"
	default:
		return status
	}
}
