package etrade

import (
	"strconv"
	"time"

	"github.com/haiphen/haiphen-cli/internal/broker"
)

// E-Trade API response types.

// --- Account types ---

type etradeAccountListResponse struct {
	AccountListResponse struct {
		Accounts struct {
			Account []etradeAccount `json:"Account"`
		} `json:"Accounts"`
	} `json:"AccountListResponse"`
}

type etradeAccount struct {
	AccountID    string `json:"accountId"`
	AccountIDKey string `json:"accountIdKey"`
	AccountMode  string `json:"accountMode"`  // CASH, MARGIN
	AccountDesc  string `json:"accountDesc"`
	AccountName  string `json:"accountName"`
	AccountType  string `json:"accountType"`
	AccountStatus string `json:"accountStatus"`
	InstitutionType string `json:"institutionType"` // BROKERAGE
}

type etradeBalanceResponse struct {
	BalanceResponse struct {
		AccountID string `json:"accountId"`
		Computed  struct {
			CashAvailableForInvestment float64 `json:"cashAvailableForInvestment"`
			CashAvailableForWithdrawal float64 `json:"cashAvailableForWithdrawal"`
			TotalAccountValue          float64 `json:"totalAccountValue"`
			NetMV                      float64 `json:"netMv"`
			CashBuyingPower            float64 `json:"cashBuyingPower"`
			MarginBuyingPower          float64 `json:"marginBuyingPower"`
			DtCashBuyingPower          float64 `json:"dtCashBuyingPower"`
			DtMarginBuyingPower        float64 `json:"dtMarginBuyingPower"`
			RealTimeValues             struct {
				TotalAccountValue float64 `json:"totalAccountValue"`
				NetMV             float64 `json:"netMv"`
			} `json:"RealTimeValues"`
		} `json:"Computed"`
	} `json:"BalanceResponse"`
}

// --- Portfolio/Position types ---

type etradePortfolioResponse struct {
	PortfolioResponse struct {
		AccountPortfolio []struct {
			Position []etradePosition `json:"Position"`
		} `json:"AccountPortfolio"`
	} `json:"PortfolioResponse"`
}

type etradePosition struct {
	PositionID   int64  `json:"positionId"`
	SymbolDesc   string `json:"symbolDescription"`
	Quantity     float64 `json:"quantity"`
	CostPerShare float64 `json:"costPerShare"`
	MarketValue  float64 `json:"marketValue"`
	TotalCost    float64 `json:"totalCost"`
	TotalGain    float64 `json:"totalGain"`
	TotalGainPct float64 `json:"totalGainPct"`
	PctOfPortfolio float64 `json:"pctOfPortfolio"`
	Product      struct {
		Symbol       string `json:"symbol"`
		SecurityType string `json:"securityType"` // EQ, OPTN, MF, etc.
	} `json:"Product"`
	Quick struct {
		LastTrade    float64 `json:"lastTrade"`
		Change       float64 `json:"change"`
		ChangePct    float64 `json:"changePct"`
		Volume       int64   `json:"volume"`
	} `json:"Quick"`
}

// --- Order types ---

type etradeOrdersResponse struct {
	OrdersResponse struct {
		Order []etradeOrder `json:"Order"`
	} `json:"OrdersResponse"`
}

type etradeOrder struct {
	OrderID     int64              `json:"orderId"`
	OrderType   string             `json:"orderType"` // EQ, OPTN, etc.
	OrderStatus string             `json:"orderStatus"`
	OrderDetail []etradeOrderDetail `json:"OrderDetail"`
	Events      struct {
		Event []struct {
			Name      string `json:"name"`
			DateTimeStr string `json:"dateTime"`
		} `json:"Event"`
	} `json:"Events"`
}

type etradeOrderDetail struct {
	PlacedTime       int64  `json:"placedTime"` // epoch millis
	ExecutedTime     int64  `json:"executedTime"`
	OrderValue       float64 `json:"orderValue"`
	Status           string  `json:"status"`
	OrderTerm        string  `json:"orderTerm"`      // GOOD_FOR_DAY, GOOD_UNTIL_CANCEL, IMMEDIATE_OR_CANCEL, FILL_OR_KILL
	PriceType        string  `json:"priceType"`      // MARKET, LIMIT, STOP, STOP_LIMIT
	LimitPrice       float64 `json:"limitPrice"`
	StopPrice        float64 `json:"stopPrice"`
	Instrument       []etradeInstrument `json:"Instrument"`
}

