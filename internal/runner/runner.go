// Package runner executes one flow node by node and reports events.
package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"cleartestflow/internal/check"
	"cleartestflow/internal/store"
	"cleartestflow/internal/tmpl"
)

type M = store.M

var skipTypes = map[string]bool{"start": true, "end": true, "note": true}

const maxBody = 200000

// ErrStop means the user stopped the run.
var ErrStop = errors.New("stopped")

// Ctx is everything a node needs while a run is in progress.
type Ctx struct {
	Dir      string
	Flow     M
	Env      M
	Opts     M
	Settings M
	Scope    *tmpl.Scope

	sink    func(M)
	events  *os.File
	evMu    sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	stopped bool
	stopMu  sync.Mutex

	http *httpState
	ui   *uiState
	dbs  map[string]*dbConn
}

func (c *Ctx) emit(evt M) {
	evt["ts"] = float64(time.Now().UnixNano()) / 1e9
	masked, _ := c.Scope.Mask(evt).(map[string]any)
	if masked == nil {
		masked = evt
	}
	b, _ := json.Marshal(masked)
	c.evMu.Lock()
	if c.events != nil {
		c.events.Write(append(b, '\n'))
	}
	c.evMu.Unlock()
	if c.sink != nil {
		c.sink(masked)
	}
}

func (c *Ctx) log(msg, level string, nodeID any) {
	c.emit(M{"type": "log", "level": level, "nodeId": nodeID, "msg": msg})
}

func (c *Ctx) isStopped() bool {
	c.stopMu.Lock()
	defer c.stopMu.Unlock()
	return c.stopped
}

func (c *Ctx) checkStop() error {
	if c.isStopped() {
		return ErrStop
	}
	return nil
}

// watchStop turns a STOP file in the run folder into a cancelled context; a browser that does not
// react is closed after 8 seconds.
func (c *Ctx) watchStop(done <-chan struct{}) {
	t := time.NewTicker(300 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			if _, err := os.Stat(filepath.Join(c.Dir, "STOP")); err == nil {
				c.stopMu.Lock()
				c.stopped = true
				c.stopMu.Unlock()
				c.cancel()
				select {
				case <-done:
				case <-time.After(8 * time.Second):
					c.closeUI()
				}
				return
			}
		}
	}
}

func (c *Ctx) baseURL(kind string) string {
	if kind == "ui" {
		if v := tmpl.ToText(c.Scope.Env["uiUrl"]); v != "" {
			return v
		}
	}
	return tmpl.ToText(c.Scope.Env["baseUrl"])
}

var schemeRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)

