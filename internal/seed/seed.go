// Package seed creates first-start sample data: a Demo Shop environment, two flows and two code maps.
package seed

import (
	"encoding/json"
	"strings"

	"cleartestflow/internal/codemap"
	"cleartestflow/internal/demo"
	"cleartestflow/internal/steps"
	"cleartestflow/internal/store"
)

type M = store.M

func h(method, url, label string, body any, headers []any, assertions, extract []any) M {
	bodyText, bodyType := "", "none"
	switch b := body.(type) {
	case M:
		raw, _ := json.MarshalIndent(b, "", "  ")
		bodyText, bodyType = string(raw), "json"
	case string:
		if b != "" {
			bodyText, bodyType = b, "json"
		}
	}
	return M{"type": "http", "label": label, "config": M{"method": method, "url": url, "headers": orEmpty(headers),
		"query": []any{}, "bodyType": bodyType, "body": bodyText, "assertions": orEmpty(assertions), "extract": orEmpty(extract)}}
}

func orEmpty(l []any) []any {
	if l == nil {
		return []any{}
	}
	return l
}

func a(source, path, op, expected string) M {
	return M{"source": source, "path": path, "op": op, "expected": expected}
}

func ex(name, source, path string) M { return M{"name": name, "source": source, "path": path} }

func auth() []any {
	return []any{M{"key": "Authorization", "value": "Bearer {{token}}", "enabled": true}}
}

func ui(label string, cfg M) M { return M{"type": "ui", "label": label, "config": cfg} }

func db(label, sql string, assertions []any) M {
	return M{"type": "db", "label": label, "config": M{"connection": "demo", "sql": sql, "assertions": orEmpty(assertions), "extract": []any{}}}
}

func order(label, body, status string, withAuth bool, extra ...any) M {
	var hd []any
	if withAuth {
		hd = auth()
	}
	return h("POST", "/api/orders", label, body, hd, append([]any{a("status", "", "equals", status)}, extra...), nil)
}

func flowSettings() M {
	return M{"stopOnFail": true, "dbMode": "commit", "screenshots": "every", "video": true}
}