type etradeInstrument struct {
	Product struct {
		Symbol       string `json:"symbol"`
		SecurityType string `json:"securityType"`
	} `json:"Product"`
	SymbolDesc      string  `json:"symbolDescription"`
	OrderAction     string  `json:"orderAction"` // BUY, SELL, BUY_TO_COVER, SELL_SHORT
	QuantityType    string  `json:"quantityType"`
	OrderedQuantity float64 `json:"orderedQuantity"`
	FilledQuantity  float64 `json:"filledQuantity"`
	AverageExecutionPrice float64 `json:"averageExecutionPrice"`
}

// --- Preview/Place types ---

type etradePreviewRequest struct {
	OrderType       string             `json:"orderType"`
	ClientOrderID   string             `json:"clientOrderId"`
	Order           []etradePreviewOrder `json:"Order"`
}

type etradePreviewOrder struct {
	AllOrNone   string             `json:"allOrNone"`
	PriceType   string             `json:"priceType"`
	OrderTerm   string             `json:"orderTerm"`
	MarketSession string           `json:"marketSession"`
	StopPrice   string             `json:"stopPrice,omitempty"`
	LimitPrice  string             `json:"limitPrice,omitempty"`
	Instrument  []etradeOrderInstrument `json:"Instrument"`
}

type etradeOrderInstrument struct {
	Product struct {
		SecurityType string `json:"securityType"`
		Symbol       string `json:"symbol"`
	} `json:"Product"`
	OrderAction     string `json:"orderAction"`
	QuantityType    string `json:"quantityType"`
	Quantity        string `json:"quantity"`
}

type etradePreviewResponse struct {
	PreviewOrderResponse struct {
		OrderType     string `json:"orderType"`
		PreviewIds    []struct {
			PreviewID int64 `json:"previewId"`
		} `json:"PreviewIds"`
		Order []struct {
			EstimatedTotalAmount float64 `json:"estimatedTotalAmount"`
			EstimatedCommission  float64 `json:"estimatedCommission"`
		} `json:"Order"`
	} `json:"PreviewOrderResponse"`
}

type etradePlaceRequest struct {
	OrderType       string             `json:"orderType"`
	ClientOrderID   string             `json:"clientOrderId"`
	PreviewIds      []struct {
		PreviewID int64 `json:"previewId"`
	} `json:"PreviewIds"`
	Order []etradePreviewOrder `json:"Order"`
}

type etradePlaceResponse struct {
	PlaceOrderResponse struct {
		OrderID   int64  `json:"orderId"`
		OrderType string `json:"orderType"`
		Order     []struct {
			Status           string  `json:"status"`
			EstimatedTotalAmount float64 `json:"estimatedTotalAmount"`
		} `json:"Order"`
	} `json:"PlaceOrderResponse"`
}

// --- Conversion functions ---

func (a *etradeAccount) toBrokerAccount(bal *etradeBalanceResponse) *broker.Account {
	acct := &broker.Account{
		AccountID: a.AccountIDKey,
		Currency:  "USD",
		IsPaper:   true, // sandbox
	}
	if bal != nil {
		comp := bal.BalanceResponse.Computed
		acct.Cash = comp.CashAvailableForInvestment
		acct.Equity = comp.RealTimeValues.TotalAccountValue
		if acct.Equity == 0 {
			acct.Equity = comp.TotalAccountValue
		}
		acct.PortfolioValue = comp.RealTimeValues.NetMV
		if acct.PortfolioValue == 0 {
			acct.PortfolioValue = comp.NetMV
		}
		acct.BuyingPower = comp.CashBuyingPower
		if comp.MarginBuyingPower > 0 {
			acct.BuyingPower = comp.MarginBuyingPower
		}
	}
	return acct
}

