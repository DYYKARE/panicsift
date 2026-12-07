//go:build crashdemo

package pricing

import "testing"

// Run with -tags crashdemo: a quantity past the last tier panics.
func TestDiscountLarge(t *testing.T) {
	Discount([]float64{0, 0.05, 0.1}, 45)
}
