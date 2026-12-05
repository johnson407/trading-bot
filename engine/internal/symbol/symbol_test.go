package symbol

import (
	"errors"
	"testing"
)

func TestParseValidSymbols(t *testing.T) {
	cases := []struct {
		input  string
		base   string
		quote  string
		canon  string
		binanc string
		max    string
	}{
		{"BNB/BTC", "BNB", "BTC", "BNB/BTC", "BNBBTC", "bnbbtc"},
		{" bnb/btc ", "BNB", "BTC", "BNB/BTC", "BNBBTC", "bnbbtc"},
		{"ETH/USDT", "ETH", "USDT", "ETH/USDT", "ETHUSDT", "ethusdt"},
		{"1INCH/USDC", "1INCH", "USDC", "1INCH/USDC", "1INCHUSDC", "1inchusdc"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			pair, err := Parse(tc.input)
			if err != nil {
				t.Fatalf("Parse(%q) returned error: %v", tc.input, err)
			}
			if pair.Base != tc.base || pair.Quote != tc.quote {
				t.Fatalf("Parse(%q) = %+v, want base %q quote %q", tc.input, pair, tc.base, tc.quote)
			}
			if pair.String() != tc.canon {
				t.Fatalf("Pair.String() = %q, want %q", pair.String(), tc.canon)
			}

			normalized, err := Normalize(tc.input)
			if err != nil || normalized != tc.canon {
				t.Fatalf("Normalize(%q) = %q, %v; want %q, nil", tc.input, normalized, err, tc.canon)
			}

			base, err := Base(tc.input)
			if err != nil || base != tc.base {
				t.Fatalf("Base(%q) = %q, %v; want %q, nil", tc.input, base, err, tc.base)
			}

			quote, err := Quote(tc.input)
			if err != nil || quote != tc.quote {
				t.Fatalf("Quote(%q) = %q, %v; want %q, nil", tc.input, quote, err, tc.quote)
			}

			binance, err := Binance(tc.input)
			if err != nil || binance != tc.binanc {
				t.Fatalf("Binance(%q) = %q, %v; want %q, nil", tc.input, binance, err, tc.binanc)
			}

			maxSymbol, err := Max(tc.input)
			if err != nil || maxSymbol != tc.max {
				t.Fatalf("Max(%q) = %q, %v; want %q, nil", tc.input, maxSymbol, err, tc.max)
			}

			if !IsValid(tc.input) {
				t.Fatalf("IsValid(%q) = false, want true", tc.input)
			}
		})
	}
}

func TestParseRejectsInvalidSymbols(t *testing.T) {
	inputs := []string{
		"",
		"BNB",
		"/BTC",
		"BNB/",
		"BNB/BTC/USDT",
		"BNB-BTC",
		"B/BTC",
		"BNB/B",
		"ABCDEFGHIJKLM/BTC",
		"BNB/ABCDEFGHIJKLM",
		"BNB/BT$",
		"BTC/BTC",
		"BNB /BTC",
		"BNB/ BTC",
	}

	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			if _, err := Parse(input); !errors.Is(err, ErrInvalidSymbol) {
				t.Fatalf("Parse(%q) error = %v, want ErrInvalidSymbol", input, err)
			}
			if IsValid(input) {
				t.Fatalf("IsValid(%q) = true, want false", input)
			}
		})
	}
}

func TestQuoteNeverFallsBackToUSDT(t *testing.T) {
	if _, err := Quote("BNB"); !errors.Is(err, ErrInvalidSymbol) {
		t.Fatalf("Quote(BNB) error = %v, want ErrInvalidSymbol", err)
	}

	quote, err := Quote("BNB/BTC")
	if err != nil {
		t.Fatalf("Quote(BNB/BTC) returned error: %v", err)
	}
	if quote != "BTC" {
		t.Fatalf("Quote(BNB/BTC) = %q, want BTC", quote)
	}
}
