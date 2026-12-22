// Package mcp is the stdio MCP server (ClearTestFlow.exe -mcp) so an AI assistant can build and run flows.
// It works on the same data folder as the window; the window picks changes up by watching the folder.
// Nothing but JSON-RPC may be written to stdout.
package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"

	"cleartestflow/internal/api"
	"cleartestflow/internal/steps"
	"cleartestflow/internal/store"
)

type M = store.M

func schema(props M, required ...string) M {
	s := M{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var (
	str     = M{"type": "string"}
	boolean = M{"type": "boolean"}
	object  = M{"type": "object"}
	objects = M{"type": "array", "items": M{"type": "object"}}
	strs    = M{"type": "array", "items": M{"type": "string"}}
)

var tools = []M{
	{"name": "cleartestflow_guide", "description": "Node types, config fields, operators and variable syntax. Read before building flows.",
		"inputSchema": schema(M{})},
	{"name": "list_flows", "description": "List saved test flows with their last run status.", "inputSchema": schema(M{})},
	{"name": "get_flow", "description": "Get one flow with all nodes and edges.", "inputSchema": schema(M{"id": str}, "id")},
	{"name": "save_flow",
		"description": "Create or update a flow. Give `steps` (list of {type,label,config,onFail?,disabled?}; laid out top-to-bottom between Start and End) " +
			"or full `nodes`/`edges`. Pass `id` to update an existing flow. `defaultEnvId` is the environment the window selects " +
			"when the flow is opened and run_flow uses when no envId is given. Unknown fields are refused, nothing is dropped silently.",
		"inputSchema": schema(M{"id": str, "name": str, "description": str, "steps": objects, "nodes": objects, "edges": objects,
			"settings": object, "variables": objects, "defaultEnvId": str, "tags": strs}, "name")},
	{"name": "list_environments", "description": "Environments with variable names/values, secret names (no values) and database connections.",
		"inputSchema": schema(M{})},
	{"name": "list_api_library", "description": "Captured API endpoints. Optional text filter on path/name.",
		"inputSchema": schema(M{"query": str})},
	{"name": "db_schema", "description": "Tables and columns of a database connection in an environment.",
		"inputSchema": schema(M{"envId": str, "name": str}, "envId", "name")},
	{"name": "run_flow", "description": "Run a flow and wait for the result (max 10 min). Returns status and failed steps. " +
		"The ClearTestFlow window, if open, shows the run live.",
		"inputSchema": schema(M{"id": str, "envId": str, "headed": boolean}, "id")},
	{"name": "code_map_guide",
		"description": "How to draw a code map (feature path or branch changes) for the user to pick what to test. Read before save_code_map.",
		"inputSchema": schema(M{})},
	{"name": "list_code_maps", "description": "Saved code maps (kind feature or changes).", "inputSchema": schema(M{})},
	{"name": "get_code_map", "description": "One code map with nodes, edges, setups and whether its commit is still HEAD.",
		"inputSchema": schema(M{"id": str}, "id")},
	{"name": "save_code_map",
		"description": "Create or update a code map (pass id to update). The user opens it in ClearTestFlow > Code maps. " +
			"The answer has locationCheck (fix nodes listed in problems) and gaps (spec vs code).",
		"inputSchema": schema(M{"id": str, "kind": M{"type": "string", "enum": []string{"feature", "changes"}},
			"name": str, "description": str, "source": object, "setups": objects, "nodes": objects, "edges": objects,
			"spec": object, "environment": object, "defaultEnvId": str, "notes": str}, "kind", "name", "nodes", "edges")},
	{"name": "code_map_to_flow",
		"description": "Turn selected code-map nodes into a saved test flow (their setups first, then their tests).",
		"inputSchema": schema(M{"id": str, "nodes": strs, "name": str, "withSetup": boolean, "withQuestions": boolean}, "id", "nodes")},
	{"name": "get_run", "description": "Full result of a run: per-step status, requests/responses, assertions.",
		"inputSchema": schema(M{"runId": str}, "runId")},
}

func get(path string) (M, error) {
	v, err := api.Call("GET", path, nil)
	if err != nil {
		return nil, err
	}
	m, _ := v.(map[string]any)
	return m, nil
}

// checkArgs refuses arguments the tool does not have, so a typo or an unsupported option is not ignored.
func checkArgs(tool string, args M) error {
	for _, t := range tools {
		if t["name"] != tool {
			continue
		}
		allowed := []string{}
		for k := range store.Obj(store.Obj(t, "inputSchema"), "properties") {
			allowed = append(allowed, k)
		}
		sort.Strings(allowed)
		if bad := steps.Unknown(args, allowed); len(bad) > 0 {
			return fmt.Errorf("%s does not have: %s. It accepts: %s", tool, strings.Join(bad, ", "), strings.Join(allowed, ", "))
		}
	}
	return nil
}

func checkFlow(args M) error {
	problems := steps.CheckSettings(store.Obj(args, "settings"))
	if args["steps"] != nil {
		problems = append(problems, steps.CheckSteps(store.List(args, "steps"))...)
	} else {
		problems = append(problems, steps.CheckNodes(store.List(args, "nodes"))...)
	}
	if id := store.Str(args, "defaultEnvId"); id != "" && store.GetEnv(id) == nil {
		problems = append(problems, "defaultEnvId: no environment has the id "+id+" (see list_environments)")
	}
	if len(problems) > 0 {
		return fmt.Errorf("the flow was not saved:\n- %s", strings.Join(problems, "\n- "))
	}
	return nil
}

func esc(s string) string { return url.PathEscape(s) }

func summarizeRun(run M) M {
	nodes := map[string]M{}
	for _, n := range store.Objs(store.Obj(run, "flow"), "nodes") {
		nodes[store.Str(n, "id")] = n
	}
	list := []M{}
	results := store.Obj(run, "results")
	for _, n := range store.Objs(store.Obj(run, "flow"), "nodes") {
		id := store.Str(n, "id")
		r := store.Obj(results, id)
		if r == nil {
			continue
		}
		item := M{"node": id, "label": store.Obj(nodes[id], "data")["label"], "status": r["status"], "ms": r["durationMs"]}
		if store.Str(r, "status") != "passed" {
			if e := r["error"]; e != nil && e != "" {
				item["error"] = e
			} else {
				item["error"] = r["reason"]
			}
		}
		list = append(list, item)
	}
	return M{"runId": run["id"], "status": run["status"], "durationMs": run["durationMs"],
		"summary": run["summary"], "steps": list, "variables": run["variables"]}
}

func call(name string, args M) (any, error) {
	switch name {
	case "cleartestflow_guide":
		return steps.NodeGuide, nil
	case "list_flows":
		return api.Call("GET", "/api/flows", nil)
	case "get_flow":
		return api.Call("GET", "/api/flows/"+esc(store.Str(args, "id")), nil)
	case "save_flow":
		flow := M{}
		if id := store.Str(args, "id"); id != "" {
			f, err := get("/api/flows/" + esc(id))
			if err != nil {
				return nil, err
			}
			flow = f
		}
		if err := checkFlow(args); err != nil {
			return nil, err
		}
		for _, k := range []string{"name", "description", "settings", "variables", "nodes", "edges", "defaultEnvId", "tags"} {
			if v, has := args[k]; has {
				flow[k] = v
			}
		}
		if s, has := args["steps"]; has && s != nil {
			norm := steps.Normalize(M{"steps": s})
			flow["nodes"], flow["edges"] = steps.ToGraph(store.List(norm, "steps"))
		}
		var saved any
		var err error
		if id := store.Str(flow, "id"); id != "" {
			saved, err = api.Call("PUT", "/api/flows/"+esc(id), flow)
		} else {
			saved, err = api.Call("POST", "/api/flows", flow)
		}
		if err != nil {
			return nil, err
		}
		s, _ := saved.(map[string]any)
		return M{"id": s["id"], "name": s["name"], "nodes": len(store.List(s, "nodes")),
			"open": "ClearTestFlow window > Flows > " + store.Str(s, "name")}, nil
	case "list_environments":
		return api.Call("GET", "/api/environments", nil)
	case "list_api_library":
		q := strings.ToLower(store.Str(args, "query"))
		v, err := api.Call("GET", "/api/library", nil)
		if err != nil {
			return nil, err
		}
		out := []M{}
		items, _ := v.([]any)
		for _, x := range items {
			it, _ := x.(map[string]any)
			if q != "" && !strings.Contains(strings.ToLower(store.Str(it, "path")+" "+store.Str(it, "name")), q) {
				continue
			}
			pick := M{}
			for _, k := range []string{"id", "method", "host", "path", "name", "bodyType", "body", "status", "responseSample"} {
				pick[k] = it[k]
			}
			out = append(out, pick)
			if len(out) >= 80 {
				break
			}
		}
		return out, nil
	case "db_schema":
		return api.Call("GET", "/api/environments/"+esc(store.Str(args, "envId"))+"/db-schema?name="+url.QueryEscape(store.Str(args, "name")), nil)
	case "run_flow":
		envID := store.Str(args, "envId")
		if envID == "" {
			envID = store.Str(store.GetFlow(store.Str(args, "id")), "defaultEnvId")
		}
		v, err := api.Call("POST", "/api/flows/"+esc(store.Str(args, "id"))+"/run",
			M{"envId": envID, "headed": store.Truthy(args, "headed"), "trigger": "mcp"})
		if err != nil {
			return nil, err
		}
		rid := store.Str(v.(map[string]any), "runId")
		deadline := time.Now().Add(10 * time.Minute)
		for time.Now().Before(deadline) {
			run, err := get("/api/runs/" + esc(rid))
			if err != nil {
				return nil, err
			}
			if st := store.Str(run, "status"); st != "running" && st != "" {
				return summarizeRun(run), nil
			}
			time.Sleep(time.Second)
		}
		return M{"runId": rid, "status": "still running"}, nil
	case "code_map_guide":
		m, err := get("/api/maps/guide")
		if err != nil {
			return nil, err
		}
		return m["guide"], nil
	case "list_code_maps":
		return api.Call("GET", "/api/maps", nil)
	case "get_code_map":
		return api.Call("GET", "/api/maps/"+esc(store.Str(args, "id")), nil)
	case "save_code_map":
		m := M{}
		if id := store.Str(args, "id"); id != "" {
			old, err := get("/api/maps/" + esc(id))
			if err != nil {
				return nil, err
			}
			m = old
		}
		for k, v := range args {
			m[k] = v
		}
		v, err := api.Call("POST", "/api/maps", m)
		if err != nil {
			return nil, err
		}
		s, _ := v.(map[string]any)
		changed, questions := 0, 0
		for _, n := range store.Objs(s, "nodes") {
			if store.Str(n, "change") != "" {
				changed++
			}
			if store.Str(n, "question") != "" {
				questions++
			}
		}
		return M{"id": s["id"], "name": s["name"], "nodes": len(store.List(s, "nodes")), "changed": changed,
			"questions": questions, "locationCheck": s["locationCheck"], "gaps": s["gaps"],
			"open": "ClearTestFlow window > Code maps > " + store.Str(s, "name")}, nil
	case "code_map_to_flow":
		withSetup := true
		if v, has := args["withSetup"]; has {
			withSetup = store.IsTruthy(v)
		}
		v, err := api.Call("POST", "/api/maps/"+esc(store.Str(args, "id"))+"/to-flow", M{"nodes": args["nodes"],
			"name": store.Str(args, "name"), "withSetup": withSetup, "withQuestions": store.Truthy(args, "withQuestions")})
		if err != nil {
			return nil, err
		}
		out, _ := v.(map[string]any)
		if f := store.Obj(out, "flow"); f != nil {
			out["open"] = "ClearTestFlow window > Flows > " + store.Str(f, "name")
		}
		return out, nil
	case "get_run":
		return api.Call("GET", "/api/runs/"+esc(store.Str(args, "runId")), nil)
	}
	return nil, fmt.Errorf("unknown tool %s", name)
}

// Serve reads JSON-RPC requests line by line from in and answers on out.
func Serve(in io.Reader, out io.Writer) {
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	w := bufio.NewWriter(out)
	send := func(v any) {
		w.WriteString(marshal(v, ""))
		w.WriteByte('\n')
		w.Flush()
	}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var msg M
		if json.Unmarshal([]byte(line), &msg) != nil {
			continue
		}
		id, has := msg["id"]
		if !has || id == nil {
			continue
		}
		params := store.Obj(msg, "params")
		var result any
		switch store.Str(msg, "method") {
		case "initialize":
			pv := store.Str(params, "protocolVersion")
			if pv == "" {
				pv = "2025-06-18"
			}
			result = M{"protocolVersion": pv, "capabilities": M{"tools": M{}},
				"serverInfo": M{"name": "cleartestflow", "version": "0.2.0"}}
		case "tools/list":
			result = M{"tools": tools}
		case "tools/call":
			args := store.Obj(params, "arguments")
			if args == nil {
				args = M{}
			}
			var data any
			err := checkArgs(store.Str(params, "name"), args)
			if err == nil {
				data, err = call(store.Str(params, "name"), args)
			}
			if err != nil {
				result = M{"content": []M{{"type": "text", "text": "Error: " + err.Error()}}, "isError": true}
				break
			}
			text, isStr := data.(string)
			if !isStr {
				text = marshal(data, " ")
			}
			result = M{"content": []M{{"type": "text", "text": text}}}
		case "ping":
			result = M{}
		default:
			send(M{"jsonrpc": "2.0", "id": id, "error": M{"code": -32601, "message": "method not found"}})
			continue
		}
		send(M{"jsonrpc": "2.0", "id": id, "result": result})
	}
}

func marshal(v any, indent string) string {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	_ = enc.Encode(v)
	return strings.TrimRight(buf.String(), "\n")
}
