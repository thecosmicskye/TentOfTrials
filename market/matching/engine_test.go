package matching

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/tent-of-trials/market/orderbook"
	"github.com/tent-of-trials/market/types"
)

const testSymbol types.Symbol = "TOT-USD"

func TestPlaceOrderMatchesAsksByPriceTimePriority(t *testing.T) {
	engine := newTestEngine()
	sellHigh := testOrder("sell-high", types.Sell, "101", "3")
	sellOld := testOrder("sell-old", types.Sell, "100", "2")
	sellNew := testOrder("sell-new", types.Sell, "100", "2")

	mustPlace(t, engine, sellHigh)
	mustPlace(t, engine, sellOld)
	mustPlace(t, engine, sellNew)

	trades := mustPlace(t, engine, testOrder("buy-taker", types.Buy, "101", "4"))

	if len(trades) != 2 {
		t.Fatalf("expected 2 trades, got %d", len(trades))
	}
	requireTrade(t, trades[0], "buy-taker", "sell-old", "2", "100")
	requireTrade(t, trades[1], "buy-taker", "sell-new", "2", "100")
	requireStatus(t, sellHigh, types.New, "0", "3")
}

func TestPlaceOrderMatchesBidsByPriceTimePriority(t *testing.T) {
	engine := newTestEngine()
	buyLow := testOrder("buy-low", types.Buy, "99", "2")
	buyOld := testOrder("buy-old", types.Buy, "100", "2")
	buyNew := testOrder("buy-new", types.Buy, "100", "2")

	mustPlace(t, engine, buyLow)
	mustPlace(t, engine, buyOld)
	mustPlace(t, engine, buyNew)

	trades := mustPlace(t, engine, testOrder("sell-taker", types.Sell, "100", "3"))

	if len(trades) != 2 {
		t.Fatalf("expected 2 trades, got %d", len(trades))
	}
	requireTrade(t, trades[0], "buy-old", "sell-taker", "2", "100")
	requireTrade(t, trades[1], "buy-new", "sell-taker", "1", "100")
	requireStatus(t, buyLow, types.New, "0", "2")
	requireStatus(t, buyNew, types.PartiallyFilled, "1", "1")
}

func TestPartialFillLeavesRestingOrderOpen(t *testing.T) {
	engine := newTestEngine()
	restingSell := testOrder("resting-sell", types.Sell, "100", "10")

	mustPlace(t, engine, restingSell)
	incomingBuy := testOrder("incoming-buy", types.Buy, "100", "4")
	trades := mustPlace(t, engine, incomingBuy)

	if len(trades) != 1 {
		t.Fatalf("expected 1 trade, got %d", len(trades))
	}
	requireTrade(t, trades[0], "incoming-buy", "resting-sell", "4", "100")
	requireStatus(t, restingSell, types.PartiallyFilled, "4", "6")
	requireStatus(t, incomingBuy, types.Filled, "4", "0")
}

func TestCancelledAndFilledOrdersCannotMatchAgain(t *testing.T) {
	engine := newTestEngine()
	cancelledSell := testOrder("cancelled-sell", types.Sell, "100", "2")

	mustPlace(t, engine, cancelledSell)
	if err := engine.CancelOrder(testSymbol, cancelledSell.ID); err != nil {
		t.Fatalf("cancel order: %v", err)
	}
	if trades := mustPlace(t, engine, testOrder("buy-after-cancel", types.Buy, "100", "2")); len(trades) != 0 {
		t.Fatalf("expected no trades against cancelled order, got %d", len(trades))
	}
	requireStatus(t, cancelledSell, types.Cancelled, "0", "2")

	engine = newTestEngine()
	filledSell := testOrder("filled-sell", types.Sell, "100", "2")
	mustPlace(t, engine, filledSell)
	if trades := mustPlace(t, engine, testOrder("buy-fills-once", types.Buy, "100", "2")); len(trades) != 1 {
		t.Fatalf("expected initial fill, got %d trades", len(trades))
	}
	requireStatus(t, filledSell, types.Filled, "2", "0")

	if trades := mustPlace(t, engine, testOrder("buy-after-filled", types.Buy, "100", "1")); len(trades) != 0 {
		t.Fatalf("expected no trades against already filled order, got %d", len(trades))
	}
}