// IfEmpty creates the demo environment and flows when nothing exists yet.
func IfEmpty() {
	if len(store.ListEnvs()) > 0 || len(store.ListFlows()) > 0 {
		return
	}
	env, err := store.SaveEnv(M{
		"name":      "Demo Shop (local)",
		"color":     "#8BD46B",
		"variables": []any{M{"key": "baseUrl", "value": demo.BaseURL()}, M{"key": "username", "value": "demo"}},
		"databases": []any{M{"name": "demo", "driver": "sqlite", "path": "demo.db"}},
		"secrets":   []any{M{"name": "password", "value": "demo123"}},
	})
	if err != nil {
		return
	}
	apiSteps := []any{
		h("POST", "/api/login", "Sign in", M{"username": "{{env.username}}", "password": "{{secret.password}}"}, nil,
			[]any{a("status", "", "equals", "200"), a("body", "token", "isNotEmpty", "")},
			[]any{ex("token", "body", "token")}),
		h("GET", "/api/products", "List products", nil, nil,
			[]any{a("body", "length", "greaterThan", "0")}, []any{ex("productId", "body", "[0].id")}),
		M{"type": "setVar", "label": "Pick quantity", "config": M{"vars": []any{M{"key": "qty", "value": "{{$randomInt(1,3)}}"}}}},
		h("POST", "/api/orders", "Create order", "{\n  \"productId\": {{productId}},\n  \"qty\": {{qty}}\n}", auth(),
			[]any{a("status", "", "equals", "200"), a("body", "status", "equals", "NEW")},
			[]any{ex("orderId", "body", "id"), ex("total", "body", "total")}),
		db("Order row is NEW", "SELECT id, status, qty, total FROM orders WHERE id = {{orderId}}",
			[]any{a("rowCount", "", "equals", "1"), a("rows", "status", "equals", "NEW"), a("rows", "qty", "equals", "{{qty}}")}),
		h("POST", "/api/orders/{{orderId}}/pay", "Pay order", nil, auth(), []any{a("body", "status", "equals", "PAID")}, nil),
		db("Order row is PAID", "SELECT status FROM orders WHERE id = {{orderId}}", []any{a("rows", "status", "equals", "PAID")}),
		h("POST", "/api/orders/{{orderId}}/pay", "Paying twice is refused", nil, auth(),
			[]any{a("status", "", "equals", "409"), a("body", "detail", "contains", "PAID")}, nil),
	}
	nodes, edges := steps.ToGraph(apiSteps)
	_, _ = store.SaveFlow(M{"name": "Demo · API order lifecycle",
		"description": "Sign in by API, create an order, check the database row, pay it and make sure it cannot be paid twice.",
		"tags":        []any{"demo", "api", "db"}, "nodes": nodes, "edges": edges, "settings": flowSettings(), "defaultEnvId": env["id"]})

	uiSteps := []any{
		ui("Open sign-in page", M{"action": "open", "url": "/login"}),
		ui("Enter username", M{"action": "fill", "by": "label", "target": "Username", "value": "{{env.username}}"}),
		ui("Enter password", M{"action": "fill", "by": "label", "target": "Password", "value": "{{secret.password}}"}),
		ui("Click Sign in", M{"action": "click", "by": "role", "target": "button", "name": "Sign in",
			"assertions": []any{a("url", "", "contains", "/demo/orders")}}),
		ui("Choose Headphones", M{"action": "select", "by": "label", "target": "Product", "value": "3"}),
		ui("Quantity 2", M{"action": "fill", "by": "label", "target": "Quantity", "value": "2"}),
		ui("Create order", M{"action": "click", "by": "role", "target": "button", "name": "Create order"}),
		ui("Success message shown", M{"action": "assert", "by": "role", "target": "status",
			"assertions": []any{a("text", "", "matches", `Order #\d+ created`)}}),
		M{"type": "db", "label": "Latest order in DB", "config": M{"connection": "demo",
			"sql":        "SELECT id, product_id, qty, total, status FROM orders WHERE username = '{{env.username}}' ORDER BY id DESC LIMIT 1",
			"assertions": []any{a("rows", "product_id", "equals", "3"), a("rows", "total", "equals", "178"), a("rows", "status", "equals", "NEW")},
			"extract":    []any{ex("orderId", "rows", "id")}}},
		ui("Row shows NEW", M{"action": "assert", "assertions": []any{a("text", `tr[data-order="{{orderId}}"] .status`, "equals", "NEW")}}),
	}
	nodes, edges = steps.ToGraph(uiSteps)
	_, _ = store.SaveFlow(M{"name": "Demo · Create order in the browser",
		"description": "Sign in through the web page, create an order with the form and verify both the screen and the database.",
		"tags":        []any{"demo", "ui", "db"}, "nodes": nodes, "edges": edges, "settings": flowSettings(), "defaultEnvId": env["id"]})
}

// MapsSeedVersion grows when the example maps change; older copies are replaced.
const MapsSeedVersion = 3

