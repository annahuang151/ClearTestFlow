//go:build dev

package main

import (
	"io/fs"
	"net"
	"net/http"
	"strings"

	"cleartestflow/internal/api"
)

// Dev builds can serve the UI over HTTP (for browser checks and screenshots). Only loopback hosts and
// same-origin requests are accepted, so other web pages cannot reach the API.
func init() {
	devServe = func(dist fs.FS, port string) error {
		files := http.FileServer(http.FS(dist))
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := r.Host
			if hh, _, err := net.SplitHostPort(host); err == nil {
				host = hh
			}
			if host != "127.0.0.1" && host != "localhost" {
				http.Error(w, "forbidden host", http.StatusForbidden)
				return
			}
			if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
			if strings.HasPrefix(r.URL.Path, "/api/") {
				api.Handler().ServeHTTP(w, r)
				return
			}
			if _, err := fs.Stat(dist, strings.TrimPrefix(r.URL.Path, "/")); r.URL.Path != "/" && err != nil {
				r.URL.Path = "/"
			}
			files.ServeHTTP(w, r)
		})
		return http.ListenAndServe(net.JoinHostPort("127.0.0.1", port), h)
	}
}
