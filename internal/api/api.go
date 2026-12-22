// Package api is the JSON API used by the window (through a WebView2 binding) and by the MCP server.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"cleartestflow/internal/ai"
	"cleartestflow/internal/codemap"
	"cleartestflow/internal/har"
	"cleartestflow/internal/recorder"
	"cleartestflow/internal/runner"
	"cleartestflow/internal/runs"
	"cleartestflow/internal/steps"
	"cleartestflow/internal/store"
	"cleartestflow/internal/tmpl"
)

type M = store.M

type httpErr struct {
	code int
	msg  string
}

func (e httpErr) Error() string { return e.msg }

func bad(code int, msg string) error { return httpErr{code, msg} }

type handler func(r *http.Request, body any) (any, error)

var mux = http.NewServeMux()

// Handler serves every /api route.
func Handler() http.Handler { return mux }

// Do calls a route in-process and returns the status and JSON body.
func Do(method, path string, body []byte) (int, []byte) {
	var rd io.Reader
	if len(body) > 0 {
		rd = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

// Call is Do with Go values; a status of 400 or more becomes an error carrying the detail.
func Call(method, path string, body any) (any, error) {
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	code, out := Do(method, path, raw)
	var v any
	_ = json.Unmarshal(out, &v)
	if code >= 400 {
		if m, ok := v.(map[string]any); ok && m["detail"] != nil {
			return nil, fmt.Errorf("%v", m["detail"])
		}
		return nil, fmt.Errorf("HTTP %d", code)
	}
	return v, nil
}

func route(pattern string, h handler) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		var body any
		if r.Body != nil {
			raw, _ := io.ReadAll(r.Body)
			if len(bytes.TrimSpace(raw)) > 0 {
				if err := json.Unmarshal(raw, &body); err != nil {
					writeJSON(w, 400, M{"detail": "body is not valid JSON"})
					return
				}
			}
		}
		out, err := h(r, body)
		if err != nil {
			var he httpErr
			switch {
			case errors.As(err, &he):
				writeJSON(w, he.code, M{"detail": he.msg})
			case errors.Is(err, store.ErrConflict):
				writeJSON(w, 409, M{"detail": "This was changed somewhere else (another window or the AI). Reload to see the latest version."})
			case errors.Is(err, store.ErrNotFound):
				writeJSON(w, 404, M{"detail": "not found"})
			default:
				writeJSON(w, 500, M{"detail": err.Error()})
			}
			return
		}
		writeJSON(w, 200, out)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func obj(body any) M {
	if m, ok := body.(map[string]any); ok {
		return m
	}
	return M{}
}

func ok() (any, error) { return M{"ok": true}, nil }

func strList(v any) []string {
	out := []string{}
	if l, isList := v.([]any); isList {
		for _, x := range l {
			out = append(out, fmt.Sprint(x))
		}
	}
	return out
}

func envScope(env M) *tmpl.Scope {
	vars := map[string]any{}
	for _, v := range store.Objs(env, "variables") {
		if k := store.Str(v, "key"); k != "" {
			vars[k] = store.Str(v, "value")
		}
	}
	return tmpl.NewScope(vars, store.EnvSecrets(store.Str(env, "id")), map[string]any{})
}

func findDB(env M, name string) M {
	for _, d := range store.Objs(env, "databases") {
		if store.Str(d, "name") == name {
			return d
		}
	}
	return nil
}

func shortErr(err error) string {
	s := err.Error()
	if len(s) > 600 {
		s = s[:600]
	}
	return s
}

// DBSchema returns {table: [columns]} of an environment's database.
func DBSchema(env, db M) (M, error) { return runner.Schema(db, envScope(env), 300) }

func init() {
	// ---------- flows ----------
	route("GET /api/flows", func(r *http.Request, _ any) (any, error) { return store.ListFlows(), nil })
	route("GET /api/flows/{id}", func(r *http.Request, _ any) (any, error) {
		if f := store.GetFlow(r.PathValue("id")); f != nil {
			return f, nil
		}
		return nil, bad(404, "flow not found")
	})
	route("POST /api/flows", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		delete(b, "id")
		if len(store.List(b, "nodes")) == 0 {
			b["nodes"], b["edges"] = steps.ToGraph(nil)
		}
		return store.SaveFlow(b)
	})
	route("PUT /api/flows/{id}", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		b["id"] = r.PathValue("id")
		return store.SaveFlow(b)
	})
	route("DELETE /api/flows/{id}", func(r *http.Request, _ any) (any, error) {
		store.DeleteFlow(r.PathValue("id"))
		return ok()
	})
	route("POST /api/flows/{id}/duplicate", func(r *http.Request, _ any) (any, error) {
		f := store.GetFlow(r.PathValue("id"))
		if f == nil {
			return nil, bad(404, "flow not found")
		}
		f = store.Clone(f)
		for _, k := range []string{"id", "createdAt", "lastRun", "version"} {
			delete(f, k)
		}
		f["name"] = store.Str(f, "name") + " (copy)"
		return store.SaveFlow(f)
	})
	route("POST /api/flows/import", func(r *http.Request, body any) (any, error) {
		list, isList := body.([]any)
		if !isList {
			list = []any{body}
		}
		out := []any{}
		for _, x := range list {
			f, isObj := x.(map[string]any)
			if !isObj || f["nodes"] == nil {
				return nil, bad(400, "not a ClearTestFlow flow file")
			}
			for _, k := range []string{"id", "createdAt", "lastRun", "version"} {
				delete(f, k)
			}
			saved, err := store.SaveFlow(f)
			if err != nil {
				return nil, err
			}
			out = append(out, saved)
		}
		return out, nil
	})
	route("POST /api/flows/{id}/run", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		flow := store.Obj(b, "flow")
		if flow == nil {
			flow = store.GetFlow(r.PathValue("id"))
		}
		if flow == nil {
			return nil, bad(404, "flow not found")
		}
		flow["id"] = r.PathValue("id")
		onlyNodes := store.List(b, "onlyNodes")
		if onlyNodes == nil {
			onlyNodes = []any{}
		}
		trigger := store.Str(b, "trigger")
		if trigger == "" {
			trigger = "manual"
		}
		id, err := runs.Start(flow, store.Str(b, "envId"), M{"headed": store.Truthy(b, "headed"),
			"slowMo": store.Num(b, "slowMo", 0), "onlyNodes": onlyNodes}, trigger)
		if err != nil {
			return nil, bad(404, err.Error())
		}
		return M{"runId": id}, nil
	})

	// ---------- environments ----------
	route("GET /api/environments", func(r *http.Request, _ any) (any, error) { return store.ListEnvs(), nil })
	route("POST /api/environments", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		delete(b, "id")
		return store.SaveEnv(b)
	})
	route("PUT /api/environments/{id}", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		b["id"] = r.PathValue("id")
		return store.SaveEnv(b)
	})
	route("DELETE /api/environments/{id}", func(r *http.Request, _ any) (any, error) {
		store.DeleteEnv(r.PathValue("id"))
		return ok()
	})
	route("POST /api/environments/{id}/test-db", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		env := store.GetEnv(r.PathValue("id"))
		if env == nil {
			return nil, bad(404, "environment not found")
		}
		db := store.Obj(b, "database")
		if db == nil {
			db = findDB(env, store.Str(b, "name"))
		}
		if db == nil {
			return nil, bad(400, "database not found")
		}
		started := time.Now()
		if err := runner.Ping(db, envScope(env)); err != nil {
			return M{"ok": false, "error": shortErr(err)}, nil
		}
		return M{"ok": true, "ms": time.Since(started).Milliseconds()}, nil
	})
	route("GET /api/environments/{id}/db-schema", func(r *http.Request, _ any) (any, error) {
		env := store.GetEnv(r.PathValue("id"))
		if env == nil {
			return nil, bad(404, "environment not found")
		}
		db := findDB(env, r.URL.Query().Get("name"))
		if db == nil {
			return nil, bad(404, "database not found")
		}
		s, err := DBSchema(env, db)
		if err != nil {
			return nil, bad(400, shortErr(err))
		}
		return s, nil
	})

	// ---------- API library ----------
	route("GET /api/library", func(r *http.Request, _ any) (any, error) { return store.ListLibrary(), nil })
	route("PUT /api/library/{id}", func(r *http.Request, body any) (any, error) {
		id := r.PathValue("id")
		b := obj(body)
		var found M
		store.UpdateLibrary(func(lib []M) []M {
			for _, it := range lib {
				if store.Str(it, "id") == id {
					for k, v := range b {
						it[k] = v
					}
					it["id"] = id
					found = it
				}
			}
			return lib
		})
		if found == nil {
			return nil, bad(404, "not found")
		}
		return found, nil
	})
	route("POST /api/library", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		if b["source"] == nil {
			b["source"] = "manual"
		}
		if b["count"] == nil {
			b["count"] = 1
		}
		store.UpsertLibrary([]M{b})
		return store.ListLibrary(), nil
	})
	route("DELETE /api/library/{id}", func(r *http.Request, _ any) (any, error) {
		id := r.PathValue("id")
		store.UpdateLibrary(func(lib []M) []M {
			out := []M{}
			for _, it := range lib {
				if store.Str(it, "id") != id {
					out = append(out, it)
				}
			}
			return out
		})
		return ok()
	})
	route("POST /api/library/delete-many", func(r *http.Request, body any) (any, error) {
		ids := map[string]bool{}
		for _, id := range strList(obj(body)["ids"]) {
			ids[id] = true
		}
		store.UpdateLibrary(func(lib []M) []M {
			out := []M{}
			for _, it := range lib {
				if !ids[store.Str(it, "id")] {
					out = append(out, it)
				}
			}
			return out
		})
		return ok()
	})
	route("POST /api/library/import-har", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		text := store.Str(store.Obj(b, "file"), "text")
		if text == "" {
			return nil, bad(400, "not a HAR file: empty")
		}
		entries, err := har.Parse([]byte(text), store.Str(b, "hostFilter"))
		if err != nil {
			return nil, bad(400, "not a HAR file: "+err.Error())
		}
		out := store.UpsertLibrary(entries)
		out["found"] = len(entries)
		return out, nil
	})
	route("GET /api/library/{id}/node-config", func(r *http.Request, _ any) (any, error) {
		var item M
		for _, it := range store.ListLibrary() {
			if store.Str(it, "id") == r.PathValue("id") {
				item = it
			}
		}
		if item == nil {
			return nil, bad(404, "not found")
		}
		base := ""
		if envID := r.URL.Query().Get("envId"); envID != "" {
			for _, v := range store.Objs(store.GetEnv(envID), "variables") {
				if store.Str(v, "key") == "baseUrl" {
					base = store.Str(v, "value")
				}
			}
		}
		return har.ToHTTPConfig(item, base), nil
	})

	// ---------- recorders ----------
	route("POST /api/record/start", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		mode := store.Str(b, "mode")
		if mode == "" {
			mode = "har"
		}
		id, err := recorder.Start(mode, store.Str(b, "url"), store.Str(b, "hostFilter"))
		if err != nil {
			return nil, err
		}
		return M{"id": id}, nil
	})
	route("POST /api/record/{id}/stop", func(r *http.Request, _ any) (any, error) {
		if err := recorder.Stop(r.PathValue("id")); err != nil {
			return nil, bad(404, "recording not found")
		}
		return ok()
	})
	route("GET /api/record/{id}", func(r *http.Request, _ any) (any, error) {
		s, err := recorder.Status(r.PathValue("id"))
		if err != nil {
			return nil, bad(404, "recording not found")
		}
		return s, nil
	})

	// ---------- runs ----------
	route("GET /api/runs", func(r *http.Request, _ any) (any, error) {
		limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
		if err != nil || limit <= 0 {
			limit = 200
		}
		return store.ListRuns(r.URL.Query().Get("flowId"), limit), nil
	})
	route("GET /api/runs/{id}", func(r *http.Request, _ any) (any, error) {
		if run := store.GetRun(r.PathValue("id")); run != nil {
			return run, nil
		}
		return nil, bad(404, "run not found")
	})
	route("DELETE /api/runs/{id}", func(r *http.Request, _ any) (any, error) {
		store.DeleteRun(r.PathValue("id"))
		return ok()
	})
	route("POST /api/runs/{id}/stop", func(r *http.Request, _ any) (any, error) {
		runs.Stop(r.PathValue("id"))
		return ok()
	})
	route("GET /api/runs/{id}/events", func(r *http.Request, _ any) (any, error) {
		from, _ := strconv.Atoi(r.URL.Query().Get("from"))
		evts, done := runs.Events(r.PathValue("id"), from)
		if evts == nil {
			evts = []M{}
		}
		return M{"events": evts, "done": done}, nil
	})
	mux.HandleFunc("GET /api/runs/{id}/files/{path...}", func(w http.ResponseWriter, r *http.Request) {
		base := store.RunDir(r.PathValue("id"))
		f := filepath.Join(base, filepath.FromSlash(r.PathValue("path")))
		rel, err := filepath.Rel(base, f)
		st, statErr := os.Stat(f)
		if err != nil || strings.HasPrefix(rel, "..") || statErr != nil || st.IsDir() {
			writeJSON(w, 404, M{"detail": "file not found"})
			return
		}
		if ct := mime.TypeByExtension(filepath.Ext(f)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		http.ServeFile(w, r, f)
	})
	route("GET /api/stats", func(r *http.Request, _ any) (any, error) { return stats(), nil })

	// ---------- code maps ----------
	route("GET /api/maps", func(r *http.Request, _ any) (any, error) { return codemap.List(), nil })
	route("GET /api/maps/guide", func(r *http.Request, _ any) (any, error) { return M{"guide": codemap.Guide}, nil })
	route("GET /api/maps/{id}", func(r *http.Request, _ any) (any, error) {
		if m := codemap.Get(r.PathValue("id")); m != nil {
			return m, nil
		}
		return nil, bad(404, "map not found")
	})
	route("POST /api/maps", func(r *http.Request, body any) (any, error) {
		b, isObj := body.(map[string]any)
		if !isObj || len(store.List(b, "nodes")) == 0 {
			return nil, bad(400, "a map needs nodes")
		}
		return codemap.Save(b)
	})
	route("DELETE /api/maps/{id}", func(r *http.Request, _ any) (any, error) {
		codemap.Delete(r.PathValue("id"))
		return ok()
	})
	route("POST /api/maps/{id}/to-flow", func(r *http.Request, body any) (any, error) {
		m := codemap.Get(r.PathValue("id"))
		if m == nil {
			return nil, bad(404, "map not found")
		}
		b := obj(body)
		ids := strList(b["nodes"])
		if len(ids) == 0 {
			return nil, bad(400, "select at least one node")
		}
		withSetup := true
		if v, has := b["withSetup"]; has {
			withSetup = store.IsTruthy(v)
		}
		f, err := codemap.ToFlow(m, ids, store.Str(b, "name"), withSetup, store.Truthy(b, "withQuestions"))
		if err != nil {
			return nil, bad(400, err.Error())
		}
		return f, nil
	})
	route("POST /api/maps/{id}/create-env", func(r *http.Request, _ any) (any, error) {
		m := codemap.Get(r.PathValue("id"))
		if m == nil {
			return nil, bad(404, "map not found")
		}
		res, err := codemap.CreateEnv(m)
		if err != nil {
			return nil, bad(400, err.Error())
		}
		return res, nil
	})

	// ---------- AI ----------
	route("POST /api/ai/generate", func(r *http.Request, body any) (any, error) {
		b := obj(body)
		prompt := strings.TrimSpace(store.Str(b, "prompt"))
		if prompt == "" {
			return nil, bad(400, "prompt is empty")
		}
		var env, schema M
		if id := store.Str(b, "envId"); id != "" {
			env = store.GetEnv(id)
		}
		if env != nil && store.Str(b, "dbName") != "" {
			if db := findDB(env, store.Str(b, "dbName")); db != nil {
				s, err := DBSchema(env, db)
				if err != nil {
					return nil, bad(400, "cannot read database schema: "+shortErr(err))
				}
				schema = s
			}
		}
		lang := store.Str(b, "language")
		if lang == "" {
			lang = "zh-TW"
		}
		draft, err := ai.Generate(prompt, env, store.Obj(b, "flow"), schema, lang)
		if err != nil {
			return nil, bad(400, err.Error())
		}
		draft["nodes"], draft["edges"] = steps.ToGraph(store.List(draft, "steps"))
		return draft, nil
	})
	route("GET /api/ai/guide", func(r *http.Request, _ any) (any, error) { return M{"guide": steps.NodeGuide}, nil })

	// ---------- settings ----------
	route("GET /api/settings", func(r *http.Request, _ any) (any, error) { return settings(), nil })
	route("PUT /api/settings", func(r *http.Request, body any) (any, error) {
		if _, err := store.SaveSettings(obj(body)); err != nil {
			return nil, err
		}
		return settings(), nil
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 404, M{"detail": "Not Found"})
	})
}

