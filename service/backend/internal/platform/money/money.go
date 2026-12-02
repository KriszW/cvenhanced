// Package money is the one money type of CVEnhanced (general rules §5): an integer amount in the
// currency's minor unit and an ISO 4217 code. Never a float. The contract's schema is `Money`; the
// web app has one input and one formatter for it (src/shared/money).
package money

import (
	"errors"

	"golang.org/x/text/currency"
)

// Money is an amount in the currency's minor unit (cents, fillér).
type Money struct {
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

// Errors of Validate.
var (
	ErrNegative        = errors.New("is negative")
	ErrUnknownCurrency = errors.New("is not an ISO 4217 currency code")
)

// ValidateAmount checks the amount; ValidateCurrency the currency code.
func (m Money) ValidateAmount() error {
	if m.AmountMinor < 0 {
		return ErrNegative
	}
	return nil
}

// ValidateCurrency checks that the currency is a known ISO 4217 code in upper case.
func (m Money) ValidateCurrency() error {
	if !KnownCurrency(m.Currency) {
		return ErrUnknownCurrency
	}
	return nil
}

// KnownCurrency reports whether code is an ISO 4217 code (three upper-case letters).
func KnownCurrency(code string) bool {
	if len(code) != 3 {
		return false
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	_, err := currency.ParseISO(code)
	return err == nil
}
