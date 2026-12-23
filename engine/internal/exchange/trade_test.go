package exchange

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/johnson407/trading-bot/engine/internal/decimal"
)

func TestBinanceOrderTradesMapsTradeFieldsAndFeeAssets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v3/myTrades" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		query := r.URL.Query()
		if query.Get("symbol") != "BTCUSDT" || query.Get("orderId") != "42" || query.Get("signature") == "" {
			t.Errorf("query = %v", query)
		}
		if r.Header.Get("X-MBX-APIKEY") != "test-key" {
			t.Error("missing API key header")
		}

		_, _ = w.Write([]byte(`[
			{"id":101,"orderId":42,"price":"47042.06","qty":"0.0002","commission":"0.0000002","commissionAsset":"BTC","time":1700000000000,"isBuyer":true},
			{"id":102,"orderId":42,"price":"47042.06","qty":"0.0001","commission":"0","commissionAsset":"USDT","time":1700000001000,"isBuyer":false}
		]`))
	}))
	t.Cleanup(server.Close)

	client, err := NewBinance(binanceTestCredential(), BinanceOptions{BaseURL: server.URL, HTTPClient: server.Client()})
	if err != nil {
		t.Fatalf("NewBinance: %v", err)
	}

	trades, err := client.OrderTrades(context.Background(), "BTC/USDT", "42")
	if err != nil {
		t.Fatalf("OrderTrades: %v", err)
	}
	if len(trades) != 2 {
		t.Fatalf("trades = %d, want 2", len(trades))
	}

	first := trades[0]
	if first.TradeID != "101" || first.OrderID != "42" || first.Side != SideBuy {
		t.Fatalf("first trade identity = %+v", first)
	}
	if !first.Price.Equals(decimal.MustParse("47042.06")) || !first.Quantity.Equals(decimal.MustParse("0.0002")) {
		t.Fatalf("first trade price/qty = %s/%s", first.Price, first.Quantity)
	}
	if first.Fee == nil || !first.Fee.Equals(decimal.MustParse("0.0000002")) || first.FeeCurrency != "BTC" {
		t.Fatalf("first trade fee = %v %q", first.Fee, first.FeeCurrency)
	}
	if !first.TradedAt.Equal(time.UnixMilli(1700000000000).UTC()) {
		t.Fatalf("first trade time = %s", first.TradedAt)
	}

	second := trades[1]
	if second.Side != SideSell {
		t.Fatalf("second trade side = %s, want sell", second.Side)
	}
	if second.Fee == nil || !second.Fee.IsZero() || second.FeeCurrency != "USDT" {
		t.Fatalf("second trade fee = %v %q, want explicit zero USDT", second.Fee, second.FeeCurrency)
	}
}

func TestBinanceOrderTradesAllowsEmptyListAndMissingFeeAsset(t *testing.T) {
	responses := []string{
		`[]`,
		`[{"id":7,"orderId":3,"price":"100","qty":"1","commission":"0.1","time":1700000000000,"isBuyer":true}]`,
	}
	index := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(responses[index]))
		index++
	}))
	t.Cleanup(server.Close)

	client, err := NewBinance(binanceTestCredential(), BinanceOptions{BaseURL: server.URL, HTTPClient: server.Client()})
	if err != nil {
		t.Fatalf("NewBinance: %v", err)
	}

	empty, err := client.OrderTrades(context.Background(), "BTC/USDT", "1")
	if err != nil {
		t.Fatalf("empty OrderTrades: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("empty trades = %d, want 0", len(empty))
	}

	trades, err := client.OrderTrades(context.Background(), "BTC/USDT", "3")
	if err != nil {
		t.Fatalf("missing asset OrderTrades: %v", err)
	}
	if len(trades) != 1 || trades[0].Fee == nil || trades[0].FeeCurrency != "" {
		t.Fatalf("missing asset trade = %+v", trades)
	}
}

