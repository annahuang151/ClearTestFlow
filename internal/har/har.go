// Package har turns browser HAR recordings into API library entries.
package har

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"cleartestflow/internal/store"
)

type M = store.M

var (
	staticExt   = regexp.MustCompile(`(?i)\.(js|mjs|css|map|png|jpe?g|gif|svg|ico|webp|woff2?|ttf|eot|otf|mp4|webm|mp3|wasm|html?)$`)
	idSegment   = regexp.MustCompile(`(?i)^(\d+|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|[0-9a-f]{16,}|[A-Za-z0-9_-]{24,})$`)
	nonAlnum    = regexp.MustCompile(`[^a-zA-Z0-9]`)
	dropHeaders = map[string]bool{"cookie": true, "host": true, "content-length": true, "user-agent": true,
		"accept-encoding": true, "connection": true, "origin": true, "referer": true, "pragma": true,
		"cache-control": true, "accept-language": true, "priority": true, "dnt": true, "te": true,
		"upgrade-insecure-requests": true}
	tokenHeaders = map[string]bool{"x-api-key": true, "api-key": true, "x-auth-token": true, "x-csrf-token": true, "x-xsrf-token": true}
)

const maxSample = 20000

func isAlpha(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return s != ""
}

// Parameterize replaces id-like path segments with {id}, {id2}…
func Parameterize(path string) string {
	segs := strings.Split(path, "/")
	n := 0
	for i, seg := range segs {
		if seg != "" && idSegment.MatchString(seg) && !isAlpha(seg) {
			n++
			if n == 1 {
				segs[i] = "{id}"
			} else {
				segs[i] = fmt.Sprintf("{id%d}", n)
			}
		}
	}
	return strings.Join(segs, "/")
}

func isAPI(e M) bool {
	req, res := store.Obj(e, "request"), store.Obj(e, "response")
	u := store.Str(req, "url")
	if !strings.HasPrefix(u, "http") {
		return false
	}
	pu, err := url.Parse(u)
	if err != nil || staticExt.MatchString(pu.Path) {
		return false
	}
	rtype := strings.ToLower(store.Str(e, "_resourceType"))
	if rtype == "xhr" || rtype == "fetch" {
		return true
	}
	switch rtype {
	case "document", "script", "stylesheet", "image", "font", "media", "manifest", "other":
		return false
	}
	mime := store.Str(store.Obj(res, "content"), "mimeType")
	method := store.Str(req, "method")
	return strings.Contains(mime, "json") || (method != "" && method != "GET") || strings.Contains(pu.Path, "/api/")
}

func headers(rows []M) []any {
	out := []any{}
	for _, h := range rows {
		name := store.Str(h, "name")
		low := strings.ToLower(name)
		if dropHeaders[low] || strings.HasPrefix(low, ":") || strings.HasPrefix(low, "sec-") {
			continue
		}
		val := store.Str(h, "value")
		if low == "authorization" {
			if strings.HasPrefix(strings.ToLower(val), "bearer ") {
				val = "Bearer {{token}}"
			} else {
				val = "{{authorization}}"
			}
		} else if tokenHeaders[low] {
			val = "{{" + nonAlnum.ReplaceAllString(name, "") + "}}"
		}
		out = append(out, M{"key": name, "value": val, "enabled": true})
	}
	return out
}

func body(req M) (string, string, []any) {
	post := store.Obj(req, "postData")
	mime := strings.ToLower(store.Str(post, "mimeType"))
	text := store.Str(post, "text")
	if strings.Contains(mime, "json") && text != "" {
		var v any
		if json.Unmarshal([]byte(text), &v) == nil {
			b, _ := json.MarshalIndent(v, "", "  ")
			return "json", string(b), []any{}
		}
		return "raw", text, []any{}
	}
	if strings.Contains(mime, "x-www-form-urlencoded") {
		form := []any{}
		if params := store.Objs(post, "params"); len(params) > 0 {
			for _, p := range params {
				form = append(form, M{"key": store.Str(p, "name"), "value": store.Str(p, "value"), "enabled": true})
			}
		} else if q, err := url.ParseQuery(text); err == nil {
			for k, vs := range q {
				for _, v := range vs {
					form = append(form, M{"key": k, "value": v, "enabled": true})
				}
			}
		}
		return "form", "", form
	}
	if text != "" {
		if len(text) > maxSample {
			text = text[:maxSample]
		}
		return "raw", text, []any{}
	}
	return "none", "", []any{}
}

func responseSample(res M) any {
	content := store.Obj(res, "content")
	text := store.Str(content, "text")
	if store.Str(content, "encoding") == "base64" || text == "" {
		return nil
	}
	var v any
	if json.Unmarshal([]byte(text), &v) == nil {
		return v
	}
	if r := []rune(text); len(r) > 2000 {
		return string(r[:2000])
	}
	return text
}

