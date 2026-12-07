//go:build v2

package main

import (
	"log"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

const version = "v2"

// v2 sends http.Server's ErrorLog through slog, so recovered panics arrive
// as JSON log lines with the stack inside "msg".
func errorLog(l *slog.Logger) *log.Logger { return slog.NewLogLogger(l.Handler(), slog.LevelError) }

func (s *server) getOrder(w http.ResponseWriter, r *http.Request) {
	s.count("/orders/")
	id := strings.TrimPrefix(r.URL.Path, "/orders/")
	s.mu.Lock()
	o := s.orders[id]
	s.mu.Unlock()
	if o == nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, map[string]any{"order": o, "total": s.total(o)})
}

const pageSize = 10

func (s *server) listOrders(w http.ResponseWriter, r *http.Request) {
	s.count("/orders")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	s.mu.Lock()
	defer s.mu.Unlock()
	// Bug: a page past the end slices out of range.
	ids := s.ids[page*pageSize : min(len(s.ids), (page+1)*pageSize)]
	var out []*order
	for _, id := range ids {
		out = append(out, s.orders[id])
	}
	writeJSON(w, out)
}
