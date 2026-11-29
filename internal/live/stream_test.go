package live

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/HyunTaek-Love/bitcoin-trader/internal/market"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/storage"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/strategy"
)

func TestStreamProcessorEvaluatesNewCandle(t *testing.T) {
	ctx := context.Background()

	store, err := storage.OpenSQLite(
		ctx,
		filepath.Join(t.TempDir(), "trader.db"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	history := make([]market.Candle, strategy.MinimumCandles)
	for i := range history {
		history[i] = market.Candle{
			Market:      "KRW-BTC",
			Time:        start.Add(time.Duration(i*5) * time.Minute),
			Open:        100000000,
			High:        101000000,
			Low:         99000000,
			Close:       100000000,
			Volume:      1,
			TradeAmount: 100000000,
		}
	}

	if _, err := store.SaveCandles(ctx, 5, history); err != nil {
		t.Fatal(err)
	}

	broker := &fakeBroker{}
	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
		Enabled:      false,
	})
	if err != nil {
		t.Fatal(err)
	}

	processor, err := NewStreamProcessor(
		store,
		executor,
		"KRW-BTC",
		5,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := processor.Restore(ctx); err != nil {
		t.Fatal(err)
	}

	next := market.Candle{
		Market:      "KRW-BTC",
		Time:        history[len(history)-1].Time.Add(5 * time.Minute),
		Open:        100000000,
		High:        101000000,
		Low:         99000000,
		Close:       100000000,
		Volume:      1,
		TradeAmount: 100000000,
	}

	result, err := processor.HandleCandle(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	if result == nil {
		t.Fatal("expected strategy evaluation")
	}
	if result.Evaluation.Action != strategy.Hold {
		t.Fatalf("expected HOLD, got %s", result.Evaluation.Action)
	}
	if result.Execution == nil {
		t.Fatal("expected execution result")
	}
	if result.Execution.Executed {
		t.Fatal("dry-run must not execute a real order")
	}
	if broker.buyCalls != 0 || broker.sellCalls != 0 {
		t.Fatal("no real order should be sent")
	}
}

func TestStreamProcessorPersistsSameCandleUpdates(t *testing.T) {
	ctx := context.Background()

	store, err := storage.OpenSQLite(
		ctx,
		filepath.Join(t.TempDir(), "trader.db"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	history := make([]market.Candle, strategy.MinimumCandles)
	for i := range history {
		history[i] = market.Candle{
			Market:      "KRW-BTC",
			Time:        start.Add(time.Duration(i*5) * time.Minute),
			Open:        100000000,
			High:        101000000,
			Low:         99000000,
			Close:       100000000,
			Volume:      1,
			TradeAmount: 100000000,
		}
	}

	if _, err := store.SaveCandles(ctx, 5, history); err != nil {
		t.Fatal(err)
	}

	broker := &fakeBroker{}
	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
	})
	if err != nil {
		t.Fatal(err)
	}

	processor, err := NewStreamProcessor(
		store,
		executor,
		"KRW-BTC",
		5,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := processor.Restore(ctx); err != nil {
		t.Fatal(err)
	}

	next := market.Candle{
		Market:      "KRW-BTC",
		Time:        history[len(history)-1].Time.Add(5 * time.Minute),
		Open:        100000000,
		High:        101000000,
		Low:         99000000,
		Close:       100000000,
		Volume:      1,
		TradeAmount: 100000000,
	}

	if _, err := processor.HandleCandle(ctx, next); err != nil {
		t.Fatal(err)
	}

	// Update the same candle with a newer closing price.
	next.Close = 100100000
	next.High = 101000000

	result, err := processor.HandleCandle(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	if result != nil {
		t.Fatal("same candle update must not trigger another evaluation")
	}

	saved, err := store.GetCandles(ctx, "KRW-BTC", 5, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 1 {
		t.Fatalf("expected one candle, got %d", len(saved))
	}
	if saved[0].Close != 100100000 {
		t.Fatalf("same-candle update was not persisted: %.0f", saved[0].Close)
	}
}

func TestStreamProcessorSkipsMissedInterval(t *testing.T) {
	ctx := context.Background()

	store, err := storage.OpenSQLite(
		ctx,
		filepath.Join(t.TempDir(), "trader.db"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	history := make([]market.Candle, strategy.MinimumCandles)
	for i := range history {
		history[i] = market.Candle{
			Market:      "KRW-BTC",
			Time:        start.Add(time.Duration(i*5) * time.Minute),
			Open:        100000000,
			High:        101000000,
			Low:         99000000,
			Close:       100000000,
			Volume:      1,
			TradeAmount: 100000000,
		}
	}

	if _, err := store.SaveCandles(ctx, 5, history); err != nil {
		t.Fatal(err)
	}

	broker := &fakeBroker{}
	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
	})
	if err != nil {
		t.Fatal(err)
	}

	processor, err := NewStreamProcessor(
		store,
		executor,
		"KRW-BTC",
		5,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := processor.Restore(ctx); err != nil {
		t.Fatal(err)
	}

	missed := market.Candle{
		Market:      "KRW-BTC",
		Time:        history[len(history)-1].Time.Add(10 * time.Minute),
		Open:        100000000,
		High:        101000000,
		Low:         99000000,
		Close:       100000000,
		Volume:      1,
		TradeAmount: 100000000,
	}

	result, err := processor.HandleCandle(ctx, missed)
	if err != nil {
		t.Fatal(err)
	}
	if result != nil {
		t.Fatal("must skip evaluation after a missed interval")
	}
}
