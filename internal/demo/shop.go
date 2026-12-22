// Package demo is a small shop served at /demo so new users can try UI, API and DB steps right away.
// Login: demo / demo123. Data lives in <data folder>/demo.db and is reset with POST /demo/api/reset.
// Stock refills itself, so the sample flows keep passing however often they run.
package demo

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

var (
	db     *sql.DB
	users  = map[string]string{"demo": "demo123"}
	tokens = map[string]string{}
	tokMu  sync.Mutex
)

type httpError struct {
	code int
	msg  string
}

func fail(code int, msg string) *httpError { return &httpError{code, msg} }

func reset() error {
	_, err := db.Exec(`
		DROP TABLE IF EXISTS orders; DROP TABLE IF EXISTS products;
		CREATE TABLE products(id INTEGER PRIMARY KEY, name TEXT, price REAL, stock INTEGER);
		CREATE TABLE orders(id INTEGER PRIMARY KEY AUTOINCREMENT, username TEXT, product_id INTEGER,
		                    qty INTEGER, total REAL, status TEXT, created_at TEXT DEFAULT CURRENT_TIMESTAMP);
		INSERT INTO products(id,name,price,stock) VALUES
		  (1,'Desk Lamp',29.5,40),(2,'Notebook',4.2,300),(3,'Headphones',89.0,12),(4,'Coffee Mug',9.9,75);`)
	return err
}

func newToken(user string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	t := hex.EncodeToString(b)
	tokMu.Lock()
	tokens[t] = user
	tokMu.Unlock()
	return t
}

func tokenUser(t string) string {
	tokMu.Lock()
	defer tokMu.Unlock()
	return tokens[t]
}

func userFromToken(r *http.Request) (string, *httpError) {
	auth := r.Header.Get("Authorization")
	if len(auth) < 7 || !strings.EqualFold(auth[:7], "bearer ") {
		return "", fail(401, "missing token")
	}
	user := tokenUser(strings.TrimSpace(auth[7:]))
	if user == "" {
		return "", fail(401, "invalid token")
	}
	return user, nil
}

func createOrder(user string, productID, qty int) (map[string]any, *httpError) {
	if qty < 1 {
		return nil, fail(400, "qty must be at least 1")
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, fail(500, err.Error())
	}
	defer tx.Rollback()
	var price float64
	var stock int
	if tx.QueryRow("SELECT price, stock FROM products WHERE id=?", productID).Scan(&price, &stock) != nil {
		return nil, fail(404, "product not found")
	}
	if stock < qty && qty <= 100 {
		_, _ = tx.Exec("UPDATE products SET stock = stock + 100 WHERE id=?", productID)
	} else if stock < qty {
		return nil, fail(409, "not enough stock")
	}
	res, err := tx.Exec("INSERT INTO orders(username,product_id,qty,total,status) VALUES(?,?,?,?, 'NEW')",
		user, productID, qty, round2(price*float64(qty)))
	if err != nil {
		return nil, fail(500, err.Error())
	}
	id, _ := res.LastInsertId()
	_, _ = tx.Exec("UPDATE products SET stock = stock - ? WHERE id=?", qty, productID)
	if err := tx.Commit(); err != nil {
		return nil, fail(500, err.Error())
	}
	return getOrder(int(id))
}

func getOrder(id int) (map[string]any, *httpError) {
	rows, err := queryRows("SELECT * FROM orders WHERE id=?", id)
	if err != nil {
		return nil, fail(500, err.Error())
	}
	if len(rows) == 0 {
		return nil, fail(404, "order not found")
	}
	return rows[0], nil
}

// ---------- JSON API ----------

func apiLogin(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	name, _ := body["username"].(string)
	pass, _ := body["password"].(string)
	if p, ok := users[name]; !ok || p != pass {
		sendError(w, fail(401, "wrong username or password"))
		return
	}
	sendJSON(w, map[string]any{"token": newToken(name), "user": map[string]any{"username": name}})
}

