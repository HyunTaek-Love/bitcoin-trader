package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/HyunTaek-Love/bitcoin-trader/internal/exchange"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/live"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/market"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/storage"
)

const (
	marketCode  = "KRW-BTC"
	candleUnit  = 5
	candleCount = 200
)

func main() {
	buyAmount := flag.Float64(
		"buy-amount",
		10000,
		"planned buy amount in KRW",
	)

	maxOrder := flag.Float64(
		"max-order",
		10000,
		"maximum order value in KRW",
	)

	flag.Parse()

	ctx, cancel := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer cancel()

	if err := run(ctx, *buyAmount, *maxOrder); err != nil {
		log.Printf("Live trader stopped with error: %v", err)
		os.Exit(1)
	}

	fmt.Println("Live trader stopped.")
}

func run(
	ctx context.Context,
	buyAmount float64,
	maxOrder float64,
) error {
	accessKey := os.Getenv("UPBIT_ACCESS_KEY")
	secretKey := os.Getenv("UPBIT_SECRET_KEY")

	privateClient, err := exchange.NewUpbitPrivateClient(
		accessKey,
		secretKey,
	)
	if err != nil {
		return fmt.Errorf("create private client: %w", err)
	}

	store, err := storage.OpenSQLite(
		ctx,
		"data/trader.db",
	)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer store.Close()

	fmt.Println("================================")
	fmt.Println("        LIVE TRADING")
	fmt.Println("================================")
	fmt.Printf("Market       : %s\n", marketCode)
	fmt.Printf("Interval     : %d minutes\n", candleUnit)
	fmt.Printf("Buy Amount   : %.0f KRW\n", buyAmount)
	fmt.Printf("Max Order    : %.0f KRW\n", maxOrder)
	fmt.Println("Order Mode   : DRY-RUN")
	fmt.Println("Real Orders  : DISABLED")
	fmt.Println("================================")

	// Verify account authentication and display balances.
	accounts, err := privateClient.GetAccounts(ctx)
	if err != nil {
		return fmt.Errorf("get account balances: %w", err)
	}

	fmt.Println("[ACCOUNT] Upbit account connected")

	for _, account := range accounts {
		if account.Currency == "KRW" ||
			account.Currency == "BTC" {
			fmt.Printf(
				"[BALANCE] %s | Balance=%s | Locked=%s\n",
				account.Currency,
				account.Balance,
				account.Locked,
			)
		}
	}

	executor, err := live.NewExecutor(
		privateClient,
		live.Config{
			Market:       marketCode,
			BuyAmountKRW: buyAmount,
			MaxOrderKRW:  maxOrder,
			Enabled:      false,
		},
	)
	if err != nil {
		return fmt.Errorf("create executor: %w", err)
	}

	processor, err := live.NewStreamProcessor(
		store,
		executor,
		marketCode,
		candleUnit,
	)
	if err != nil {
		return fmt.Errorf("create stream processor: %w", err)
	}

	restClient := exchange.NewUpbitClient()
	wsClient := exchange.NewUpbitWebSocketClient()

	retryDelay := 5 * time.Second

	for {
		if ctx.Err() != nil {
			return nil
		}

		if err := syncHistoricalCandles(
			ctx,
			restClient,
			store,
		); err != nil {
			if ctx.Err() != nil {
				return nil
			}

			log.Printf("[RECOVERY] Historical sync failed: %v", err)
			log.Printf("[RETRY] Retrying in %v", retryDelay)

			if !wait(ctx, retryDelay) {
				return nil
			}

			retryDelay = nextRetryDelay(retryDelay)
			continue
		}

		if err := processor.Restore(ctx); err != nil {
			return fmt.Errorf("restore stream processor: %w", err)
		}

		fmt.Println("[WEBSOCKET] Connecting...")

		receivedMessage := false

		err := wsClient.StreamMinuteCandles(
			ctx,
			marketCode,
			candleUnit,
			func(candle market.Candle) error {
				receivedMessage = true

				result, err := processor.HandleCandle(
					ctx,
					candle,
				)
				if err != nil {
					return err
				}

				if result == nil {
					return nil
				}

				log.Printf(
					"[SIGNAL] Action=%s | Reason=%s",
					result.Evaluation.Action,
					result.Evaluation.Reason,
				)

				if result.Execution != nil {
					execution := result.Execution

					log.Printf(
						"[ORDER PLAN] Side=%s | Amount=%.0f KRW | Volume=%.8f BTC | DryRun=%t | Reason=%s",
						execution.Side,
						execution.AmountKRW,
						execution.VolumeBTC,
						execution.DryRun,
						execution.Reason,
					)

					if execution.Executed {
						log.Printf(
							"[ORDER] UUID=%s | State=%s | Executed=%s BTC | Remaining=%s BTC | Fee=%s KRW",
							execution.OrderUUID,
							execution.OrderState,
							execution.ExecutedVolume,
							execution.RemainingVolume,
							execution.PaidFee,
						)

						if execution.StatusCheckError != "" {
							log.Printf(
								"[ORDER] Status check failed: %s",
								execution.StatusCheckError,
							)
						}
					}
				}

				return nil
			},
		)

		if ctx.Err() != nil {
			return nil
		}

		if err == nil {
			err = fmt.Errorf("websocket stopped unexpectedly")
		}

		log.Printf("[WEBSOCKET] Connection lost: %v", err)

		if receivedMessage {
			retryDelay = 5 * time.Second
		}

		log.Printf("[RETRY] Reconnecting in %v", retryDelay)

		if !wait(ctx, retryDelay) {
			return nil
		}

		retryDelay = nextRetryDelay(retryDelay)
	}
}

func syncHistoricalCandles(
	ctx context.Context,
	client *exchange.UpbitClient,
	store *storage.SQLiteStore,
) error {
	fmt.Println("[REST] Synchronizing historical candles...")

	restCtx, cancel := context.WithTimeout(
		ctx,
		15*time.Second,
	)
	defer cancel()

	candles, err := client.GetMinuteCandles(
		restCtx,
		marketCode,
		candleUnit,
		candleCount,
	)
	if err != nil {
		return fmt.Errorf("fetch historical candles: %w", err)
	}

	savedCount, err := store.SaveCandles(
		ctx,
		candleUnit,
		candles,
	)
	if err != nil {
		return fmt.Errorf("save historical candles: %w", err)
	}

	fmt.Printf(
		"[REST] Synchronized %d candles\n",
		savedCount,
	)

	return nil
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func nextRetryDelay(current time.Duration) time.Duration {
	next := current * 2

	if next > 60*time.Second {
		next = 60 * time.Second
	}

	return next
}
