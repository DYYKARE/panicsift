//go:build broken

// Package broken doesn't compile, to produce real build failure output.
package broken

func Total(qty int, price float64) float64 {
	return qty * price
}
