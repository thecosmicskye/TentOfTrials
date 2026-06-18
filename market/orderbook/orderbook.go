package orderbook

import (
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/tent-of-trials/market/types"
)

type Config struct {
	MaxDepth       int
	PriceDecimals  int32
	VolumeDecimals int32
}

type OrderBook struct {
	mu        sync.RWMutex
	symbol    types.Symbol
	config    Config
	bids      []*types.Level
	asks      []*types.Level
	orders    map[string]*types.Order
	orderSeq  map[string]uint64
	sequence  uint64
	updatedAt time.Time
	closed    bool
}

func NewOrderBook(symbol types.Symbol, config Config) *OrderBook {
	return &OrderBook{
		symbol:   symbol,
		config:   config,
		bids:     make([]*types.Level, 0, config.MaxDepth),
		asks:     make([]*types.Level, 0, config.MaxDepth),
		orders:   make(map[string]*types.Order),
		orderSeq: make(map[string]uint64),
		sequence: 0,
	}
}

func (ob *OrderBook) AddOrder(order *types.Order) ([]*types.Trade, error) {
	ob.mu.Lock()
	defer ob.mu.Unlock()

	if ob.closed {
		return nil, ErrBookClosed
	}

	if order.ID == "" {
		order.ID = uuid.New().String()
	}

	now := time.Now()
	if order.CreatedAt.IsZero() {
		order.CreatedAt = now
	}
	order.UpdatedAt = now
	order.Status = types.New
	if order.RemainingQty.IsZero() {
		order.RemainingQty = order.Quantity.Sub(order.FilledQty)
	}
	order.LeavesQty = order.RemainingQty

	trades := make([]*types.Trade, 0)
	for _, resting := range ob.matchingCandidates(order) {
		if order.RemainingQty.LessThanOrEqual(decimal.Zero) {
			break
		}
		if !pricesCross(order, resting) {
			continue
		}

		fillQty := decimal.Min(order.RemainingQty, resting.RemainingQty)
		if fillQty.LessThanOrEqual(decimal.Zero) {
			continue
		}

		trade := &types.Trade{
			Symbol:       ob.symbol,
			Price:        resting.Price,
			Quantity:     fillQty,
			QuoteQty:     resting.Price.Mul(fillQty),
			TakerSide:    order.Side,
			IsBuyerMaker: order.Side == types.Sell,
		}
		if order.Side == types.Buy {
			trade.BuyOrderID = order.ID
			trade.SellOrderID = resting.ID
		} else {
			trade.BuyOrderID = resting.ID
			trade.SellOrderID = order.ID
		}
		trades = append(trades, trade)

		applyFill(order, fillQty, resting.Price, now)
		applyFill(resting, fillQty, resting.Price, now)
		if resting.RemainingQty.LessThanOrEqual(decimal.Zero) {
			delete(ob.orders, resting.ID)
			delete(ob.orderSeq, resting.ID)
		}
	}

	if order.RemainingQty.GreaterThan(decimal.Zero) && order.Type == types.Limit {
		ob.sequence++
		ob.orders[order.ID] = order
		ob.orderSeq[order.ID] = ob.sequence
	}

	updateStatus(order)
	order.UpdatedAt = now

	ob.updatedAt = time.Now()
	ob.rebuildLevelsLocked()
	return trades, nil
}

func (ob *OrderBook) CancelOrder(orderID string) error {
	ob.mu.Lock()
	defer ob.mu.Unlock()

	if ob.closed {
		return ErrBookClosed
	}

	order, exists := ob.orders[orderID]
	if !exists {
		return ErrOrderNotFound
	}

	order.Status = types.Cancelled
	order.UpdatedAt = time.Now()
	delete(ob.orders, orderID)
	delete(ob.orderSeq, orderID)

	ob.updatedAt = time.Now()
	ob.rebuildLevelsLocked()
	return nil
}

func (ob *OrderBook) GetBids() []*types.Level {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	result := make([]*types.Level, len(ob.bids))
	copy(result, ob.bids)
	return result
}

func (ob *OrderBook) GetAsks() []*types.Level {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	result := make([]*types.Level, len(ob.asks))
	copy(result, ob.asks)
	return result
}

func (ob *OrderBook) GetSnapshot() *types.DepthUpdate {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	bids := make([]types.Level, len(ob.bids))
	for i, l := range ob.bids {
		if l != nil {
			bids[i] = *l
		}
	}

	asks := make([]types.Level, len(ob.asks))
	for i, l := range ob.asks {
		if l != nil {
			asks[i] = *l
		}
	}

	return &types.DepthUpdate{
		Symbol:    ob.symbol,
		Bids:      bids,
		Asks:      asks,
		Timestamp: time.Now().UnixMilli(),
	}
}

