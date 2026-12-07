//go:build crashdemo

// Package slowtest has a test that runs past a short -timeout.
package slowtest

import (
	"testing"
	"time"
)

func TestSlowSync(t *testing.T) {
	time.Sleep(5 * time.Second)
}