func TestBinanceOrderTradesPaginatesBeyondOnePage(t *testing.T) {
	var first strings.Builder
	first.WriteByte('[')
	for i := 1; i <= 1000; i++ {
		if i > 1 {
			first.WriteByte(',')
		}
		fmt.Fprintf(&first, `{"id":%d,"orderId":3,"price":"100","qty":"0.001","commission":"0","commissionAsset":"USDT","isBuyer":true}`, i)
	}
	first.WriteByte(']')
	second := `[{"id":1001,"orderId":3,"price":"100","qty":"0.001","commission":"0","commissionAsset":"USDT","isBuyer":true}]`

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		query := r.URL.Query()
		if query.Get("orderId") != "3" || query.Get("limit") != "1000" {
			t.Errorf("query = %v", query)
		}
		switch query.Get("fromId") {
		case "":
			_, _ = w.Write([]byte(first.String()))
		case "1001":
			_, _ = w.Write([]byte(second))
		default:
			t.Errorf("unexpected fromId = %q", query.Get("fromId"))
			http.Error(w, "unexpected page", http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)

	client, err := NewBinance(binanceTestCredential(), BinanceOptions{BaseURL: server.URL, HTTPClient: server.Client()})
	if err != nil {
		t.Fatalf("NewBinance: %v", err)
	}
	trades, err := client.OrderTrades(context.Background(), "BTC/USDT", "3")
	if err != nil {
		t.Fatalf("OrderTrades: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
	if len(trades) != 1001 || trades[0].TradeID != "1" || trades[1000].TradeID != "1001" {
		t.Fatalf("trades = %d first=%q last=%q, want 1001 trades 1..1001", len(trades), trades[0].TradeID, trades[len(trades)-1].TradeID)
	}
}

func TestBinanceOrderTradesRejectsMalformedPayload(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "unparseable price", body: `[{"id":1,"orderId":3,"price":"not-a-number","qty":"1","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
		{name: "missing trade id", body: `[{"orderId":3,"price":"100","qty":"1","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
		{name: "missing order id", body: `[{"id":1,"price":"100","qty":"1","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
		{name: "mismatched order id", body: `[{"id":1,"orderId":4,"price":"100","qty":"1","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
		{name: "missing price", body: `[{"id":1,"orderId":3,"qty":"1","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
		{name: "zero price", body: `[{"id":1,"orderId":3,"price":"0","qty":"1","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
		{name: "missing quantity", body: `[{"id":1,"orderId":3,"price":"100","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
		{name: "zero quantity", body: `[{"id":1,"orderId":3,"price":"100","qty":"0","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
		{name: "missing buyer flag", body: `[{"id":1,"orderId":3,"price":"100","qty":"1","commission":"0.1","commissionAsset":"BTC"}]`},
		{name: "duplicate trade id", body: `[{"id":1,"orderId":3,"price":"100","qty":"1","commission":"0.1","commissionAsset":"BTC","isBuyer":true},{"id":1,"orderId":3,"price":"100","qty":"1","commission":"0.1","commissionAsset":"BTC","isBuyer":true}]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(server.Close)

			client, err := NewBinance(binanceTestCredential(), BinanceOptions{BaseURL: server.URL, HTTPClient: server.Client()})
			if err != nil {
				t.Fatalf("NewBinance: %v", err)
			}

			if _, err := client.OrderTrades(context.Background(), "BTC/USDT", "3"); err == nil {
				t.Fatal("expected a malformed trade payload error")
			}
		})
	}
}

func TestMAXOrderTradesReturnsUnsupportedWithoutGuessingFeeAsset(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(server.Close)

	client := NewMAX(Credential{APIKey: "k", APISecret: "s"}, MAXOptions{BaseURL: server.URL, HTTPClient: server.Client()})
	_, err := client.OrderTrades(context.Background(), "BTC/USDT", "9")

	var exchangeError *Error
	if !errors.As(err, &exchangeError) || exchangeError.Type != ErrorUnsupported {
		t.Fatalf("error = %v, want ErrorUnsupported", err)
	}
	if requests != 0 {
		t.Fatalf("requests = %d, want 0", requests)
	}
	data, _ := json.Marshal(exchangeError)
	if len(data) == 0 {
		t.Fatal("unexpected empty error payload")
	}
}