func TestGeneratedSequencesPreserveMatchingInvariants(t *testing.T) {
	cases := make([]struct {
		name string
		seed int64
	}, 100)
	for i := range cases {
		cases[i] = struct {
			name string
			seed int64
		}{
			name: fmt.Sprintf("sequence-%03d", i),
			seed: int64(1000 + i),
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rng := rand.New(rand.NewSource(tc.seed))
			engine := newTestEngine()
			tracked := make(map[string]*types.Order)
			cancelled := make(map[string]bool)

			for step := 0; step < 60; step++ {
				previouslyFilled := filledIDs(tracked)
				if step > 0 && rng.Intn(5) == 0 {
					if order := randomOpenOrder(rng, tracked); order != nil {
						if err := engine.CancelOrder(testSymbol, order.ID); err != nil {
							t.Fatalf("cancel %s: %v", order.ID, err)
						}
						cancelled[order.ID] = true
					}
				} else {
					side := types.Buy
					if rng.Intn(2) == 0 {
						side = types.Sell
					}
					id := fmt.Sprintf("%s-%02d", tc.name, step)
					price := fmt.Sprintf("%d", 95+rng.Intn(10))
					qty := fmt.Sprintf("%d", 1+rng.Intn(5))
					order := testOrder(id, side, price, qty)
					trades := mustPlace(t, engine, order)
					tracked[order.ID] = order

					for _, trade := range trades {
						if trade.Quantity.LessThanOrEqual(decimal.Zero) {
							t.Fatalf("trade %s has non-positive quantity %s", trade.ID, trade.Quantity)
						}
						if cancelled[trade.BuyOrderID] || cancelled[trade.SellOrderID] {
							t.Fatalf("trade used cancelled order: buy=%s sell=%s", trade.BuyOrderID, trade.SellOrderID)
						}
						if previouslyFilled[trade.BuyOrderID] || previouslyFilled[trade.SellOrderID] {
							t.Fatalf("trade used previously filled order: buy=%s sell=%s", trade.BuyOrderID, trade.SellOrderID)
						}
					}
				}
				requireTrackedOrderInvariants(t, tracked)
			}
		})
	}
}

func newTestEngine() *MatchingEngine {
	book := orderbook.NewOrderBook(testSymbol, orderbook.Config{MaxDepth: 100, PriceDecimals: 2, VolumeDecimals: 2})
	return NewMatchingEngine(
		EngineConfig{EnableShorting: true},
		map[types.Symbol]*orderbook.OrderBook{testSymbol: book},
	)
}

func testOrder(id string, side types.OrderSide, price string, quantity string) *types.Order {
	qty := mustDecimal(quantity)
	return &types.Order{
		ID:           id,
		Symbol:       testSymbol,
		Side:         side,
		Type:         types.Limit,
		Price:        mustDecimal(price),
		Quantity:     qty,
		RemainingQty: qty,
		LeavesQty:    qty,
		TimeInForce:  types.GTC,
	}
}

func mustPlace(t *testing.T, engine *MatchingEngine, order *types.Order) []*types.Trade {
	t.Helper()
	trades, err := engine.PlaceOrder(order)
	if err != nil {
		t.Fatalf("place %s: %v", order.ID, err)
	}
	return trades
}

func mustDecimal(value string) decimal.Decimal {
	result, err := decimal.NewFromString(value)
	if err != nil {
		panic(err)
	}
	return result
}

func requireTrade(t *testing.T, trade *types.Trade, buyID, sellID, quantity, price string) {
	t.Helper()
	if trade.BuyOrderID != buyID || trade.SellOrderID != sellID {
		t.Fatalf("unexpected trade orders: buy=%s sell=%s", trade.BuyOrderID, trade.SellOrderID)
	}
	requireDecimal(t, trade.Quantity, quantity, "trade quantity")
	requireDecimal(t, trade.Price, price, "trade price")
}

func requireStatus(t *testing.T, order *types.Order, status types.OrderStatus, filled, remaining string) {
	t.Helper()
	if order.Status != status {
		t.Fatalf("order %s status=%v, want %v", order.ID, order.Status, status)
	}
	requireDecimal(t, order.FilledQty, filled, "filled quantity")
	requireDecimal(t, order.RemainingQty, remaining, "remaining quantity")
	requireDecimal(t, order.LeavesQty, remaining, "leaves quantity")
}

func requireDecimal(t *testing.T, got decimal.Decimal, want string, label string) {
	t.Helper()
	expected := mustDecimal(want)
	if !got.Equal(expected) {
		t.Fatalf("%s=%s, want %s", label, got, expected)
	}
}

func filledIDs(orders map[string]*types.Order) map[string]bool {
	result := make(map[string]bool)
	for id, order := range orders {
		if order.Status == types.Filled {
			result[id] = true
		}
	}
	return result
}

func randomOpenOrder(rng *rand.Rand, orders map[string]*types.Order) *types.Order {
	openOrders := make([]*types.Order, 0, len(orders))
	for _, order := range orders {
		if order.Status == types.New || order.Status == types.PartiallyFilled {
			if order.RemainingQty.GreaterThan(decimal.Zero) {
				openOrders = append(openOrders, order)
			}
		}
	}
	if len(openOrders) == 0 {
		return nil
	}
	return openOrders[rng.Intn(len(openOrders))]
}

func requireTrackedOrderInvariants(t *testing.T, orders map[string]*types.Order) {
	t.Helper()
	for _, order := range orders {
		if order.FilledQty.LessThan(decimal.Zero) {
			t.Fatalf("order %s has negative filled quantity %s", order.ID, order.FilledQty)
		}
		if order.RemainingQty.LessThan(decimal.Zero) {
			t.Fatalf("order %s has negative remaining quantity %s", order.ID, order.RemainingQty)
		}
		if !order.FilledQty.Add(order.RemainingQty).Equal(order.Quantity) {
			t.Fatalf(
				"order %s violates fill accounting: filled=%s remaining=%s quantity=%s",
				order.ID,
				order.FilledQty,
				order.RemainingQty,
				order.Quantity,
			)
		}
	}
}
