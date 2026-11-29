package live

import (
	"context"
	"fmt"
	"math"
	"strconv"

	"github.com/HyunTaek-Love/bitcoin-trader/internal/exchange"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/strategy"
)

const MinimumOrderKRW = 5000

type Broker interface {
	GetAccounts(ctx context.Context) ([]exchange.Account, error)
	CreateMarketBuyOrder(ctx context.Context, market, amount string) (*exchange.Order, error)
	CreateMarketSellOrder(ctx context.Context, market, volume string) (*exchange.Order, error)
	GetOrder(ctx context.Context, orderUUID string) (*exchange.Order, error)
}

type Config struct {
	Market       string
	BuyAmountKRW float64
	MaxOrderKRW  float64
	Enabled      bool
}

type ExecutionResult struct {
	Action           strategy.Action
	Executed         bool
	DryRun           bool
	Market           string
	Side             string
	AmountKRW        float64
	VolumeBTC        float64
	OrderUUID        string
	OrderState       string
	ExecutedVolume   string
	RemainingVolume  string
	PaidFee          string
	StatusCheckError string
	Reason           string
}

type Executor struct {
	broker Broker
	config Config
}

func NewExecutor(broker Broker, config Config) (*Executor, error) {
	if broker == nil {
		return nil, fmt.Errorf("broker must not be nil")
	}
	if config.Market != "KRW-BTC" {
		return nil, fmt.Errorf("unsupported market: %s", config.Market)
	}
	if !isPositiveFinite(config.BuyAmountKRW) ||
		!isPositiveFinite(config.MaxOrderKRW) {
		return nil, fmt.Errorf("order amounts must be positive finite numbers")
	}
	if config.BuyAmountKRW < MinimumOrderKRW ||
		config.MaxOrderKRW < MinimumOrderKRW {
		return nil, fmt.Errorf("order amounts must be at least %d KRW", MinimumOrderKRW)
	}
	if config.BuyAmountKRW > config.MaxOrderKRW {
		return nil, fmt.Errorf("buy amount cannot exceed max order amount")
	}

	return &Executor{broker: broker, config: config}, nil
}

// Execute processes one strategy signal.
// When Enabled is false, it returns the intended order without sending it.
func (e *Executor) Execute(
	ctx context.Context,
	action strategy.Action,
	referencePrice float64,
) (*ExecutionResult, error) {
	result := &ExecutionResult{
		Action: action,
		Market: e.config.Market,
	}

	if action == strategy.Hold {
		result.Reason = "HOLD signal: no order required"
		return result, nil
	}
	if action != strategy.Buy && action != strategy.Sell {
		return nil, fmt.Errorf("unsupported strategy action: %s", action)
	}
	if !isPositiveFinite(referencePrice) {
		return nil, fmt.Errorf("reference price must be positive and finite")
	}

	result.DryRun = !e.config.Enabled

	accounts, err := e.broker.GetAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("get account balances: %w", err)
	}

	krw, err := availableBalance(accounts, "KRW")
	if err != nil {
		return nil, err
	}
	btc, err := availableBalance(accounts, "BTC")
	if err != nil {
		return nil, err
	}

	switch action {
	case strategy.Buy:
		if btc > 0 {
			result.Reason = "BUY blocked: BTC position already exists"
			return result, nil
		}

		amount := math.Min(e.config.BuyAmountKRW, e.config.MaxOrderKRW)
		if krw < amount {
			result.Reason = fmt.Sprintf(
				"BUY blocked: insufficient available KRW (available=%.0f required=%.0f)",
				krw, amount,
			)
			return result, nil
		}

		result.Side = "BUY"
		result.AmountKRW = amount

		if !e.config.Enabled {
			result.Reason = "DRY-RUN: market buy order not sent"
			return result, nil
		}

		order, err := e.broker.CreateMarketBuyOrder(
			ctx, e.config.Market, strconv.FormatFloat(amount, 'f', 0, 64),
		)
		if err != nil {
			return nil, fmt.Errorf("create market buy order: %w", err)
		}
		if order == nil || order.UUID == "" {
			return nil, fmt.Errorf("buy order response did not contain an order UUID")
		}

		result.Executed = true
		result.OrderUUID = order.UUID
		result.OrderState = order.State
		result.Reason = "Market buy order submitted"

		e.refreshOrderStatus(ctx, result)

	case strategy.Sell:
		if btc <= 0 {
			result.Reason = "SELL blocked: no available BTC position"
			return result, nil
		}

		maxVolume := e.config.MaxOrderKRW / referencePrice
		volume := math.Min(btc, maxVolume)
		amount := volume * referencePrice

		if amount < MinimumOrderKRW {
			result.Reason = fmt.Sprintf(
				"SELL blocked: estimated order value below minimum (%.0f KRW)",
				amount,
			)
			return result, nil
		}

		result.Side = "SELL"
		result.AmountKRW = amount
		result.VolumeBTC = volume

		if !e.config.Enabled {
			result.Reason = "DRY-RUN: market sell order not sent"
			return result, nil
		}

		order, err := e.broker.CreateMarketSellOrder(
			ctx, e.config.Market, strconv.FormatFloat(volume, 'f', 8, 64),
		)
		if err != nil {
			return nil, fmt.Errorf("create market sell order: %w", err)
		}
		if order == nil || order.UUID == "" {
			return nil, fmt.Errorf("sell order response did not contain an order UUID")
		}

		result.Executed = true
		result.OrderUUID = order.UUID
		result.OrderState = order.State
		result.Reason = "Market sell order submitted"

		e.refreshOrderStatus(ctx, result)
	}

	return result, nil
}

func availableBalance(accounts []exchange.Account, currency string) (float64, error) {
	for _, account := range accounts {
		if account.Currency != currency {
			continue
		}

		balance, err := strconv.ParseFloat(account.Balance, 64)
		if err != nil || !isNonNegativeFinite(balance) {
			return 0, fmt.Errorf("invalid %s balance returned by exchange", currency)
		}

		locked, err := strconv.ParseFloat(account.Locked, 64)
		if err != nil || !isNonNegativeFinite(locked) {
			return 0, fmt.Errorf("invalid %s locked balance returned by exchange", currency)
		}

		available := balance - locked
		if available < 0 {
			return 0, fmt.Errorf("invalid %s balance: locked exceeds total", currency)
		}
		return available, nil
	}

	return 0, nil
}

func isPositiveFinite(value float64) bool {
	return value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func isNonNegativeFinite(value float64) bool {
	return value >= 0 && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func (e *Executor) refreshOrderStatus(
	ctx context.Context,
	result *ExecutionResult,
) {
	order, err := e.broker.GetOrder(ctx, result.OrderUUID)
	if err != nil {
		result.StatusCheckError = err.Error()
		return
	}

	if order == nil {
		result.StatusCheckError = "empty order status response"
		return
	}

	result.OrderState = order.State
	result.ExecutedVolume = order.ExecutedVolume
	result.RemainingVolume = order.RemainingVolume
	result.PaidFee = order.PaidFee
}