// MCPCommand is the command that registers ClearTestFlow with Claude Code.
func MCPCommand() string {
	exe, _ := os.Executable()
	return `claude mcp add --scope user cleartestflow -- "` + exe + `" -mcp`
}

func settings() M {
	s := store.GetSettings(false)
	s["aiKeyFromEnv"] = os.Getenv("ANTHROPIC_API_KEY") != ""
	s["mcpCommand"] = MCPCommand()
	return s
}

func stats() M {
	all := store.ListRuns("", 2000)
	flows := store.ListFlows()
	now := time.Now()
	today := now.Format("2006-01-02")
	weekStart := now.AddDate(0, 0, -6).Format("2006-01-02")
	runsToday, week, finished, passed, running := 0, 0, 0, 0, 0
	var durSum, durN float64
	for _, r := range all {
		started := store.Str(r, "startedAt")
		st := store.Str(r, "status")
		if st == "running" {
			running++
		}
		if strings.HasPrefix(started, today) {
			runsToday++
		}
		if started < weekStart {
			continue
		}
		week++
		if st == "passed" || st == "failed" || st == "error" {
			finished++
			if st == "passed" {
				passed++
			}
			if d := store.Num(r, "durationMs", 0); d > 0 {
				durSum += d
				durN++
			}
		}
	}
	failing := 0
	for _, f := range flows {
		if s := store.Str(store.Obj(f, "lastRun"), "status"); s == "failed" || s == "error" {
			failing++
		}
	}
	var passRate, avg any
	if finished > 0 {
		passRate = int(math.Round(100 * float64(passed) / float64(finished)))
	}
	if durN > 0 {
		avg = int(durSum / durN)
	}
	return M{"flows": len(flows), "runsToday": runsToday, "runsWeek": week, "passRate": passRate, "avgMs": avg,
		"failingFlows": failing, "library": len(store.ListLibrary()), "environments": len(store.ListEnvs()),
		"maps": len(codemap.List()), "running": running}
}