func (p *etradePosition) toBrokerPosition() broker.Position {
	return broker.Position{
		Symbol:        p.Product.Symbol,
		Qty:           p.Quantity,
		Side:          "long", // E-Trade doesn't directly expose side
		EntryPrice:    p.CostPerShare,
		CurrentPrice:  p.Quick.LastTrade,
		MarketValue:   p.MarketValue,
		UnrealizedPL:  p.TotalGain,
		UnrealizedPLP: p.TotalGainPct,
	}
}

func (o *etradeOrder) toBrokerOrder() broker.Order {
	order := broker.Order{
		OrderID: strconv.FormatInt(o.OrderID, 10),
		Status:  mapOrderStatus(o.OrderStatus),
	}

	if len(o.OrderDetail) > 0 {
		detail := o.OrderDetail[0]
		order.Type = mapPriceType(detail.PriceType)
		order.TIF = mapOrderTerm(detail.OrderTerm)
		order.LimitPrice = detail.LimitPrice
		order.StopPrice = detail.StopPrice

		if detail.PlacedTime > 0 {
			order.CreatedAt = time.UnixMilli(detail.PlacedTime)
		}
		if detail.ExecutedTime > 0 {
			t := time.UnixMilli(detail.ExecutedTime)
			order.FilledAt = &t
		}

		if len(detail.Instrument) > 0 {
			inst := detail.Instrument[0]
			order.Symbol = inst.Product.Symbol
			order.Side = mapOrderAction(inst.OrderAction)
			order.Qty = inst.OrderedQuantity
			order.FilledQty = inst.FilledQuantity
			order.FilledAvgPrice = inst.AverageExecutionPrice
		}
	}

	return order
}

// mapOrderStatus converts E-Trade order status to a normalized string.
func mapOrderStatus(s string) string {
	switch s {
	case "OPEN":
		return "new"
	case "EXECUTED":
		return "filled"
	case "CANCELLED", "CANCEL_REQUESTED":
		return "cancelled"
	case "EXPIRED":
		return "expired"
	case "PARTIAL":
		return "partially_filled"
	case "REJECTED":
		return "rejected"
	default:
		return s
	}
}

// mapPriceType converts E-Trade price type to a normalized order type.
func mapPriceType(s string) string {
	switch s {
	case "MARKET":
		return "market"
	case "LIMIT":
		return "limit"
	case "STOP":
		return "stop"
	case "STOP_LIMIT":
		return "stop_limit"
	default:
		return s
	}
}

// mapOrderTerm converts E-Trade order term to a normalized time-in-force.
func mapOrderTerm(s string) string {
	switch s {
	case "GOOD_FOR_DAY":
		return "day"
	case "GOOD_UNTIL_CANCEL":
		return "gtc"
	case "IMMEDIATE_OR_CANCEL":
		return "ioc"
	case "FILL_OR_KILL":
		return "fok"
	default:
		return s
	}
}

// mapOrderAction converts E-Trade order action to a normalized side.
func mapOrderAction(s string) string {
	switch s {
	case "BUY", "BUY_TO_COVER":
		return "buy"
	case "SELL", "SELL_SHORT":
		return "sell"
	default:
		return s
	}
}

// toETradeSide converts a normalized side to E-Trade order action.
func toETradeSide(side string) string {
	switch side {
	case "buy":
		return "BUY"
	case "sell":
		return "SELL"
	default:
		return "BUY"
	}
}

// toETradePriceType converts a normalized order type to E-Trade price type.
func toETradePriceType(orderType string) string {
	switch orderType {
	case "market":
		return "MARKET"
	case "limit":
		return "LIMIT"
	case "stop":
		return "STOP"
	case "stop_limit":
		return "STOP_LIMIT"
	default:
		return "MARKET"
	}
}

// toETradeOrderTerm converts a normalized TIF to E-Trade order term.
func toETradeOrderTerm(tif string) string {
	switch tif {
	case "day":
		return "GOOD_FOR_DAY"
	case "gtc":
		return "GOOD_UNTIL_CANCEL"
	case "ioc":
		return "IMMEDIATE_OR_CANCEL"
	case "fok":
		return "FILL_OR_KILL"
	default:
		return "GOOD_FOR_DAY"
	}
}