func (ob *OrderBook) Close() {
	ob.mu.Lock()
	defer ob.mu.Unlock()
	ob.closed = true
	ob.bids = nil
	ob.asks = nil
	ob.orders = nil
	ob.orderSeq = nil
}

var (
	ErrBookClosed    = &BookError{"order book is closed"}
	ErrOrderNotFound = &BookError{"order not found"}
)

type BookError struct {
	message string
}

func (e *BookError) Error() string {
	return e.message
}

func insertLevel(levels []*types.Level, level *types.Level, desc bool) []*types.Level {
	levels = append(levels, level)
	sort.Slice(levels, func(i, j int) bool {
		if desc {
			return levels[i].Price.GreaterThan(levels[j].Price)
		}
		return levels[i].Price.LessThan(levels[j].Price)
	})
	return levels
}

func (ob *OrderBook) matchingCandidates(incoming *types.Order) []*types.Order {
	result := make([]*types.Order, 0, len(ob.orders))
	for _, resting := range ob.orders {
		if resting.Side == incoming.Side || !isOpen(resting) || !pricesCross(incoming, resting) {
			continue
		}
		result = append(result, resting)
	}

	sort.Slice(result, func(i, j int) bool {
		if !result[i].Price.Equal(result[j].Price) {
			if incoming.Side == types.Buy {
				return result[i].Price.LessThan(result[j].Price)
			}
			return result[i].Price.GreaterThan(result[j].Price)
		}
		if ob.orderSeq[result[i].ID] != ob.orderSeq[result[j].ID] {
			return ob.orderSeq[result[i].ID] < ob.orderSeq[result[j].ID]
		}
		if !result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].CreatedAt.Before(result[j].CreatedAt)
		}
		return result[i].ID < result[j].ID
	})
	return result
}

func pricesCross(incoming, resting *types.Order) bool {
	if incoming.Type == types.Market || resting.Type == types.Market {
		return true
	}
	if incoming.Side == types.Buy {
		return incoming.Price.GreaterThanOrEqual(resting.Price)
	}
	return incoming.Price.LessThanOrEqual(resting.Price)
}

func applyFill(order *types.Order, quantity decimal.Decimal, price decimal.Decimal, now time.Time) {
	order.FilledQty = order.FilledQty.Add(quantity)
	order.RemainingQty = order.RemainingQty.Sub(quantity)
	order.LeavesQty = order.RemainingQty
	order.CumQuoteQty = order.CumQuoteQty.Add(price.Mul(quantity))
	updateStatus(order)
	order.UpdatedAt = now
}

func updateStatus(order *types.Order) {
	switch {
	case order.RemainingQty.LessThanOrEqual(decimal.Zero) && order.FilledQty.GreaterThan(decimal.Zero):
		order.Status = types.Filled
	case order.FilledQty.GreaterThan(decimal.Zero):
		order.Status = types.PartiallyFilled
	default:
		order.Status = types.New
	}
}

func isOpen(order *types.Order) bool {
	return order != nil &&
		order.Status != types.Cancelled &&
		order.Status != types.Filled &&
		order.RemainingQty.GreaterThan(decimal.Zero)
}

func (ob *OrderBook) rebuildLevelsLocked() {
	bidLevels := make(map[string]*types.Level)
	askLevels := make(map[string]*types.Level)

	for _, order := range ob.orders {
		if !isOpen(order) {
			continue
		}
		levels := bidLevels
		if order.Side == types.Sell {
			levels = askLevels
		}
		key := order.Price.String()
		level := levels[key]
		if level == nil {
			level = &types.Level{Price: order.Price}
			levels[key] = level
		}
		level.Quantity = level.Quantity.Add(order.RemainingQty)
		level.Count++
	}

	ob.bids = sortedLevels(bidLevels, true, ob.config.MaxDepth)
	ob.asks = sortedLevels(askLevels, false, ob.config.MaxDepth)
}

func sortedLevels(levels map[string]*types.Level, desc bool, maxDepth int) []*types.Level {
	result := make([]*types.Level, 0, len(levels))
	for _, level := range levels {
		result = append(result, level)
	}
	sort.Slice(result, func(i, j int) bool {
		if desc {
			return result[i].Price.GreaterThan(result[j].Price)
		}
		return result[i].Price.LessThan(result[j].Price)
	})
	if maxDepth > 0 && len(result) > maxDepth {
		return result[:maxDepth]
	}
	return result
}
