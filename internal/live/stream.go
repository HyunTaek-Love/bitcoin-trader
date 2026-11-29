package live

import (
	"context"
	"fmt"
	"time"

	"github.com/HyunTaek-Love/bitcoin-trader/internal/market"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/storage"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/strategy"
)

type StreamProcessor struct {
	store    *storage.SQLiteStore
	executor *Executor
	market   string
	unit     int

	initialized       bool
	currentCandleTime time.Time
}

type StreamResult struct {
	Evaluation strategy.Result
	Execution  *ExecutionResult
}

func NewStreamProcessor(
	store *storage.SQLiteStore,
	executor *Executor,
	marketCode string,
	unit int,
) (*StreamProcessor, error) {
	if store == nil {
		return nil, fmt.Errorf("storage must not be nil")
	}
	if executor == nil {
		return nil, fmt.Errorf("executor must not be nil")
	}
	if marketCode == "" || unit <= 0 {
		return nil, fmt.Errorf("invalid market or candle unit")
	}

	return &StreamProcessor{
		store:    store,
		executor: executor,
		market:   marketCode,
		unit:     unit,
	}, nil
}

// Restore resumes from the latest candle already stored in SQLite.
func (p *StreamProcessor) Restore(ctx context.Context) error {
	candles, err := p.store.GetCandles(
		ctx,
		p.market,
		p.unit,
		1,
	)
	if err != nil {
		return fmt.Errorf("load latest candle: %w", err)
	}

	if len(candles) == 0 {
		p.initialized = false
		p.currentCandleTime = time.Time{}
		return nil
	}

	p.currentCandleTime = candles[len(candles)-1].Time
	p.initialized = true

	return nil
}

// HandleCandle evaluates a signal when a new candle starts.
func (p *StreamProcessor) HandleCandle(
	ctx context.Context,
	candle market.Candle,
) (*StreamResult, error) {
	if candle.Market != p.market {
		return nil, fmt.Errorf(
			"market mismatch: expected=%s actual=%s",
			p.market,
			candle.Market,
		)
	}

	if err := candle.Validate(); err != nil {
		return nil, fmt.Errorf("invalid realtime candle: %w", err)
	}

	// Ignore only older candle messages.
	if p.initialized && candle.Time.Before(p.currentCandleTime) {
		return nil, nil
	}

	// Persist every update, including updates to the current candle.
	if _, err := p.store.SaveCandles(
		ctx,
		p.unit,
		[]market.Candle{candle},
	); err != nil {
		return nil, fmt.Errorf("save realtime candle: %w", err)
	}

	// First message establishes the current candle.
	if !p.initialized {
		p.currentCandleTime = candle.Time
		p.initialized = true
		return nil, nil
	}

	// Same candle: update storage but do not evaluate yet.
	if candle.Time.Equal(p.currentCandleTime) {
		return nil, nil
	}

	previousTime := p.currentCandleTime

	p.currentCandleTime = candle.Time

	// Do not trade when one or more candle intervals were missed.
	expectedInterval := time.Duration(p.unit) * time.Minute
	if candle.Time.Sub(previousTime) != expectedInterval {
		return nil, nil
	}

	history, err := p.store.GetCandles(
		ctx,
		p.market,
		p.unit,
		strategy.MinimumCandles+1,
	)
	if err != nil {
		return nil, fmt.Errorf("load candle history: %w", err)
	}

	completed := make([]market.Candle, 0, len(history))
	for _, item := range history {
		if item.Time.Before(candle.Time) {
			completed = append(completed, item)
		}
	}

	if len(completed) < strategy.MinimumCandles {
		return nil, nil
	}

	evaluation, err := strategy.Evaluate(completed)
	if err != nil {
		return nil, fmt.Errorf("evaluate strategy: %w", err)
	}

	execution, err := p.executor.Execute(
		ctx,
		evaluation.Action,
		candle.Open,
	)
	if err != nil {
		return nil, fmt.Errorf("execute live signal: %w", err)
	}

	return &StreamResult{
		Evaluation: evaluation,
		Execution:  execution,
	}, nil
}
