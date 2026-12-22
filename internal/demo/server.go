package demo

import (
	"database/sql"
	_ "embed"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

//go:embed shop.go
var source []byte

var (
	once    sync.Once
	running bool
)

// Port is where the demo shop listens on 127.0.0.1.
func Port() string {
	if p := os.Getenv("CLEARTESTFLOW_DEMO_PORT"); p != "" {
		return p
	}
	return "8850"
}

// BaseURL is the shop root used by the demo environment.
func BaseURL() string { return "http://127.0.0.1:" + Port() + "/demo" }

// SourceDir is the folder holding a copy of the shop source (code maps point at it).
func SourceDir(dataDir string) string { return filepath.Join(dataDir, "demo-src") }

// WriteSource puts the shop source in <data>/demo-src/demo/shop.go.
func WriteSource(dataDir string) {
	p := filepath.Join(SourceDir(dataDir), "demo", "shop.go")
	if old, err := os.ReadFile(p); err == nil && string(old) == string(source) {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, source, 0o644)
}

// Ensure starts the shop once. When the port is taken, another ClearTestFlow process is assumed to serve it.
func Ensure(dataDir string) {
	once.Do(func() {
		WriteSource(dataDir)
		path := filepath.Join(dataDir, "demo.db")
		_, statErr := os.Stat(path)
		var err error
		db, err = sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)")
		if err != nil {
			return
		}
		db.SetMaxOpenConns(1)
		if statErr != nil {
			_ = reset()
		}
		ln, err := net.Listen("tcp", "127.0.0.1:"+Port())
		if err != nil {
			return
		}
		running = true
		go http.Serve(ln, handler())
	})
}

func handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /demo/api/login", apiLogin)
	mux.HandleFunc("GET /demo/api/products", apiProducts)
	mux.HandleFunc("POST /demo/api/orders", apiCreateOrder)
	mux.HandleFunc("GET /demo/api/orders/{id}", apiGetOrder)
	mux.HandleFunc("POST /demo/api/orders/{id}/pay", apiPay)
	mux.HandleFunc("POST /demo/api/reset", apiReset)
	mux.HandleFunc("GET /demo/{$}", home)
	mux.HandleFunc("GET /demo", home)
	mux.HandleFunc("GET /demo/login", loginPage)
	mux.HandleFunc("POST /demo/login", loginSubmit)
	mux.HandleFunc("GET /demo/orders", ordersPage)
	mux.HandleFunc("POST /demo/orders", ordersSubmit)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