// MapsOnce writes the two example code maps of the demo shop.
func MapsOnce() {
	settings := store.GetSettings(false)
	have := store.Num(settings, "mapsSeedVersion", 0)
	if have == 0 && store.Truthy(settings, "mapsSeeded") {
		have = 1
	}
	if have >= MapsSeedVersion {
		return
	}
	first := !store.Truthy(settings, "mapsSeeded")
	_, _ = store.SaveSettings(M{"mapsSeeded": true, "mapsSeedVersion": MapsSeedVersion})
	existing := codemap.List()
	if first && len(existing) > 0 {
		return
	}
	for _, m := range existing {
		if n := store.Str(m, "name"); n == "Demo · Place an order" || n == "Demo · Auto restock" {
			codemap.Delete(store.Str(m, "id"))
		}
	}
	var envID any
	for _, e := range store.ListEnvs() {
		if store.Str(e, "name") == "Demo Shop (local)" {
			envID = e["id"]
		}
	}
	environment := M{"name": "Demo Shop (local)",
		"variables": []any{M{"key": "baseUrl", "value": demo.BaseURL()}, M{"key": "username", "value": "demo"}},
		"secrets":   []any{M{"name": "password", "hint": "demo123 (users in demo/shop.go)"}},
		"databases": []any{M{"name": "demo", "driver": "sqlite", "path": "demo.db"}}}
	setups := []any{
		M{"id": "login-api", "label": "Sign in by API", "steps": []any{
			h("POST", "/api/login", "Sign in", M{"username": "{{env.username}}", "password": "{{secret.password}}"}, nil,
				[]any{a("status", "", "equals", "200")}, []any{ex("token", "body", "token")})}},
		M{"id": "login-ui", "label": "Sign in on the web page", "steps": []any{
			ui("Open sign-in page", M{"action": "open", "url": "/login"}),
			ui("Enter username", M{"action": "fill", "by": "label", "target": "Username", "value": "{{env.username}}"}),
			ui("Enter password", M{"action": "fill", "by": "label", "target": "Password", "value": "{{secret.password}}"}),
			ui("Click Sign in", M{"action": "click", "by": "role", "target": "button", "name": "Sign in"})}},
	}
	f := "demo/shop.go"
	n := map[string]M{
		"page": {"layer": "ui", "label": "Orders page form", "file": f, "line": 280, "entry": true, "needs": []any{"login-ui"},
			"anchor": "<button type='submit'>Create order</button></form>",
			"detail": "Product dropdown, quantity box and the Create order button.",
			"tests": []any{ui("Choose Headphones", M{"action": "select", "by": "label", "target": "Product", "value": "3"}),
				ui("Quantity 2", M{"action": "fill", "by": "label", "target": "Quantity", "value": "2"}),
				ui("Click Create order", M{"action": "click", "by": "role", "target": "button", "name": "Create order"}),
				ui("Success message shown", M{"action": "assert", "by": "role", "target": "status",
					"assertions": []any{a("text", "", "matches", `Order #\d+ created`)}})}},
		"form": {"layer": "api", "label": "POST /orders (form)", "file": f, "line": 285, "anchor": "func ordersSubmit(",
			"detail": "Form handler. Reads the session cookie, then calls the shared order code."},
		"api": {"layer": "api", "label": "POST /api/orders", "file": f, "line": 138, "entry": true, "needs": []any{"login-api"},
			"anchor": "func apiCreateOrder(", "detail": "JSON API for the same order. Needs a bearer token.",
			"tests": []any{order("Create order by API", `{"productId": 3, "qty": 2}`, "200", true, a("body", "status", "equals", "NEW"))}},
		"read": {"layer": "api", "label": "GET /api/orders/{id}", "file": f, "line": 154, "entry": true, "needs": []any{"login-api"},
			"anchor": "func apiGetOrder(", "detail": "Reads one order by id. Checks the token but not who owns the order.",
			"question": "Any signed-in user can read any order by its id, including other users' orders. Is that intended?",
			"tests": []any{h("GET", "/api/orders/1", "Read order 1 (current behavior)", nil, auth(),
				[]any{a("status", "", "equals", "200")}, nil)}},
		"token": {"layer": "logic", "label": "Check bearer token", "file": f, "line": 60, "anchor": "func userFromToken(",
			"detail": "Looks the token up in the signed-in sessions."},
		"create": {"layer": "logic", "label": "Validate qty and product", "file": f, "line": 72, "anchor": "func createOrder(",
			"detail": "Quantity must be 1 or more and the product must exist."},
		"stock": {"layer": "logic", "label": "Stock check", "file": f, "line": 86, "anchor": "if stock < qty && qty <= 100 {",
			"detail": "Compares the quantity with the stock on hand."},
		"restock": {"layer": "db", "label": "Restock +100", "file": f, "line": 87, "needs": []any{"login-api"},
			"anchor":     "UPDATE products SET stock = stock + 100",
			"conditions": []any{"Sets the Headphones stock to 1 in the demo database"},
			"detail":     "UPDATE products: adds 100 to stock when an order of up to 100 does not fit.",
			"tests": []any{db("Set Headphones stock to 1", "UPDATE products SET stock = 1 WHERE id = 3", nil),
				order("Order 2 Headphones", `{"productId": 3, "qty": 2}`, "200", true),
				db("Stock is 1 + 100 - 2", "SELECT stock FROM products WHERE id = 3", []any{a("rows", "stock", "equals", "99")})}},
		"insert": {"layer": "db", "label": "INSERT orders", "file": f, "line": 91,
			"anchor": "INSERT INTO orders(username,product_id,qty,total,status)",
			"detail": "Writes the order row with status NEW and the total price.",
			"tests": []any{db("Latest order is NEW", "SELECT status FROM orders WHERE username = '{{env.username}}' ORDER BY id DESC LIMIT 1",
				[]any{a("rows", "status", "equals", "NEW")})}},
		"stockdown": {"layer": "db", "label": "UPDATE products.stock", "file": f, "line": 97,
			"anchor": "UPDATE products SET stock = stock - ?", "detail": "Takes the ordered quantity off the stock.",
			"tests": []any{db("Stock is not negative", "SELECT MIN(stock) AS low FROM products", []any{a("rows", "low", "greaterOrEqual", "0")})}},
		"ok": {"layer": "outcome", "label": "Order created (NEW)", "detail": "The page shows \"Order #N created\"; the API returns the order."},
		"e401": {"layer": "outcome", "label": "401 missing token", "file": f, "line": 63, "anchor": `fail(401, "missing token")`,
			"tests": []any{order("Order without token", `{"productId": 3, "qty": 1}`, "401", false)}},
		"e400": {"layer": "outcome", "label": "400 qty below 1", "file": f, "line": 74, "needs": []any{"login-api"},
			"anchor": `"qty must be at least 1"`, "tests": []any{order("Order qty 0", `{"productId": 3, "qty": 0}`, "400", true)}},
		"e404": {"layer": "outcome", "label": "404 unknown product", "file": f, "line": 84, "needs": []any{"login-api"},
			"anchor": `"product not found"`, "tests": []any{order("Order product 999", `{"productId": 999, "qty": 1}`, "404", true)}},
		"e409": {"layer": "outcome", "label": "409 not enough stock", "file": f, "line": 89, "needs": []any{"login-api"},
			"anchor": `"not enough stock"`, "tests": []any{order("Order qty 500", `{"productId": 3, "qty": 500}`, "409", true)}},
	}
	pick := func(keys []string, extra map[string]M) []any {
		out := []any{}
		for _, k := range keys {
			node := store.Clone(n[k])
			node["id"] = k
			for ek, ev := range extra[k] {
				node[ek] = ev
			}
			out = append(out, node)
		}
		return out
	}
	e := func(src, tgt, label string) M { return M{"source": src, "target": tgt, "label": label} }
	featureEdges := []M{e("page", "form", ""), e("form", "create", ""), e("api", "token", ""), e("token", "e401", "no or bad token"),
		e("token", "create", ""), e("create", "e400", "qty < 1"), e("create", "e404", "product not found"),
		e("create", "stock", ""), e("stock", "restock", "stock < qty ≤ 100"),
		e("stock", "e409", "qty > stock and > 100"), e("stock", "insert", "enough stock"),
		e("restock", "insert", ""), e("insert", "stockdown", ""), e("stockdown", "ok", "")}
	repo := "demo-src"
	base := func(m M) M {
		m["setups"] = store.Clone(setups)
		m["environment"] = store.Clone(environment)
		m["defaultEnvId"] = envID
		return m
	}
	all := []any{}
	for _, x := range featureEdges {
		all = append(all, x)
	}
	all = append(all, e("read", "token", ""))
	_, _ = codemap.Save(base(M{
		"kind": "feature", "name": "Demo · Place an order",
		"description": "Every path an order takes in the demo shop, from the page or the API down to the tables, with each error it can return.",
		"source":      M{"repoPath": repo, "feature": "Place an order"},
		"nodes": pick([]string{"page", "form", "api", "read", "token", "create", "stock", "restock", "insert", "stockdown",
			"ok", "e401", "e400", "e404", "e409"}, nil),
		"edges": all,
		"notes": "Example map. Real maps are drawn by Claude Code reading your project through MCP."}))

	changeEdges := []any{}
	for _, x := range featureEdges {
		t, s := store.Str(x, "target"), store.Str(x, "source")
		if t == "e401" || t == "e400" || t == "e404" || t == "stockdown" || t == "ok" || s == "stockdown" {
			continue
		}
		changeEdges = append(changeEdges, x)
	}
	_, _ = codemap.Save(base(M{
		"kind": "changes", "name": "Demo · Auto restock",
		"description": "An example branch: orders that do not fit the stock used to fail; now small orders restock the product first.",
		"source": M{"repoPath": repo, "branch": "feat/auto-restock", "base": "main", "feature": "Restock instead of refusing small orders",
			"files": []any{M{"path": f, "change": "modified", "nodes": []any{"stock", "restock", "e409"}}}},
		"spec": M{"title": "Auto restock", "source": "openspec/changes/auto-restock/specs/orders/spec.md (example)",
			"requirements": []any{
				M{"id": "R1", "title": "Small orders restock instead of failing", "change": "added",
					"text": "When stock is short and the quantity is 100 or less, the system SHALL add 100 to the stock and accept the order.",
					"scenarios": []any{M{"name": "Order more than the stock", "given": "Headphones stock is 1",
						"when": "a user orders 2 Headphones", "then": "the order is created and the stock is 99"}}},
				M{"id": "R2", "title": "Large orders are still refused", "change": "modified",
					"text": "When stock is short and the quantity is above 100, the system SHALL answer 409.",
					"scenarios": []any{M{"name": "Order 500", "given": "Headphones stock is below 500",
						"when": "a user orders 500", "then": "the answer is 409 \"not enough stock\""}}},
				M{"id": "R3", "title": "Restocks are logged for purchasing", "change": "added",
					"text": "Every automatic restock SHALL be written to a restock log.",
					"scenarios": []any{M{"name": "Restock is logged", "given": "an order triggers a restock",
						"when": "the order is saved", "then": "a row is added to restock_log"}}}}},
		"nodes": pick([]string{"page", "form", "api", "token", "create", "stock", "restock", "insert", "e409"}, map[string]M{
			"stock": {"change": "modified", "requirements": []any{"R1", "R2"},
				"changeNote": "Before: any order above stock returned 409. Now: orders of up to 100 restock first."},
			"restock": {"change": "added", "requirements": []any{"R1"},
				"changeNote": "New step: adds 100 to the stock before the order is written."},
			"e409": {"change": "modified", "requirements": []any{"R2"},
				"changeNote": "Now only when the quantity is above the stock and above 100."}}),
		"edges": changeEdges,
		"notes": "Example map. Ask Claude Code to draw the changes of your own branch."}))
}

// FixMovedPaths rewrites saved paths that still point into the data folder's old location
// (SQLite files in environments and maps, code map repoPath) after the app folder was moved.
func FixMovedPaths() {
	fixDBs := func(dbs []M) bool {
		changed := false
		for _, d := range dbs {
			if strings.ToLower(store.Str(d, "driver")) != "sqlite" {
				continue
			}
			for _, k := range []string{"path", "database"} {
				if p, ok := store.MovedDataPath(store.Str(d, k)); ok {
					d[k] = p
					changed = true
				}
			}
		}
		return changed
	}
	for _, e := range store.ListEnvs() {
		if fixDBs(store.Objs(e, "databases")) {
			_, _ = store.SaveEnv(e)
		}
	}
	for _, item := range codemap.List() {
		m := codemap.Get(store.Str(item, "id"))
		if m == nil {
			continue
		}
		changed := fixDBs(store.Objs(store.Obj(m, "environment"), "databases"))
		if src := store.Obj(m, "source"); src != nil {
			if p, ok := store.MovedDataPath(store.Str(src, "repoPath")); ok {
				src["repoPath"] = p
				changed = true
			}
		}
		if changed {
			_, _ = codemap.Save(m)
		}
	}
}
