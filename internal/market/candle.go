package market

import (
	"fmt"
	"math"
	"time"
)

// Candle represents an OHLCV candlestick.
type Candle struct {
	Market      string
	Time        time.Time
	Open        float64
	High        float64
	Low         float64
	Close       float64
	Volume      float64
	TradeAmount float64
}

// Validate checks whether the candle contains valid market data.
func (c Candle) Validate() error {
	if c.Market == "" {
		return fmt.Errorf("market must not be empty")
	}

	if c.Time.IsZero() {
		return fmt.Errorf("candle time must not be zero")
	}

	prices := []struct {
		name  string
		value float64
	}{
		{"open", c.Open},
		{"high", c.High},
		{"low", c.Low},
		{"close", c.Close},
	}

	for _, price := range prices {
		if price.value <= 0 ||
			math.IsNaN(price.value) ||
			math.IsInf(price.value, 0) {
			return fmt.Errorf("invalid %s price: %v", price.name, price.value)
		}
	}

	if c.High < c.Low {
		return fmt.Errorf("high price is lower than low price")
	}

	if c.High < c.Open || c.High < c.Close {
		return fmt.Errorf("high price is lower than open or close")
	}

	if c.Low > c.Open || c.Low > c.Close {
		return fmt.Errorf("low price is higher than open or close")
	}

	volumes := []struct {
		name  string
		value float64
	}{
		{"volume", c.Volume},
		{"trade amount", c.TradeAmount},
	}

	for _, item := range volumes {
		if item.value < 0 ||
			math.IsNaN(item.value) ||
			math.IsInf(item.value, 0) {
			return fmt.Errorf("invalid %s: %v", item.name, item.value)
		}
	}

	return nil
}

// IsClosed checks whether the candle interval has ended.
func (c Candle) IsClosed(unit int, now time.Time) bool {
	return !c.Time.Add(time.Duration(unit) * time.Minute).After(now)
}
