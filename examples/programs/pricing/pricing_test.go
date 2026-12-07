package pricing

import "testing"

func TestDiscountSmall(t *testing.T) {
	if d := Discount([]float64{0, 0.05, 0.1}, 5); d != 0 {
		t.Fatalf("got %v", d)
	}
}
