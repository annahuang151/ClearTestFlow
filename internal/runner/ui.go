package runner

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	playwright "github.com/mxschmitt/playwright-go"

	"cleartestflow/internal/check"
	"cleartestflow/internal/store"
	"cleartestflow/internal/tmpl"
)

type uiState struct {
	pw      *playwright.Playwright
	browser playwright.Browser
	context playwright.BrowserContext
	page    playwright.Page
	mu      sync.Mutex
	closed  bool
}

var (
	installMu sync.Mutex
	installed bool
	// LogWriter receives driver output (never stdout: the MCP process talks JSON on stdout).
	LogWriter io.Writer = io.Discard
)

// PWOptions are the Playwright options used everywhere in the app.
func PWOptions() *playwright.RunOptions {
	return &playwright.RunOptions{Browsers: []string{"chromium"}, Verbose: false, Stdout: LogWriter, Stderr: LogWriter,
		Logger: slog.New(slog.NewTextHandler(LogWriter, nil))}
}

// browserReady reports whether the Playwright driver and Chromium are already on disk.
func browserReady() bool {
	d, err := playwright.NewDriver(PWOptions())
	if err != nil {
		return false
	}
	cache, _ := os.UserCacheDir()
	if _, err := os.Stat(filepath.Join(cache, "ms-playwright-go", d.Version, "package", "cli.js")); err != nil {
		return false
	}
	dir := os.Getenv("PLAYWRIGHT_BROWSERS_PATH")
	if dir == "" {
		dir = filepath.Join(cache, "ms-playwright")
	}
	found, _ := filepath.Glob(filepath.Join(dir, "chromium*"))
	return len(found) > 0
}

// EnsureBrowser downloads the Playwright driver and Chromium the first time (about 150 MB).
func EnsureBrowser(note func(string)) error {
	if browserReady() {
		return nil
	}
	return InstallBrowser(note)
}

// InstallBrowser runs the Playwright install (checks and repairs the driver and Chromium) once per process.
func InstallBrowser(note func(string)) error {
	installMu.Lock()
	defer installMu.Unlock()
	if installed {
		return nil
	}
	if note != nil {
		note("Preparing the browser (the first time downloads about 150 MB)…")
	}
	if err := playwright.Install(PWOptions()); err != nil {
		return err
	}
	installed = true
	return nil
}

func launch(headless bool, slowMo float64) (*playwright.Playwright, playwright.Browser, error) {
	pw, err := playwright.Run(PWOptions())
	if err != nil {
		return nil, nil, err
	}
	browser, err := pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{Headless: playwright.Bool(headless),
		SlowMo: playwright.Float(slowMo)})
	if err != nil {
		pw.Stop()
		return nil, nil, err
	}
	return pw, browser, nil
}

func (c *Ctx) uiPage() (playwright.Page, error) {
	if c.ui != nil && c.ui.page != nil {
		return c.ui.page, nil
	}
	if err := EnsureBrowser(func(m string) { c.log(m, "info", nil) }); err != nil {
		return nil, fmt.Errorf("could not install the browser: %w", err)
	}
	headed := store.Truthy(c.Opts, "headed")
	note := func(m string) { c.log(m, "info", nil) }
	pw, browser, err := launch(!headed, store.Num(c.Opts, "slowMo", 0))
	if err != nil {
		if ierr := InstallBrowser(note); ierr != nil {
			return nil, fmt.Errorf("could not install the browser: %w", ierr)
		}
		if pw, browser, err = launch(!headed, store.Num(c.Opts, "slowMo", 0)); err != nil {
			return nil, err
		}
	}
	vw, vh := 1280, 800
	if vp := store.Obj(c.Settings, "viewport"); vp != nil {
		vw, vh = int(store.Num(vp, "width", 1280)), int(store.Num(vp, "height", 800))
	}
	opts := playwright.BrowserNewContextOptions{Viewport: &playwright.Size{Width: vw, Height: vh},
		AcceptDownloads: playwright.Bool(true), IgnoreHttpsErrors: playwright.Bool(true)}
	if c.Settings["video"] != false {
		opts.RecordVideo = &playwright.RecordVideo{Dir: playwright.String(filepath.Join(c.Dir, "video")),
			Size: &playwright.Size{Width: vw, Height: vh}}
	}
	bctx, err := browser.NewContext(opts)
	if err != nil {
		browser.Close()
		pw.Stop()
		return nil, err
	}
	bctx.SetDefaultTimeout(store.Num(c.Settings, "uiTimeoutMs", 10000))
	page, err := bctx.NewPage()
	if err != nil {
		bctx.Close()
		browser.Close()
		pw.Stop()
		return nil, err
	}
	c.ui = &uiState{pw: pw, browser: browser, context: bctx, page: page}
	return page, nil
}