func (c *Ctx) absolute(u, kind string) (string, error) {
	if schemeRe.MatchString(u) {
		return u, nil
	}
	base := c.baseURL(kind)
	if base == "" {
		return "", fmt.Errorf("Relative URL '%s' needs a 'baseUrl' variable in the environment", u)
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(u, "/"), nil
}

// outcome is what a node runner returns.
type outcome struct {
	resolve  check.Resolver
	detail   any
	implicit M
	ui       bool
}

func kv(rows []M) map[string]any {
	out := map[string]any{}
	for _, r := range rows {
		if k := store.Str(r, "key"); k != "" {
			out[k] = r["value"]
			if out[k] == nil {
				out[k] = ""
			}
		}
	}
	return out
}

// ---------- ordering ----------

// ExecutionOrder returns the nodes in topological order from the start node (ties broken by canvas
// position) plus the ids not connected to the start.
func ExecutionOrder(flow M) ([]M, []string) {
	nodes := map[string]M{}
	var ids []string
	for _, n := range store.Objs(flow, "nodes") {
		id := store.Str(n, "id")
		nodes[id] = n
		ids = append(ids, id)
	}
	out := map[string][]string{}
	indeg := map[string]int{}
	for _, e := range store.Objs(flow, "edges") {
		s, t := store.Str(e, "source"), store.Str(e, "target")
		if nodes[s] != nil && nodes[t] != nil {
			out[s] = append(out[s], t)
		}
	}
	var roots []string
	for _, id := range ids {
		if store.Str(nodes[id], "type") == "start" {
			roots = []string{id}
			break
		}
	}
	if roots == nil {
		targets := map[string]bool{}
		for _, ts := range out {
			for _, t := range ts {
				targets[t] = true
			}
		}
		for _, id := range ids {
			if !targets[id] {
				roots = append(roots, id)
			}
		}
	}
	reach := map[string]bool{}
	stack := append([]string{}, roots...)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if reach[id] {
			continue
		}
		reach[id] = true
		stack = append(stack, out[id]...)
	}
	for s, ts := range out {
		if reach[s] {
			for _, t := range ts {
				indeg[t]++
			}
		}
	}
	pos := func(id string) (float64, float64) {
		p := store.Obj(nodes[id], "position")
		return store.Num(p, "y", 0), store.Num(p, "x", 0)
	}
	less := func(a, b string) bool {
		ay, ax := pos(a)
		by, bx := pos(b)
		if ay != by {
			return ay < by
		}
		return ax < bx
	}
	var ready []string
	for _, id := range ids {
		if reach[id] && indeg[id] == 0 {
			ready = append(ready, id)
		}
	}
	sort.SliceStable(ready, func(i, j int) bool { return less(ready[i], ready[j]) })
	var order []M
	for len(ready) > 0 {
		id := ready[0]
		ready = ready[1:]
		order = append(order, nodes[id])
		for _, t := range out[id] {
			indeg[t]--
			if indeg[t] == 0 {
				ready = append(ready, t)
				sort.SliceStable(ready, func(i, j int) bool { return less(ready[i], ready[j]) })
			}
		}
	}
	var unreachable []string
	for _, id := range ids {
		if !reach[id] && !skipTypes[store.Str(nodes[id], "type")] {
			unreachable = append(unreachable, id)
		}
	}
	return order, unreachable
}

// ---------- main ----------

