// Package symbol provides the canonical BASE/QUOTE contract used by the
// engine. It never invents a quote asset: malformed symbols are rejected.
package symbol

import (
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidSymbol marks every parse failure.
var ErrInvalidSymbol = errors.New("invalid symbol")

// Pair is a parsed canonical trading pair.
type Pair struct {
	Base  string
	Quote string
}

// String returns the canonical BASE/QUOTE representation.
func (p Pair) String() string {
	return p.Base + "/" + p.Quote
}

// Parse normalizes and validates a BASE/QUOTE symbol.
func Parse(raw string) (Pair, error) {
	normalized := strings.ToUpper(strings.TrimSpace(raw))

	if strings.Count(normalized, "/") != 1 {
		return Pair{}, invalid(raw, "expected exactly one '/' separator")
	}

	parts := strings.SplitN(normalized, "/", 2)
	base, quote := parts[0], parts[1]

	if err := validateAsset(base); err != nil {
		return Pair{}, invalid(raw, "base asset "+err.Error())
	}
	if err := validateAsset(quote); err != nil {
		return Pair{}, invalid(raw, "quote asset "+err.Error())
	}
	if base == quote {
		return Pair{}, invalid(raw, "base and quote assets must differ")
	}

	return Pair{Base: base, Quote: quote}, nil
}

// Normalize returns the canonical BASE/QUOTE form.
func Normalize(raw string) (string, error) {
	pair, err := Parse(raw)
	if err != nil {
		return "", err
	}

	return pair.String(), nil
}

// Quote returns the pair's quote asset.
func Quote(raw string) (string, error) {
	pair, err := Parse(raw)
	if err != nil {
		return "", err
	}

	return pair.Quote, nil
}

// Base returns the pair's base asset.
func Base(raw string) (string, error) {
	pair, err := Parse(raw)
	if err != nil {
		return "", err
	}

	return pair.Base, nil
}

// IsValid reports whether raw is a valid canonical symbol.
func IsValid(raw string) bool {
	_, err := Parse(raw)

	return err == nil
}

// NoSeparatorUpper returns the uppercase venue form, for example BNBBTC.
func NoSeparatorUpper(raw string) (string, error) {
	pair, err := Parse(raw)
	if err != nil {
		return "", err
	}

	return pair.Base + pair.Quote, nil
}

// Binance returns the Binance venue form, for example BNBBTC.
func Binance(raw string) (string, error) {
	return NoSeparatorUpper(raw)
}

// Max returns the MAX venue form, for example bnbbtc.
func Max(raw string) (string, error) {
	venue, err := NoSeparatorUpper(raw)
	if err != nil {
		return "", err
	}

	return strings.ToLower(venue), nil
}

func validateAsset(asset string) error {
	if len(asset) < 2 || len(asset) > 12 {
		return fmt.Errorf("must contain 2-12 alphanumeric characters")
	}

	for _, r := range asset {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}

		return fmt.Errorf("must contain only uppercase letters and digits")
	}

	return nil
}

func invalid(raw, reason string) error {
	return fmt.Errorf("%w: %q: %s", ErrInvalidSymbol, raw, reason)
}
