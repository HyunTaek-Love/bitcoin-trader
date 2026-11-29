package market

import (
	"testing"
	"time"
)

func TestCandleValidate(t *testing.T) {
	valid := Candle{
		Market:      "KRW-BTC",
		Time:        time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		Open:        100000000,
		High:        101000000,
		Low:         99000000,
		Close:       100500000,
		Volume:      1.5,
		TradeAmount: 150000000,
	}

	tests := []struct {
		name    string
		modify  func(*Candle)
		wantErr bool
	}{
		{
			name: "valid candle",
		},
		{
			name: "invalid open",
			modify: func(c *Candle) {
				c.Open = 0
			},
			wantErr: true,
		},
		{
			name: "high lower than close",
			modify: func(c *Candle) {
				c.High = 100000000
			},
			wantErr: true,
		},
		{
			name: "low higher than open",
			modify: func(c *Candle) {
				c.Low = 100500000
			},
			wantErr: true,
		},
		{
			name: "negative volume",
			modify: func(c *Candle) {
				c.Volume = -1
			},
			wantErr: true,
		},
		{
			name: "negative trade amount",
			modify: func(c *Candle) {
				c.TradeAmount = -1
			},
			wantErr: true,
		},
		{
			name: "empty market",
			modify: func(c *Candle) {
				c.Market = ""
			},
			wantErr: true,
		},
		{
			name: "zero time",
			modify: func(c *Candle) {
				c.Time = time.Time{}
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candle := valid

			if tt.modify != nil {
				tt.modify(&candle)
			}

			err := candle.Validate()

			if tt.wantErr && err == nil {
				t.Fatal("expected validation error")
			}

			if !tt.wantErr && err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}
