// Package recorder opens a browser to capture API traffic (HAR) or clicks (Playwright codegen).
package recorder

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	playwright "github.com/mxschmitt/playwright-go"

	"cleartestflow/internal/har"
	"cleartestflow/internal/runner"
	"cleartestflow/internal/store"
)

type M = store.M

type recording struct {
	mode, dir, hostFilter string
	done                  bool
	result                M
	err                   error
}

var (
	mu   sync.Mutex
	recs = map[string]*recording{}
)

// Start opens a recording browser and returns its id.
func Start(mode, url, hostFilter string) (string, error) {
	if url == "" {
		url = "about:blank"
	}
	id := store.NewID("rec")
	dir := filepath.Join(store.Data, "recordings", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	r := &recording{mode: mode, dir: dir, hostFilter: hostFilter}
	mu.Lock()
	recs[id] = r
	mu.Unlock()
	go func() {
		var err error
		if mode == "har" {
			err = recordHAR(dir, url)
		} else {
			err = recordUI(dir, url)
		}
		mu.Lock()
		r.err = err
		r.done = true
		mu.Unlock()
	}()
	return id, nil
}

// Stop asks a recording to finish.
func Stop(id string) error {
	mu.Lock()
	r := recs[id]
	mu.Unlock()
	if r == nil {
		return store.ErrNotFound
	}
	return os.WriteFile(filepath.Join(r.dir, "STOP"), []byte("stop"), 0o644)
}

// Status reports a recording; once done it carries the parsed result.
func Status(id string) (M, error) {
	mu.Lock()
	r := recs[id]
	mu.Unlock()
	if r == nil {
		return nil, store.ErrNotFound
	}
	mu.Lock()
	done := r.done
	mu.Unlock()
	if !done {
		return M{"status": "recording"}, nil
	}
	if r.result == nil {
		r.result = finish(r)
	}
	out := M{"status": "done"}
	for k, v := range r.result {
		out[k] = v
	}
	return out, nil
}

func stopRequested(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "STOP"))
	return err == nil
}

func recordHAR(dir, url string) error {
	if err := runner.EnsureBrowser(nil); err != nil {
		return err
	}
	pw, err := playwright.Run(runner.PWOptions())
	if err != nil {
		if err = runner.InstallBrowser(nil); err != nil {
			return err
		}
		if pw, err = playwright.Run(runner.PWOptions()); err != nil {
			return err
		}
	}
	defer pw.Stop()
	browser, err := pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{Headless: playwright.Bool(false)})
	if err != nil {
		return err
	}
	defer browser.Close()
	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{
		RecordHarPath: playwright.String(filepath.Join(dir, "capture.har")), RecordHarContent: playwright.HarContentPolicyEmbed,
		IgnoreHttpsErrors: playwright.Bool(true), NoViewport: playwright.Bool(true)})
	if err != nil {
		return err
	}
	page, err := ctx.NewPage()
	if err != nil {
		return err
	}
	_, _ = page.Goto(url)
	for !stopRequested(dir) {
		open := 0
		for _, p := range ctx.Pages() {
			if !p.IsClosed() {
				open++
			}
		}
		if open == 0 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	return ctx.Close()
}

func recordUI(dir, url string) error {
	if err := runner.EnsureBrowser(nil); err != nil {
		return err
	}
	d, err := playwright.NewDriver(runner.PWOptions())
	if err != nil {
		return err
	}
	cmd := d.Command("codegen", "--target", "python", "-o", filepath.Join(dir, "script.py"), url)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	for {
		select {
		case <-exited:
			return nil
		case <-time.After(500 * time.Millisecond):
			if stopRequested(dir) {
				_ = cmd.Process.Kill()
				<-exited
				return nil
			}
		}
	}
}

func finish(r *recording) M {
	if r.mode == "har" {
		b, err := os.ReadFile(filepath.Join(r.dir, "capture.har"))
		if err != nil {
			msg := "no traffic captured"
			if r.err != nil {
				msg = r.err.Error()
			}
			return M{"error": msg}
		}
		entries, err := har.Parse(b, r.hostFilter)
		if err != nil {
			return M{"error": fmt.Sprintf("not a HAR file: %v", err)}
		}
		out := store.UpsertLibrary(entries)
		out["found"] = len(entries)
		return out
	}
	b, err := os.ReadFile(filepath.Join(r.dir, "script.py"))
	if err != nil {
		msg := "no actions recorded"
		if r.err != nil {
			msg = r.err.Error()
		}
		return M{"error": msg, "steps": []any{}}
	}
	stepsList, skipped := ParseCodegen(string(b))
	return M{"steps": stepsList, "nodes": StepsToNodes(stepsList), "skipped": skipped}
}
