//go:build !v2

package main

import (
	"log"
	"log/slog"
	"net/http"
	"strings"
)

const version = "v1"

// v1 leaves http.Server's ErrorLog unset, so net/http writes recovered
// panics to stderr with the standard log package.
func errorLog(*slog.Logger) *log.Logger { return nil }

func (s *server) getOrder(w http.ResponseWriter, r *http.Request) {
	s.count("/orders/")
	id := strings.TrimPrefix(r.URL.Path, "/orders/")
	s.mu.Lock()
	o := s.orders[id]
	s.mu.Unlock()
	// Bug: an unknown ID gives a nil order.
	writeJSON(w, map[string]any{"order": o, "total": s.total(o)})
}

func (s *server) listOrders(w http.ResponseWriter, r *http.Request) {
	s.count("/orders")
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*order
	for _, id := range s.ids {
		out = append(out, s.orders[id])
	}
	writeJSON(w, out)
}