// closeUI tears the browser down at once (used when a stopped run does not react).
func (c *Ctx) closeUI() {
	if c.ui == nil {
		return
	}
	c.ui.mu.Lock()
	defer c.ui.mu.Unlock()
	if c.ui.closed {
		return
	}
	c.ui.closed = true
	c.ui.browser.Close()
	c.ui.pw.Stop()
}

// finishUI closes the browser and moves the recorded video to video.webm.
func (c *Ctx) finishUI() string {
	if c.ui == nil {
		return ""
	}
	c.ui.mu.Lock()
	defer c.ui.mu.Unlock()
	if c.ui.closed {
		return ""
	}
	c.ui.closed = true
	var vid playwright.Video
	if c.ui.page != nil {
		vid = c.ui.page.Video()
	}
	if err := c.ui.context.Close(); err != nil {
		c.log("Browser close error: "+err.Error(), "warn", nil)
	}
	video := ""
	if vid != nil {
		if p, err := vid.Path(); err == nil && p != "" {
			if os.Rename(p, filepath.Join(c.Dir, "video.webm")) == nil {
				video = "video.webm"
				os.Remove(filepath.Dir(p))
			}
		}
	}
	c.ui.browser.Close()
	c.ui.pw.Stop()
	return video
}

func (c *Ctx) shot(nodeID string, res M) {
	mode := store.Str(c.Settings, "screenshots")
	if mode == "" {
		mode = "every"
	}
	if mode == "never" || (mode == "failure" && store.Str(res, "status") == "passed") || c.ui == nil || c.ui.page == nil {
		return
	}
	os.MkdirAll(filepath.Join(c.Dir, "shots"), 0o755)
	name := fmt.Sprintf("shots/%s_%d.png", nodeID, int(store.Num(res, "attempt", 1)))
	if _, err := c.ui.page.Screenshot(playwright.PageScreenshotOptions{Path: playwright.String(filepath.Join(c.Dir, name))}); err == nil {
		res["screenshot"] = name
	}
}

func (c *Ctx) render(v any) (string, error) { return c.Scope.RenderStr(orEmpty(v)) }

func locator(page playwright.Page, cfg M, s *tmpl.Scope) (playwright.Locator, error) {
	by := store.Str(cfg, "by")
	if by == "" {
		by = "css"
	}
	target, err := s.RenderStr(orEmpty(cfg["target"]))
	if err != nil {
		return nil, err
	}
	exact := playwright.Bool(store.Truthy(cfg, "exact"))
	var loc playwright.Locator
	switch by {
	case "role":
		name, err := s.RenderStr(orEmpty(cfg["name"]))
		if err != nil {
			return nil, err
		}
		if name != "" {
			loc = page.GetByRole(playwright.AriaRole(target), playwright.PageGetByRoleOptions{Name: name, Exact: exact})
		} else {
			loc = page.GetByRole(playwright.AriaRole(target))
		}
	case "text":
		loc = page.GetByText(target, playwright.PageGetByTextOptions{Exact: exact})
	case "label":
		loc = page.GetByLabel(target, playwright.PageGetByLabelOptions{Exact: exact})
	case "placeholder":
		loc = page.GetByPlaceholder(target, playwright.PageGetByPlaceholderOptions{Exact: exact})
	case "testid":
		loc = page.GetByTestId(target)
	case "xpath":
		loc = page.Locator("xpath=" + target)
	default:
		loc = page.Locator(target)
	}
	if nth := cfg["nth"]; nth != nil && tmpl.ToText(nth) != "" {
		i, err := strconv.Atoi(tmpl.ToText(nth))
		if err != nil {
			return nil, fmt.Errorf("nth must be a number")
		}
		loc = loc.Nth(i)
	} else if cfg["first"] != false {
		loc = loc.First()
	}
	return loc, nil
}

