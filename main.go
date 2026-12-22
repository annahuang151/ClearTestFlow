// ClearTestFlow: a visual test runner for APIs, web pages and databases.
// ClearTestFlow.exe opens the window; ClearTestFlow.exe -mcp is the stdio MCP server for AI assistants.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/jchv/go-webview2/pkg/edge"

	"cleartestflow/internal/api"
	"cleartestflow/internal/demo"
	"cleartestflow/internal/mcp"
	"cleartestflow/internal/runner"
	"cleartestflow/internal/seed"
	"cleartestflow/internal/store"
	webview "cleartestflow/internal/webview2"
	"cleartestflow/web"
)

const origin = "https://cleartestflow.invalid"

// devServe is set only in builds with -tags dev (a local HTTP server for browser checks).
var devServe func(dist fs.FS, port string) error

func main() {
	mcpMode := flag.Bool("mcp", false, "run as a stdio MCP server")
	dataDir := flag.String("data", "", "data folder (default: CLEARTESTFLOW_DATA or <exe folder>\\data)")
	devtools := flag.Bool("devtools", false, "allow developer tools in the window")
	serve := flag.String("serve", "", "dev builds only: serve the UI over HTTP on this port instead of opening a window")
	flag.Parse()

	if err := store.Init(resolveData(*dataDir)); err != nil {
		fatal(err)
	}
	logFile, err := os.OpenFile(filepath.Join(store.Data, "cleartestflow.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		runner.LogWriter = logFile
	}
	if err := store.SealStored(); err != nil {
		fatal(err)
	}
	demo.Ensure(store.Data)
	seed.IfEmpty()
	seed.MapsOnce()
	seed.FixMovedPaths()

	dist, _ := fs.Sub(web.Dist, "dist")
	switch {
	case *mcpMode:
		mcp.Serve(os.Stdin, os.Stdout)
	case *serve != "" && devServe != nil:
		fatal(devServe(dist, *serve))
	default:
		openWindow(dist, *devtools)
	}
}

func resolveData(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if v := os.Getenv("CLEARTESTFLOW_DATA"); v != "" {
		return v
	}
	exe, err := os.Executable()
	if err != nil {
		return "data"
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return filepath.Join(filepath.Dir(exe), "data")
}

func fatal(err error) {
	if err == nil {
		return
	}
	msg := "ClearTestFlow: " + err.Error()
	_ = os.WriteFile(filepath.Join(os.TempDir(), "cleartestflow-error.txt"), []byte(msg), 0o644)
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func openWindow(dist fs.FS, devtools bool) {
	cache, _ := os.UserCacheDir()
	w := webview.NewWithOptions(webview.WebViewOptions{
		Debug:     devtools,
		AutoFocus: true,
		DataPath:  filepath.Join(cache, "ClearTestFlow", "WebView2"),
		WindowOptions: webview.WindowOptions{
			Title: "ClearTestFlow", Width: 1440, Height: 900, Center: true,
			IconId: 1, // the app icon, embedded by build.bat from winres/winres.json
		},
	})
	if w == nil {
		fatal(fmt.Errorf("WebView2 could not start. Install the Microsoft Edge WebView2 Runtime and try again"))
	}
	defer w.Destroy()

	chromium := webview.ChromiumOf(w)
	chromium.WebResourceRequestedCallback = func(req *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
		uri, err := req.GetUri()
		if err != nil {
			return
		}
		status, headers, body := serveResource(dist, uri)
		resp, err := chromium.Environment().CreateWebResourceResponse(body, status, http.StatusText(status), headers)
		if err != nil {
			return
		}
		_ = args.PutResponse(resp)
	}
	chromium.AddWebResourceRequestedFilter(origin+"/*", edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL)

	_ = w.Bind("tfCall", func(method, p, body string) map[string]any {
		code, out := api.Do(method, p, []byte(body))
		return map[string]any{"status": code, "body": string(out)}
	})

	stop := watchData(func(kinds []string) {
		b, _ := json.Marshal(kinds)
		w.Dispatch(func() { w.Eval("window.__tfChanged && window.__tfChanged(" + string(b) + ")") })
	})
	defer stop()

	w.Navigate(origin + "/")
	w.Run()
}

// serveResource answers a request of the window: run files and API GETs through the API, the rest from dist.
func serveResource(dist fs.FS, uri string) (int, string, []byte) {
	u, err := url.Parse(uri)
	if err != nil {
		return 400, "", nil
	}
	if strings.HasPrefix(u.Path, "/api/") {
		req := httptest.NewRequest("GET", u.RequestURI(), nil)
		rec := httptest.NewRecorder()
		api.Handler().ServeHTTP(rec, req)
		ct := rec.Header().Get("Content-Type")
		return rec.Code, "Content-Type: " + ct + "\r\nCache-Control: no-store", rec.Body.Bytes()
	}
	name := strings.TrimPrefix(path.Clean(u.Path), "/")
	b, err := fs.ReadFile(dist, name)
	if name == "" || err != nil {
		name = "index.html"
		if b, err = fs.ReadFile(dist, name); err != nil {
			return 404, "Content-Type: text/plain", []byte("web UI not built: run `npm run build` in web/")
		}
	}
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = "application/octet-stream"
	}
	return 200, "Content-Type: " + ct, b
}

// watchData reports which kinds of data changed on disk (written by this or another ClearTestFlow process),
// debounced by 100 ms. Event logs of runs are skipped: the window polls those itself.
func watchData(notify func(kinds []string)) func() {
	wt, err := fsnotify.NewWatcher()
	if err != nil {
		return func() {}
	}
	for _, d := range []string{store.Data, store.Flows, store.Maps, store.Runs} {
		_ = wt.Add(d)
	}
	var (
		mu      sync.Mutex
		pending = map[string]bool{}
		timer   *time.Timer
	)
	flush := func() {
		mu.Lock()
		kinds := make([]string, 0, len(pending))
		for k := range pending {
			kinds = append(kinds, k)
		}
		pending = map[string]bool{}
		mu.Unlock()
		if len(kinds) > 0 {
			sort.Strings(kinds)
			notify(kinds)
		}
	}
	go func() {
		for ev := range wt.Events {
			kind := kindOf(ev)
			if kind == "" {
				continue
			}
			if ev.Has(fsnotify.Create) && filepath.Dir(ev.Name) == store.Runs {
				_ = wt.Add(ev.Name)
			}
			mu.Lock()
			pending[kind] = true
			if timer == nil {
				timer = time.AfterFunc(100*time.Millisecond, flush)
			} else {
				timer.Reset(100 * time.Millisecond)
			}
			mu.Unlock()
		}
	}()
	go func() {
		for range wt.Errors {
		}
	}()
	return func() { _ = wt.Close() }
}

func kindOf(ev fsnotify.Event) string {
	base := filepath.Base(ev.Name)
	dir := filepath.Dir(ev.Name)
	if strings.HasSuffix(base, ".tmp") || strings.HasPrefix(base, ".") || ev.Has(fsnotify.Chmod) && !ev.Has(fsnotify.Write) {
		return ""
	}
	switch {
	case dir == store.Flows:
		return "flows"
	case dir == store.Maps:
		return "maps"
	case dir == store.Runs:
		return "runs"
	case filepath.Dir(dir) == store.Runs:
		if base == "run.json" {
			return "runs"
		}
		return ""
	case dir == store.Data:
		switch base {
		case "environments.json", "secrets.json":
			return "environments"
		case "library.json":
			return "library"
		case "settings.json":
			return "settings"
		}
	}
	return ""
}
