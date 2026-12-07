// Package pricing has a bug that a test hits, to produce real go test
// panic output.
package pricing

// Discount returns the discount for a quantity tier.
func Discount(tiers []float64, qty int) float64 {
	return tiers[qty/10]
}