func describeTarget(cfg M) string {
	by := store.Str(cfg, "by")
	if by == "" {
		by = "css"
	}
	t := store.Str(cfg, "target")
	if by == "role" && store.Str(cfg, "name") != "" {
		return fmt.Sprintf(`role=%s[name="%s"]`, t, store.Str(cfg, "name"))
	}
	if by != "css" {
		return by + "=" + t
	}
	return t
}

func (c *Ctx) runUI(cfg M) (*outcome, error) {
	s := c.Scope
	page, err := c.uiPage()
	if err != nil {
		return nil, err
	}
	action := store.Str(cfg, "action")
	if action == "" {
		action = "click"
	}
	timeout := store.Num(cfg, "timeoutMs", store.Num(c.Settings, "uiTimeoutMs", 10000))
	to := playwright.Float(timeout)
	value, err := c.render(cfg["value"])
	if err != nil {
		return nil, err
	}
	info := M{"action": action}
	if store.Str(cfg, "target") != "" {
		info["target"] = describeTarget(cfg)
	} else {
		info["target"] = nil
	}
	var extracted any
	switch action {
	case "open":
		raw := cfg["url"]
		if store.Str(cfg, "url") == "" {
			raw = value
			if value == "" {
				raw = "/"
			}
		}
		u, err := c.render(raw)
		if err != nil {
			return nil, err
		}
		if u, err = c.absolute(u, "ui"); err != nil {
			return nil, err
		}
		wu := store.Str(cfg, "waitUntil")
		if wu == "" {
			wu = "load"
		}
		if _, err := page.Goto(u, playwright.PageGotoOptions{Timeout: to, WaitUntil: ptr(playwright.WaitUntilState(wu))}); err != nil {
			return nil, err
		}
		info["url"] = u
	case "back":
		if _, err := page.GoBack(playwright.PageGoBackOptions{Timeout: to}); err != nil {
			return nil, err
		}
	case "reload":
		if _, err := page.Reload(playwright.PageReloadOptions{Timeout: to}); err != nil {
			return nil, err
		}
	case "wait":
		loc, err := locator(page, cfg, s)
		if err != nil {
			return nil, err
		}
		state := store.Str(cfg, "state")
		if state == "" {
			state = "visible"
		}
		if err := loc.WaitFor(playwright.LocatorWaitForOptions{State: ptr(playwright.WaitForSelectorState(state)), Timeout: to}); err != nil {
			return nil, err
		}
	case "waitUrl":
		re, err := regexp.Compile(value)
		if err != nil {
			return nil, err
		}
		if err := page.WaitForURL(re, playwright.PageWaitForURLOptions{Timeout: to}); err != nil {
			return nil, err
		}
	case "screenshot", "assert":
	default:
		loc, err := locator(page, cfg, s)
		if err != nil {
			return nil, err
		}
		switch action {
		case "click":
			err = loc.Click(playwright.LocatorClickOptions{Timeout: to})
		case "dblclick":
			err = loc.Dblclick(playwright.LocatorDblclickOptions{Timeout: to})
		case "fill":
			err = loc.Fill(value, playwright.LocatorFillOptions{Timeout: to})
			info["value"] = value
		case "type":
			err = loc.PressSequentially(value, playwright.LocatorPressSequentiallyOptions{Timeout: to})
			info["value"] = value
		case "press":
			key := value
			if key == "" {
				key = "Enter"
			}
			err = loc.Press(key, playwright.LocatorPressOptions{Timeout: to})
		case "select":
			sel := playwright.SelectOptionValues{Values: &[]string{value}}
			if store.Str(cfg, "selectBy") == "label" {
				sel = playwright.SelectOptionValues{Labels: &[]string{value}}
			}
			_, err = loc.SelectOption(sel, playwright.LocatorSelectOptionOptions{Timeout: to})
		case "check":
			err = loc.Check(playwright.LocatorCheckOptions{Timeout: to})
		case "uncheck":
			err = loc.Uncheck(playwright.LocatorUncheckOptions{Timeout: to})
		case "hover":
			err = loc.Hover(playwright.LocatorHoverOptions{Timeout: to})
		case "upload":
			err = loc.SetInputFiles(value, playwright.LocatorSetInputFilesOptions{Timeout: to})
		case "download":
			var dl playwright.Download
			dl, err = page.ExpectDownload(func() error { return loc.Click(playwright.LocatorClickOptions{Timeout: to}) },
				playwright.PageExpectDownloadOptions{Timeout: to})
			if err == nil {
				os.MkdirAll(filepath.Join(c.Dir, "downloads"), 0o755)
				name := filepath.Base(dl.SuggestedFilename())
				out := filepath.Join(c.Dir, "downloads", name)
				if err = dl.SaveAs(out); err == nil {
					info["download"] = "downloads/" + name
					extracted = out
				}
			}
		case "extract":
			if attr := store.Str(cfg, "attribute"); attr != "" {
				extracted, err = loc.GetAttribute(attr, playwright.LocatorGetAttributeOptions{Timeout: to})
			} else if store.Truthy(cfg, "fromInput") {
				extracted, err = loc.InputValue(playwright.LocatorInputValueOptions{Timeout: to})
			} else {
				extracted, err = loc.InnerText(playwright.LocatorInnerTextOptions{Timeout: to})
			}
		default:
			return nil, fmt.Errorf("Unknown UI action '%s'", action)
		}
		if err != nil {
			return nil, err
		}
	}
	if extracted != nil && store.Str(cfg, "saveAs") != "" {
		c.Scope.Vars[store.Str(cfg, "saveAs")] = extracted
		info["saved"] = M{store.Str(cfg, "saveAs"): extracted}
	}
	short := playwright.Float(3000)
	resolve := func(source, path string) (any, bool) {
		sel, err := s.RenderStr(path)
		if err != nil {
			return nil, false
		}
		switch source {
		case "url":
			return page.URL(), true
		case "title":
			t, err := page.Title()
			return t, err == nil
		case "count":
			if sel == "" {
				return float64(0), true
			}
			n, err := page.Locator(sel).Count()
			return float64(n), err == nil
		}
		var loc playwright.Locator
		if sel != "" {
			loc = page.Locator(sel).First()
		} else if loc, err = locator(page, cfg, s); err != nil {
			return nil, false
		}
		switch source {
		case "visible":
			v, err := loc.IsVisible()
			return v, err == nil
		case "value":
			v, err := loc.InputValue(playwright.LocatorInputValueOptions{Timeout: short})
			return v, err == nil
		case "attribute":
			attr, css, _ := strings.Cut(sel, "@")
			v, err := page.Locator(css).First().GetAttribute(attr, playwright.LocatorGetAttributeOptions{Timeout: short})
			return v, err == nil
		}
		if err := loc.WaitFor(playwright.LocatorWaitForOptions{State: playwright.WaitForSelectorStateAttached, Timeout: short}); err != nil {
			return nil, false
		}
		v, err := loc.InnerText(playwright.LocatorInnerTextOptions{Timeout: short})
		return v, err == nil
	}
	_ = check.Pick
	return &outcome{resolve: resolve, detail: info, ui: true}, nil
}

func ptr[T any](v T) *T { return &v }