func apiProducts(w http.ResponseWriter, r *http.Request) {
	rows, err := queryRows("SELECT * FROM products ORDER BY id")
	if err != nil {
		sendError(w, fail(500, err.Error()))
		return
	}
	sendJSON(w, rows)
}

func apiCreateOrder(w http.ResponseWriter, r *http.Request) {
	user, e := userFromToken(r)
	if e != nil {
		sendError(w, e)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	o, e := createOrder(user, toInt(body["productId"]), toInt(body["qty"]))
	if e != nil {
		sendError(w, e)
		return
	}
	sendJSON(w, o)
}

func apiGetOrder(w http.ResponseWriter, r *http.Request) {
	if _, e := userFromToken(r); e != nil {
		sendError(w, e)
		return
	}
	o, e := getOrder(toInt(r.PathValue("id")))
	if e != nil {
		sendError(w, e)
		return
	}
	sendJSON(w, o)
}

func apiPay(w http.ResponseWriter, r *http.Request) {
	if _, e := userFromToken(r); e != nil {
		sendError(w, e)
		return
	}
	id := toInt(r.PathValue("id"))
	o, e := getOrder(id)
	if e != nil {
		sendError(w, e)
		return
	}
	if o["status"] != "NEW" {
		sendError(w, fail(409, fmt.Sprintf("order is %v", o["status"])))
		return
	}
	_, _ = db.Exec("UPDATE orders SET status='PAID' WHERE id=?", id)
	o, _ = getOrder(id)
	sendJSON(w, o)
}

func apiReset(w http.ResponseWriter, r *http.Request) {
	if err := reset(); err != nil {
		sendError(w, fail(500, err.Error()))
		return
	}
	sendJSON(w, map[string]any{"ok": true})
}

// ---------- HTML pages ----------

const style = `<style>body{font-family:Segoe UI,system-ui,sans-serif;background:#f4f4f2;margin:0;color:#1d1d1b}
.box{max-width:720px;margin:48px auto;background:#fff;border-radius:16px;padding:28px 32px;box-shadow:0 2px 12px #0001}
h1{font-size:22px;margin:0 0 18px}label{display:block;font-size:13px;margin:12px 0 4px;color:#555}
input,select{width:100%;padding:9px 10px;border:1px solid #ddd;border-radius:8px;font-size:14px;box-sizing:border-box}
button{margin-top:16px;background:#1d1d1b;color:#fff;border:0;border-radius:999px;padding:9px 18px;font-size:14px;cursor:pointer}
table{width:100%;border-collapse:collapse;margin-top:12px;font-size:14px}td,th{text-align:left;padding:8px;border-bottom:1px solid #eee}
.msg{background:#e6f6dd;color:#2c6b12;padding:10px 12px;border-radius:8px;margin-bottom:12px}
.err{background:#fde8e8;color:#a12828;padding:10px 12px;border-radius:8px;margin-bottom:12px}
.top{display:flex;justify-content:space-between;align-items:center}a{color:#3a5bd9}</style>`

func page(w http.ResponseWriter, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, "<!doctype html><html><head><meta charset='utf-8'><title>%s</title>%s</head><body><div class='box'>%s</div></body></html>",
		title, style, body)
}

func sessionUser(r *http.Request) string {
	c, err := r.Cookie("demo_session")
	if err != nil {
		return ""
	}
	return tokenUser(c.Value)
}

