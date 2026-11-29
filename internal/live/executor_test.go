package live

import (
	"context"
	"errors"
	"testing"

	"github.com/HyunTaek-Love/bitcoin-trader/internal/exchange"
	"github.com/HyunTaek-Love/bitcoin-trader/internal/strategy"
)

type fakeBroker struct {
	accounts      []exchange.Account
	buyCalls      int
	sellCalls     int
	buyAmount     string
	sellVolume    string
	order         *exchange.Order
	accountErr    error
	orderErr      error
	getOrderCalls int
	queriedOrder  *exchange.Order
	getOrderErr   error
}

func (f *fakeBroker) GetAccounts(context.Context) ([]exchange.Account, error) {
	return f.accounts, f.accountErr
}

func (f *fakeBroker) CreateMarketBuyOrder(
	_ context.Context, _, amount string,
) (*exchange.Order, error) {
	f.buyCalls++
	f.buyAmount = amount
	if f.orderErr != nil {
		return nil, f.orderErr
	}
	return f.order, nil
}

func (f *fakeBroker) CreateMarketSellOrder(
	_ context.Context, _, volume string,
) (*exchange.Order, error) {
	f.sellCalls++
	f.sellVolume = volume
	if f.orderErr != nil {
		return nil, f.orderErr
	}
	return f.order, nil
}

func (f *fakeBroker) GetOrder(
	_ context.Context,
	_ string,
) (*exchange.Order, error) {
	f.getOrderCalls++

	if f.getOrderErr != nil {
		return nil, f.getOrderErr
	}

	if f.queriedOrder != nil {
		return f.queriedOrder, nil
	}

	return f.order, nil
}

func testAccounts(krw, btc string) []exchange.Account {
	return []exchange.Account{
		{Currency: "KRW", Balance: krw, Locked: "0"},
		{Currency: "BTC", Balance: btc, Locked: "0"},
	}
}

func TestExecutorDryRunBuy(t *testing.T) {
	broker := &fakeBroker{
		accounts: testAccounts("100000", "0"),
	}

	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
		Enabled:      false,
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := executor.Execute(
		context.Background(), strategy.Buy, 90000000,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !result.DryRun || result.Executed {
		t.Fatalf("expected dry-run without execution: %+v", result)
	}
	if result.Side != "BUY" || result.AmountKRW != 10000 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if broker.buyCalls != 0 {
		t.Fatalf("dry-run sent a real order: calls=%d", broker.buyCalls)
	}
}

func TestExecutorLiveBuy(t *testing.T) {
	broker := &fakeBroker{
		accounts: testAccounts("100000", "0"),
		order: &exchange.Order{
			UUID:  "test-buy-uuid",
			State: "wait",
		},
		queriedOrder: &exchange.Order{
			UUID:            "test-buy-uuid",
			State:           "done",
			ExecutedVolume:  "0.0001",
			RemainingVolume: "0",
			PaidFee:         "5",
		},
	}

	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
		Enabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := executor.Execute(
		context.Background(), strategy.Buy, 90000000,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !result.Executed || result.DryRun {
		t.Fatalf("expected live order submission: %+v", result)
	}
	if result.OrderUUID != "test-buy-uuid" {
		t.Fatalf("unexpected order UUID: %s", result.OrderUUID)
	}
	if broker.buyCalls != 1 || broker.buyAmount != "10000" {
		t.Fatalf("unexpected buy request: calls=%d amount=%s",
			broker.buyCalls, broker.buyAmount)
	}
	if broker.getOrderCalls != 1 {
		t.Fatalf(
			"expected one order status request, got %d",
			broker.getOrderCalls,
		)
	}

	if result.OrderState != "done" {
		t.Fatalf("expected done state, got %s", result.OrderState)
	}

	if result.ExecutedVolume != "0.0001" {
		t.Fatalf(
			"unexpected executed volume: %s",
			result.ExecutedVolume,
		)
	}

	if result.PaidFee != "5" {
		t.Fatalf("unexpected paid fee: %s", result.PaidFee)
	}
}

func TestExecutorSellRespectsMaximumOrder(t *testing.T) {
	broker := &fakeBroker{
		accounts: testAccounts("0", "0.01"),
		order: &exchange.Order{
			UUID:  "test-sell-uuid",
			State: "wait",
		},
	}

	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
		Enabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := executor.Execute(
		context.Background(), strategy.Sell, 100000000,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !result.Executed {
		t.Fatalf("expected sell order: %+v", result)
	}
	if result.VolumeBTC != 0.0001 {
		t.Fatalf("expected capped volume 0.0001, got %.8f", result.VolumeBTC)
	}
	if broker.sellCalls != 1 || broker.sellVolume != "0.00010000" {
		t.Fatalf("unexpected sell request: calls=%d volume=%s",
			broker.sellCalls, broker.sellVolume)
	}
}

func TestExecutorBlocksBuyWhenBTCAlreadyExists(t *testing.T) {
	broker := &fakeBroker{
		accounts: testAccounts("100000", "0.001"),
	}

	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
		Enabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := executor.Execute(
		context.Background(), strategy.Buy, 90000000,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Executed || broker.buyCalls != 0 {
		t.Fatal("BUY should be blocked while BTC position exists")
	}
}

func TestExecutorBlocksBuyWithInsufficientKRW(t *testing.T) {
	broker := &fakeBroker{
		accounts: testAccounts("9000", "0"),
	}

	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
		Enabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := executor.Execute(
		context.Background(), strategy.Buy, 90000000,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Executed || broker.buyCalls != 0 {
		t.Fatal("BUY should be blocked with insufficient KRW")
	}
}

func TestExecutorHoldDoesNotQueryOrOrder(t *testing.T) {
	broker := &fakeBroker{}

	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
		Enabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	result, err := executor.Execute(
		context.Background(), strategy.Hold, 0,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Executed || broker.buyCalls != 0 || broker.sellCalls != 0 {
		t.Fatal("HOLD must not send an order")
	}
}

func TestExecutorReturnsAccountError(t *testing.T) {
	broker := &fakeBroker{
		accountErr: errors.New("account API unavailable"),
	}

	executor, err := NewExecutor(broker, Config{
		Market:       "KRW-BTC",
		BuyAmountKRW: 10000,
		MaxOrderKRW:  10000,
		Enabled:      true,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = executor.Execute(
		context.Background(), strategy.Buy, 90000000,
	)
	if err == nil {
		t.Fatal("expected account error")
	}
}
