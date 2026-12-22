package runner

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"cleartestflow/internal/check"
	"cleartestflow/internal/store"
	"cleartestflow/internal/tmpl"
)

type httpState struct {
	client *http.Client
	jar    *cookiejar.Jar
}

func (c *Ctx) httpClient() *httpState {
	if c.http == nil {
		verify := strings.ToLower(tmpl.ToText(c.Scope.Env["verifyTls"]))
		insecure := verify == "false" || verify == "0" || verify == "no"
		jar, _ := cookiejar.New(nil)
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: insecure}
		c.http = &httpState{client: &http.Client{Jar: jar, Transport: tr}, jar: jar}
	}
	return c.http
}

func enabledRows(cfg M, key string) []M {
	var out []M
	for _, r := range store.Objs(cfg, key) {
		if store.Str(r, "key") != "" && r["enabled"] != false {
			out = append(out, r)
		}
	}
	return out
}

func (c *Ctx) runHTTP(cfg M) (*outcome, error) {
	s := c.Scope
	method := strings.ToUpper(store.Str(cfg, "method"))
	if method == "" {
		method = "GET"
	}
	raw, err := s.RenderStr(store.Str(cfg, "url"))
	if err != nil {
		return nil, err
	}
	target, err := c.absolute(raw, "http")
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	if rows := enabledRows(cfg, "query"); len(rows) > 0 {
		q := u.Query()
		for _, r := range rows {
			v, err := s.RenderStr(orEmpty(r["value"]))
			if err != nil {
				return nil, err
			}
			q.Add(store.Str(r, "key"), v)
		}
		u.RawQuery = q.Encode()
	}
	headers := http.Header{}
	shownHeaders := M{}
	for _, r := range enabledRows(cfg, "headers") {
		v, err := s.RenderStr(orEmpty(r["value"]))
		if err != nil {
			return nil, err
		}
		headers.Set(store.Str(r, "key"), v)
	}
	var body io.Reader
	var shownBody any
	switch bt := store.Str(cfg, "bodyType"); {
	case bt == "json" && strings.TrimSpace(store.Str(cfg, "body")) != "":
		r, err := s.Render(store.Str(cfg, "body"))
		if err != nil {
			return nil, err
		}
		text, ok := r.(string)
		if !ok {
			b, _ := json.Marshal(r)
			text = string(b)
		}
		var parsed any
		if json.Unmarshal([]byte(text), &parsed) == nil {
			b, _ := json.Marshal(parsed)
			body = bytes.NewReader(b)
			shownBody = parsed
		} else {
			body = strings.NewReader(text)
			shownBody = text
		}
		if headers.Get("Content-Type") == "" {
			headers.Set("Content-Type", "application/json")
		}
	case bt == "form":
		form := url.Values{}
		shown := M{}
		for _, r := range enabledRows(cfg, "form") {
			v, err := s.RenderStr(orEmpty(r["value"]))
			if err != nil {
				return nil, err
			}
			form.Set(store.Str(r, "key"), v)
			shown[store.Str(r, "key")] = v
		}
		body = strings.NewReader(form.Encode())
		shownBody = shown
		if headers.Get("Content-Type") == "" {
			headers.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	case bt == "raw" && store.Str(cfg, "body") != "":
		text, err := s.RenderStr(store.Str(cfg, "body"))
		if err != nil {
			return nil, err
		}
		body = strings.NewReader(text)
		shownBody = text
	}
	timeout := time.Duration(store.Num(cfg, "timeoutMs", 30000)) * time.Millisecond
	req, err := http.NewRequestWithContext(c.ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.Header = headers
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "ClearTestFlow")
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "*/*")
	}
	for k := range req.Header {
		shownHeaders[strings.ToLower(k)] = req.Header.Get(k)
	}
	hs := c.httpClient()
	client := *hs.client
	client.Timeout = timeout
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		if c.isStopped() {
			return nil, ErrStop
		}
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	ms := time.Since(started).Milliseconds()
	if err != nil {
		return nil, err
	}
	text := string(data)
	var parsed any = text
	var j any
	if json.Unmarshal(data, &j) == nil {
		parsed = j
	}
	respHeaders := M{}
	for k, v := range resp.Header {
		respHeaders[strings.ToLower(k)] = strings.Join(v, ", ")
	}
	finalURL := u.String()
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	status := resp.StatusCode
	resolve := func(source, path string) (any, bool) {
		switch source {
		case "status":
			return float64(status), true
		case "time":
			return float64(ms), true
		case "header":
			v := resp.Header.Get(path)
			if v == "" && len(resp.Header.Values(path)) == 0 {
				return nil, false
			}
			return v, true
		case "cookie":
			for _, ck := range hs.jar.Cookies(resp.Request.URL) {
				if ck.Name == path {
					return ck.Value, true
				}
			}
			return nil, false
		case "text":
			return text, true
		}
		return check.Pick(parsed, path)
	}
	shownResp := parsed
	if len(text) > maxBody {
		shownResp = text[:maxBody] + "…(truncated)"
	}
	detail := M{
		"request": M{"method": method, "url": finalURL, "headers": shownHeaders, "body": shownBody},
		"response": M{"status": status, "reason": http.StatusText(status), "timeMs": ms, "headers": respHeaders,
			"body": shownResp},
	}
	var implicit M
	hasStatus := false
	for _, a := range store.Objs(cfg, "assertions") {
		if store.Str(a, "source") == "status" && a["enabled"] != false {
			hasStatus = true
		}
	}
	if !hasStatus {
		implicit = M{"source": "status", "path": "", "op": "lessThan", "expected": 400, "actual": status,
			"passed": status < 400, "error": nil, "implicit": true}
	}
	_ = fmt.Sprint
	return &outcome{resolve: resolve, detail: detail, implicit: implicit}, nil
}
