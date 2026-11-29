package exchange

import (
	"testing"
	"time"
)

func TestParseWebSocketCandle(t *testing.T) {
	tests := []struct {
		name    string
		input   candleWebSocketResponse
		wantErr bool
	}{
		{
			name: "valid candle",
			input: candleWebSocketResponse{
				Code:          "KRW-BTC",
				CandleTimeUTC: "2026-01-01T00:00:00",
				OpeningPrice:  100000000,
				HighPrice:     101000000,
				LowPrice:      99000000,
				TradePrice:    100500000,
				TradeVolume:   1.5,
				TradeAmount:   150000000,
			},
		},
		{
			name: "invalid price",
			input: candleWebSocketResponse{
				Code:          "KRW-BTC",
				CandleTimeUTC: "2026-01-01T00:00:00",
				OpeningPrice:  100000000,
				HighPrice:     99000000,
				LowPrice:      98000000,
				TradePrice:    100500000,
				TradeVolume:   1.5,
			},
			wantErr: true,
		},
		{
			name: "invalid candle time",
			input: candleWebSocketResponse{
				Code:          "KRW-BTC",
				CandleTimeUTC: "invalid-time",
				OpeningPrice:  100000000,
				HighPrice:     101000000,
				LowPrice:      99000000,
				TradePrice:    100500000,
			},
			wantErr: true,
		},
		{
			name: "empty market",
			input: candleWebSocketResponse{
				CandleTimeUTC: "2026-01-01T00:00:00",
				OpeningPrice:  100000000,
				HighPrice:     101000000,
				LowPrice:      99000000,
				TradePrice:    100500000,
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			candle, err := parseWebSocketCandle(tt.input)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if candle.Market != "KRW-BTC" {
				t.Errorf("unexpected market: %s", candle.Market)
			}

			expectedTime := time.Date(
				2026, 1, 1, 0, 0, 0, 0, time.UTC,
			)

			if !candle.Time.Equal(expectedTime) {
				t.Errorf("unexpected time: %s", candle.Time)
			}
		})
	}
}