func home(w http.ResponseWriter, r *http.Request) {
	if sessionUser(r) != "" {
		http.Redirect(w, r, "/demo/orders", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/demo/login", http.StatusSeeOther)
}

func loginPage(w http.ResponseWriter, r *http.Request) {
	errBox := ""
	if r.URL.Query().Get("error") != "" {
		errBox = "<div class='err' role='alert'>Wrong username or password</div>"
	}
	page(w, "Sign in · Demo Shop", `<h1>Demo Shop</h1>`+errBox+`
      <form method='post' action='/demo/login'>
        <label for='u'>Username</label><input id='u' name='username' placeholder='demo'>
        <label for='p'>Password</label><input id='p' name='password' type='password'>
        <button type='submit'>Sign in</button></form>`)
}

func loginSubmit(w http.ResponseWriter, r *http.Request) {
	name, pass := r.FormValue("username"), r.FormValue("password")
	if p, ok := users[name]; !ok || p != pass {
		http.Redirect(w, r, "/demo/login?error=1", http.StatusSeeOther)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "demo_session", Value: newToken(name), Path: "/demo", HttpOnly: true})
	http.Redirect(w, r, "/demo/orders", http.StatusSeeOther)
}

func ordersPage(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		http.Redirect(w, r, "/demo/login", http.StatusSeeOther)
		return
	}
	products, _ := queryRows("SELECT * FROM products ORDER BY id")
	orders, _ := queryRows("SELECT o.*, p.name FROM orders o JOIN products p ON p.id=o.product_id "+
		"WHERE username=? ORDER BY o.id DESC LIMIT 20", user)
	msg := ""
	if c := toInt(r.URL.Query().Get("created")); c != 0 {
		msg = fmt.Sprintf("<div class='msg' role='status'>Order #%d created</div>", c)
	}
	var opts, rows strings.Builder
	for _, p := range products {
		fmt.Fprintf(&opts, "<option value='%v'>%s ($%s)</option>", p["id"], html.EscapeString(fmt.Sprint(p["name"])), money(p["price"]))
	}
	for _, o := range orders {
		fmt.Fprintf(&rows, "<tr data-order='%v'><td>#%v</td><td>%s</td><td>%v</td><td>$%s</td><td class='status'>%v</td></tr>",
			o["id"], o["id"], html.EscapeString(fmt.Sprint(o["name"])), o["qty"], money(o["total"]), o["status"])
	}
	body := rows.String()
	if body == "" {
		body = "<tr><td colspan=5>No orders yet</td></tr>"
	}
	page(w, "Orders · Demo Shop", `<div class='top'><h1>Orders</h1><span>Signed in as <b>`+html.EscapeString(user)+`</b></span></div>
      `+msg+`<form method='post' action='/demo/orders'>
        <label for='prod'>Product</label><select id='prod' name='productId'>`+opts.String()+`</select>
        <label for='qty'>Quantity</label><input id='qty' name='qty' type='number' value='1' min='1'>
        <button type='submit'>Create order</button></form>
      <table><thead><tr><th>Order</th><th>Product</th><th>Qty</th><th>Total</th><th>Status</th></tr></thead>
      <tbody>`+body+`</tbody></table>`)
}

func ordersSubmit(w http.ResponseWriter, r *http.Request) {
	user := sessionUser(r)
	if user == "" {
		http.Redirect(w, r, "/demo/login", http.StatusSeeOther)
		return
	}
	qty := 1
	if v := r.FormValue("qty"); v != "" {
		qty = toInt(v)
	}
	o, e := createOrder(user, toInt(r.FormValue("productId")), qty)
	if e != nil {
		sendError(w, e)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/demo/orders?created=%v", o["id"]), http.StatusSeeOther)
}

// ---------- helpers ----------

func sendJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func sendError(w http.ResponseWriter, e *httpError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.code)
	_ = json.NewEncoder(w).Encode(map[string]any{"detail": e.msg})
}

func queryRows(q string, args ...any) ([]map[string]any, error) {
	rs, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	cols, _ := rs.Columns()
	out := []map[string]any{}
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := map[string]any{}
		for i, c := range cols {
			row[c] = vals[i]
		}
		out = append(out, row)
	}
	return out, rs.Err()
}

func toInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

func round2(f float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(f, 'f', 2, 64), 64)
	return v
}

func money(v any) string {
	f, ok := v.(float64)
	if !ok {
		return fmt.Sprint(v)
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}
