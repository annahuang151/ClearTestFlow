// Package steps holds the node guide and turns step lists into canvas graphs.
package steps

import (
	"encoding/json"
	"fmt"
	"strings"

	"cleartestflow/internal/store"
)

type M = store.M

// NodeGuide documents node types, config fields, operators and variables (for AI and MCP).
const NodeGuide = `Node types and their ` + "`config`" + ` objects (JSON):

http  – call an HTTP API.
  {"method":"GET|POST|PUT|PATCH|DELETE", "url":"/api/orders/{{orderId}}" (relative = env baseUrl),
   "headers":[{"key":"Authorization","value":"Bearer {{token}}"}], "query":[{"key":"page","value":"1"}],
   "bodyType":"none|json|form|raw", "body":"{\"name\":\"x\"}" (json text), "form":[{"key":"k","value":"v"}],
   "assertions":[{"source":"status|body|header|time|text","path":"data.items[0].id","op":"equals","expected":"200"}],
   "extract":[{"name":"token","source":"body","path":"token"}]}
  Without a status assertion the step fails on HTTP >= 400.

ui    – one browser action (Playwright). Relative URLs use env uiUrl (or baseUrl).
  {"action":"open|click|dblclick|fill|type|press|select|check|uncheck|hover|wait|waitUrl|extract|download|upload|assert|screenshot",
   "url":"/login" (open only), "by":"role|label|text|placeholder|testid|css|xpath", "target":"button",
   "name":"Sign in" (role only), "value":"text to fill / key to press / option",
   "saveAs":"varName" (extract/download), "attribute":"href" (extract, optional),
   "assertions":[{"source":"text|visible|value|count|url|title","path":"optional css selector","op":"contains","expected":"Welcome"}]}
  Prefer by=role/label/placeholder/text over css. For a page check use action "assert" with assertions.

db    – run SQL on a connection defined in the environment.
  {"connection":"<db name>", "sql":"SELECT status FROM orders WHERE id = {{orderId}}",
   "assertions":[{"source":"rows","path":"status","op":"equals","expected":"PAID"},
                 {"source":"rowCount","path":"","op":"equals","expected":"1"}],
   "extract":[{"name":"orderStatus","source":"rows","path":"status"}],
   "transaction":false (optional; default runs inside a transaction)}
  path on rows: "COLUMN" = first row, "rows[2].COLUMN", "rowCount", "affected".
  Use "transaction":false for statements SQL Server refuses inside a transaction (CREATE DATABASE … AS SNAPSHOT,
  RESTORE DATABASE, ALTER DATABASE). RESTORE needs exclusive access: run it on a connection to master.
  It fails when the flow's Database changes setting is "rollback" and earlier steps left an open transaction.

Each step may also have "onFail":"continue" (keep going when it fails; default "stop") and "disabled":true (skip it).

wait   – {"ms":1000}
setVar – {"vars":[{"key":"name","value":"{{$randomString(6)}}"}]}
assert – compare values: {"assertions":[{"source":"expr","path":"{{total}}","op":"greaterThan","expected":"0"}]}
log    – {"message":"order {{orderId}} created"}

Operators: equals, notEquals, contains, notContains, greaterThan, lessThan, greaterOrEqual, lessOrEqual,
exists, notExists, isEmpty, isNotEmpty, matches (regex), in (comma list).
Variables: {{name}} (set by extract/saveAs/setVar), {{env.KEY}}, {{secret.KEY}} (never write secret values),
functions {{$uuid}} {{$timestamp}} {{$now(%Y-%m-%d)}} {{$today(1)}} {{$randomInt(1,100)}} {{$randomString(8)}} {{$randomEmail}}.`

var stepFlags = []string{"onFail", "disabled"}

// Normalize parses config_json, drops unusable configs and fills labels.
func Normalize(data M) M {
	out := []any{}
	var problems []string
	for i, s := range store.Objs(data, "steps") {
		raw, has := s["config_json"]
		if !has {
			raw = s["config"]
		}
		cfg := M{}
		switch r := raw.(type) {
		case string:
			if json.Unmarshal([]byte(r), &cfg) != nil {
				problems = append(problems, fmt.Sprintf("step %d config is not valid JSON", i+1))
				cfg = M{}
			}
		case map[string]any:
			cfg = r
		case nil:
		default:
			problems = append(problems, fmt.Sprintf("step %d config is not valid JSON", i+1))
		}
		label := store.Str(s, "label")
		if label == "" {
			label = store.Str(s, "type")
		}
		step := M{"type": s["type"], "label": label, "config": cfg}
		for _, k := range stepFlags {
			if v, ok := s[k]; ok {
				step[k] = v
			} else if v, ok := cfg[k]; ok {
				step[k] = v
				delete(cfg, k)
			}
		}
		out = append(out, step)
	}
	notes := store.Str(data, "notes")
	if len(problems) > 0 {
		if notes != "" {
			notes += "\n"
		}
		notes += strings.Join(problems, "; ")
	}
	name := store.Str(data, "name")
	if name == "" {
		name = "AI flow"
	}
	return M{"name": name, "description": store.Str(data, "description"), "steps": out, "notes": notes}
}

// ToGraph lays steps out as Start → steps → End nodes and edges.
func ToGraph(steps []any) ([]any, []any) {
	pos := func(i int) M { return M{"x": 0.0, "y": float64(120 * i)} }
	nodes := []any{M{"id": store.NewID("n"), "type": "start", "position": pos(0), "data": M{"label": "Start"}}}
	for i, x := range steps {
		s, _ := x.(map[string]any)
		label := store.Str(s, "label")
		if label == "" {
			label = store.Str(s, "type")
		}
		cfg := store.Obj(s, "config")
		if cfg == nil {
			cfg = M{}
		}
		data := M{"label": label, "config": cfg}
		for _, k := range stepFlags {
			if v, ok := s[k]; ok {
				data[k] = v
			}
		}
		nodes = append(nodes, M{"id": store.NewID("n"), "type": s["type"], "position": pos(i + 1), "data": data})
	}
	nodes = append(nodes, M{"id": store.NewID("n"), "type": "end", "position": pos(len(steps) + 1), "data": M{"label": "End"}})
	edges := []any{}
	for i := 0; i+1 < len(nodes); i++ {
		edges = append(edges, M{"id": store.NewID("e"), "source": nodes[i].(M)["id"], "target": nodes[i+1].(M)["id"]})
	}
	return nodes, edges
}