func trim(v any, depth int) any {
	if depth > 6 {
		return "…"
	}
	switch x := v.(type) {
	case []any:
		out := []any{}
		for i, e := range x {
			if i >= 3 {
				out = append(out, "…")
				break
			}
			out = append(out, trim(e, depth+1))
		}
		return out
	case map[string]any:
		out := M{}
		n := 0
		for k, e := range x {
			if n >= 40 {
				break
			}
			out[k] = trim(e, depth+1)
			n++
		}
		return out
	case string:
		if r := []rune(x); len(r) > 300 {
			return string(r[:300]) + "…"
		}
	}
	return v
}

// Parse returns API library entries from HAR JSON text, optionally only for some hosts.
func Parse(raw []byte, hostFilter string) ([]M, error) {
	var doc M
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	var hosts []string
	for _, h := range strings.Split(hostFilter, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			hosts = append(hosts, h)
		}
	}
	order := []string{}
	out := map[string]M{}
	for _, e := range store.Objs(store.Obj(doc, "log"), "entries") {
		if !isAPI(e) {
			continue
		}
		req, res := store.Obj(e, "request"), store.Obj(e, "response")
		u, err := url.Parse(store.Str(req, "url"))
		if err != nil {
			continue
		}
		if len(hosts) > 0 {
			ok := false
			for _, h := range hosts {
				if strings.Contains(strings.ToLower(u.Host), h) {
					ok = true
				}
			}
			if !ok {
				continue
			}
		}
		method := strings.ToUpper(store.Str(req, "method"))
		if method == "" {
			method = "GET"
		}
		if method == "OPTIONS" {
			continue
		}
		p := u.Path
		if p == "" {
			p = "/"
		}
		path := Parameterize(p)
		key := method + " " + u.Host + " " + path
		if item, ok := out[key]; ok {
			item["count"] = store.Num(item, "count", 1) + 1
			continue
		}
		bt, b, form := body(req)
		var segs []string
		for _, s := range strings.Split(path, "/") {
			if s != "" && !strings.HasPrefix(s, "{") {
				segs = append(segs, s)
			}
		}
		name := path
		if len(segs) > 0 {
			from := len(segs) - 2
			if from < 0 {
				from = 0
			}
			name = strings.Join(segs[from:], " ")
		}
		group := ""
		if len(segs) > 1 && strings.ToLower(segs[0]) == "api" {
			group = segs[1]
		} else if len(segs) > 0 {
			group = segs[0]
		}
		query := []any{}
		for _, q := range store.Objs(req, "queryString") {
			query = append(query, M{"key": store.Str(q, "name"), "value": store.Str(q, "value"), "enabled": true})
		}
		sample := store.Str(req, "url")
		if len(sample) > 1000 {
			sample = sample[:1000]
		}
		ct := strings.Split(store.Str(store.Obj(res, "content"), "mimeType"), ";")[0]
		out[key] = M{"method": method, "scheme": u.Scheme, "host": u.Host, "path": path, "sampleUrl": sample,
			"name": name, "group": group, "query": query, "headers": headers(store.Objs(req, "headers")),
			"bodyType": bt, "body": b, "form": form, "status": res["status"], "contentType": ct,
			"responseSample": trim(responseSample(res), 0), "count": 1, "source": "har"}
		order = append(order, key)
	}
	list := make([]M, 0, len(order))
	for _, k := range order {
		list = append(list, out[k])
	}
	return list, nil
}

// ToHTTPConfig gives the default http node config for a library entry.
func ToHTTPConfig(item M, baseURL string) M {
	scheme := store.Str(item, "scheme")
	if scheme == "" {
		scheme = "http"
	}
	origin := scheme + "://" + store.Str(item, "host")
	u := store.Str(item, "path")
	if baseURL == "" || !strings.HasPrefix(strings.TrimRight(baseURL, "/"), origin) {
		if store.Str(item, "host") != "" {
			u = origin + store.Str(item, "path")
		}
	}
	status := "200"
	if item["status"] != nil {
		status = fmt.Sprint(item["status"])
	}
	bt := store.Str(item, "bodyType")
	if bt == "" {
		bt = "none"
	}
	return M{"method": item["method"], "url": u, "headers": nz(item["headers"]), "query": nz(item["query"]),
		"bodyType": bt, "body": store.Str(item, "body"), "form": nz(item["form"]),
		"assertions": []any{M{"source": "status", "path": "", "op": "equals", "expected": status}}, "extract": []any{}}
}

func nz(v any) any {
	if v == nil {
		return []any{}
	}
	return v
}
