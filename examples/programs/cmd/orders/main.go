// Command orders is a small made-up order API with bugs left in on purpose,
// so its logs hold real Go panics. Build it with -tags v2 for the second
// version, which fixes one bug and adds another.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type order struct {
	ID    string  `json:"id"`
	Item  string  `json:"item"`
	Qty   int     `json:"qty"`
	Price float64 `json:"price"`
}

type server struct {
	mu      sync.Mutex
	orders  map[string]*order
	ids     []string
	hits    map[string]int // written by every request with no lock: a bug
	imports chan string
	logger  *slog.Logger
}

func newServer(logger *slog.Logger) *server {
	s := &server{orders: map[string]*order{}, hits: map[string]int{}, imports: make(chan string, 16), logger: logger}
	for i := 1; i <= 25; i++ {
		id := strconv.Itoa(1000 + i)
		s.orders[id] = &order{ID: id, Item: "widget", Qty: i, Price: 2.5}
		s.ids = append(s.ids, id)
	}
	return s
}

func (s *server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/orders/", s.getOrder)
	mux.HandleFunc("/orders", s.listOrders)
	mux.HandleFunc("/import", s.importOrders)
	mux.HandleFunc("/stats", s.stats)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	return mux
}

func (s *server) count(path string) {
	s.hits[path]++
}

func (s *server) total(o *order) float64 {
	return float64(o.Qty) * o.Price
}

func (s *server) stats(w http.ResponseWriter, r *http.Request) {
	s.count("/stats")
	fmt.Fprintln(w, "ok")
}

func (s *server) importOrders(w http.ResponseWriter, r *http.Request) {
	sc := bufio.NewScanner(r.Body)
	n := 0
	for sc.Scan() {
		s.imports <- sc.Text()
		n++
	}
	s.logger.Info("import queued", "lines", n)
	fmt.Fprintf(w, "queued %d\n", n)
}

// importWorker parses lines of "id,item,qty,price".
func (s *server) importWorker() {
	for line := range s.imports {
		f := strings.Split(line, ",")
		qty, _ := strconv.Atoi(f[2])
		price, _ := strconv.ParseFloat(f[3], 64)
		s.mu.Lock()
		s.orders[f[0]] = &order{ID: f[0], Item: f[1], Qty: qty, Price: price}
		s.ids = append(s.ids, f[0])
		s.mu.Unlock()
		s.logger.Info("order imported", "id", f[0])
	}
}

// accessLog logs each request after it finishes. A request that panics
// never gets here.
func accessLog(l *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		l.Info("request", "method", r.Method, "path", r.URL.Path, "query", r.URL.RawQuery, "ms", time.Since(start).Milliseconds())
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	s := newServer(logger)
	go s.importWorker()
	srv := &http.Server{Addr: *addr, Handler: accessLog(logger, s.routes()), ErrorLog: errorLog(logger)}
	logger.Info("listening", "addr", *addr, "version", version)
	if err := srv.ListenAndServe(); err != nil {
		logger.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