// Execute runs the flow described by input (flow, env, secrets, options) in dir, sends every event to
// sink, writes events.jsonl and result.json and returns the final result.
func Execute(dir string, input M, sink func(M)) M {
	flow := store.Obj(input, "flow")
	env := store.Obj(input, "env")
	if env == nil {
		env = M{}
	}
	secrets := map[string]string{}
	for k, v := range store.Obj(input, "secrets") {
		secrets[k] = tmpl.ToText(v)
	}
	settings := store.Obj(flow, "settings")
	if settings == nil {
		settings = M{}
	}
	envVars := kv(store.Objs(env, "variables"))
	flowVars := kv(store.Objs(flow, "variables"))
	c := &Ctx{Dir: dir, Flow: flow, Env: env, Opts: store.Obj(input, "options"), Settings: settings, sink: sink,
		dbs: map[string]*dbConn{}}
	if c.Opts == nil {
		c.Opts = M{}
	}
	c.Scope = tmpl.NewScope(envVars, secrets, flowVars)
	for k, v := range c.Scope.Vars {
		if s, ok := v.(string); ok && strings.Contains(s, "{{") {
			if r, err := c.Scope.Render(s); err == nil {
				c.Scope.Vars[k] = r
			}
		}
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.events, _ = os.OpenFile(filepath.Join(dir, "events.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	done := make(chan struct{})
	go c.watchStop(done)

	order, unreachable := ExecutionOrder(flow)
	stopOnFail := settings["stopOnFail"] != false
	only := map[string]bool{}
	for _, x := range store.List(c.Opts, "onlyNodes") {
		only[fmt.Sprint(x)] = true
	}
	results := M{}
	status := "passed"
	started := time.Now()
	orderIDs := []any{}
	for _, n := range order {
		orderIDs = append(orderIDs, n["id"])
	}
	unr := []any{}
	for _, u := range unreachable {
		unr = append(unr, u)
	}
	c.emit(M{"type": "run_start", "order": orderIDs, "unreachable": unr})
	for _, id := range unreachable {
		results[id] = M{"status": "skipped", "reason": "not connected"}
		c.emit(M{"type": "node_end", "nodeId": id, "status": "skipped", "reason": "not connected"})
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				status = "error"
				c.log(fmt.Sprintf("Runner error: %v\n%s", r, debug.Stack()), "error", nil)
			}
		}()
		halted := false
		for _, node := range order {
			id, typ := store.Str(node, "id"), store.Str(node, "type")
			data := store.Obj(node, "data")
			cfg := store.Obj(data, "config")
			if cfg == nil {
				cfg = M{}
			}
			if skipTypes[typ] {
				continue
			}
			if halted || store.Truthy(data, "disabled") || (len(only) > 0 && !only[id]) {
				reason := "not selected"
				if halted {
					reason = "stopped after failure"
				} else if store.Truthy(data, "disabled") {
					reason = "disabled"
				}
				results[id] = M{"status": "skipped", "reason": reason}
				c.emit(M{"type": "node_end", "nodeId": id, "status": "skipped", "reason": reason})
				continue
			}
			if c.checkStop() != nil {
				status = "stopped"
				c.log("Run stopped by user", "warn", nil)
				return
			}
			res, err := c.runNode(node, cfg)
			if errors.Is(err, ErrStop) {
				status = "stopped"
				c.log("Run stopped by user", "warn", nil)
				return
			}
			results[id] = res
			if store.Str(res, "status") != "passed" {
				status = "failed"
				if stopOnFail && store.Str(data, "onFail") != "continue" {
					halted = true
				}
			}
		}
	}()
	video := c.close(status)
	close(done)
	c.cancel()
	duration := time.Since(started).Milliseconds()
	counts := M{}
	for _, k := range []string{"passed", "failed", "error", "skipped"} {
		n := 0
		for _, r := range results {
			if store.Str(r.(M), "status") == k {
				n++
			}
		}
		counts[k] = n
	}
	var videoV any
	if video != "" {
		videoV = video
	}
	final := M{"status": status, "durationMs": duration, "summary": counts, "video": videoV,
		"variables": c.Scope.Vars, "results": results}
	final, _ = c.Scope.Mask(final).(map[string]any)
	b, _ := json.MarshalIndent(final, "", " ")
	_ = store.WriteFile(filepath.Join(dir, "result.json"), b)
	c.emit(M{"type": "run_end", "status": status, "durationMs": duration, "summary": counts, "video": videoV})
	c.evMu.Lock()
	if c.events != nil {
		c.events.Close()
		c.events = nil
	}
	c.evMu.Unlock()
	return final
}

func (c *Ctx) close(status string) string {
	rollback := store.Str(c.Settings, "dbMode") == "rollback"
	for name, d := range c.dbs {
		if rollback || (status != "passed" && store.Truthy(c.Settings, "dbRollbackOnFail")) {
			if err := d.rollback(); err == nil {
				c.log(fmt.Sprintf("Database '%s': transaction rolled back", name), "info", nil)
			}
		} else {
			_ = d.commit()
		}
		d.close()
	}
	if c.http != nil {
		c.http.client.CloseIdleConnections()
	}
	return c.finishUI()
}

func (c *Ctx) runNode(node M, cfg M) (M, error) {
	id, typ := store.Str(node, "id"), store.Str(node, "type")
	label := store.Str(store.Obj(node, "data"), "label")
	if label == "" {
		label = typ
	}
	retries := int(store.Num(cfg, "retries", 0))
	attempt := 0
	for {
		attempt++
		c.emit(M{"type": "node_start", "nodeId": id, "label": label, "attempt": attempt})
		started := time.Now()
		res := M{"status": "passed", "attempt": attempt, "startTs": float64(started.UnixNano()) / 1e9}
		out, err := c.dispatch(node, typ, cfg)
		if errors.Is(err, ErrStop) || (err != nil && c.isStopped()) {
			return nil, ErrStop
		}
		if err != nil {
			res["status"] = "error"
			res["error"] = cleanError(err)
			if typ == "ui" && c.ui != nil && c.ui.page != nil {
				c.shot(id, res)
			}
		} else {
			res["detail"] = out.detail
			checks, cerr := check.Run(store.List(cfg, "assertions"), out.resolve, c.Scope)
			if cerr != nil {
				res["status"] = "error"
				res["error"] = cleanError(cerr)
			} else {
				if out.implicit != nil {
					checks = append([]map[string]any{out.implicit}, checks...)
				}
				extracted := M{}
				for _, x := range store.Objs(cfg, "extract") {
					name := store.Str(x, "name")
					if name == "" || x["enabled"] == false {
						continue
					}
					src := store.Str(x, "source")
					if src == "" {
						src = "body"
					}
					val, found := out.resolve(src, store.Str(x, "path"))
					if found {
						c.Scope.Vars[name] = val
						extracted[name] = val
					} else {
						checks = append(checks, M{"source": src, "path": x["path"], "op": "extract", "expected": name,
							"actual": "(not found)", "passed": false, "error": nil})
					}
				}
				if len(extracted) > 0 {
					res["extracted"] = extracted
				}
				anyChecks := make([]any, len(checks))
				for i, ch := range checks {
					anyChecks[i] = ch
				}
				res["assertions"] = anyChecks
				for _, ch := range checks {
					if ch["passed"] != true {
						res["status"] = "failed"
						res["error"] = fmt.Sprintf("Assertion failed: %v %v %v %s (actual %s)", ch["source"],
							orEmpty(ch["path"]), ch["op"], repr(ch["expected"]), repr(ch["actual"]))
						break
					}
				}
			}
			if out.ui || typ == "ui" {
				c.shot(id, res)
			}
		}
		res["durationMs"] = time.Since(started).Milliseconds()
		if store.Str(res, "status") == "passed" || attempt > retries {
			evt := M{"type": "node_end", "nodeId": id}
			for k, v := range res {
				evt[k] = v
			}
			c.emit(evt)
			return res, nil
		}
		c.emit(M{"type": "node_retry", "nodeId": id, "attempt": attempt, "error": res["error"]})
		if err := c.sleep(time.Duration(store.Num(cfg, "retryDelayMs", 1000)) * time.Millisecond); err != nil {
			return nil, err
		}
	}
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

func repr(v any) string {
	if s, ok := v.(string); ok {
		return "'" + s + "'"
	}
	return tmpl.ToText(v)
}

func (c *Ctx) sleep(d time.Duration) error {
	select {
	case <-time.After(d):
		return nil
	case <-c.ctx.Done():
		return ErrStop
	}
}

func (c *Ctx) dispatch(node M, typ string, cfg M) (*outcome, error) {
	switch typ {
	case "http":
		return c.runHTTP(cfg)
	case "db":
		return c.runDB(cfg)
	case "ui":
		return c.runUI(cfg)
	case "wait", "setVar", "assert", "log":
		return c.runUtil(node, typ, cfg)
	}
	return nil, fmt.Errorf("Unknown node type '%s'", typ)
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func cleanError(err error) string {
	msg := strings.TrimSpace(err.Error())
	msg = ansi.ReplaceAllString(msg, "")
	if r := []rune(msg); len(r) > 2000 {
		msg = string(r[:2000])
	}
	return msg
}

// ---------- utility nodes ----------

func (c *Ctx) runUtil(node M, typ string, cfg M) (*outcome, error) {
	detail := M{}
	switch typ {
	case "wait":
		v := cfg["ms"]
		if v == nil {
			v = "1000"
		}
		s, err := c.Scope.RenderStr(tmpl.ToText(v))
		if err != nil {
			return nil, err
		}
		var ms float64
		fmt.Sscan(s, &ms)
		if ms == 0 && s != "0" {
			ms = 1000
		}
		if err := c.sleep(time.Duration(ms) * time.Millisecond); err != nil {
			return nil, err
		}
		detail["waitedMs"] = ms
	case "setVar":
		set := M{}
		for _, r := range store.Objs(cfg, "vars") {
			k := store.Str(r, "key")
			if k == "" {
				continue
			}
			v, err := c.Scope.Render(orEmpty(r["value"]))
			if err != nil {
				return nil, err
			}
			c.Scope.Vars[k] = v
			set[k] = v
		}
		detail["set"] = set
	case "log":
		msg, err := c.Scope.Render(orEmpty(cfg["message"]))
		if err != nil {
			return nil, err
		}
		c.log(tmpl.ToText(msg), "info", node["id"])
		detail["message"] = msg
	}
	resolve := func(source, path string) (any, bool) {
		v, err := c.Scope.Render(path)
		return v, err == nil
	}
	return &outcome{resolve: resolve, detail: detail}, nil
}
