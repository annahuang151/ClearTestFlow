// Package tmpl resolves {{variables}} and reads values by path, like `data.items[0].id`.
package tmpl

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	token   = regexp.MustCompile(`\{\{\s*(.+?)\s*\}\}`)
	funcRe  = regexp.MustCompile(`^\$(\w+)(?:\((.*)\))?$`)
	pathTok = regexp.MustCompile(`[^.\[\]]+|\[\d+\]|\["[^"]*"\]|\['[^']*'\]`)
	headRe  = regexp.MustCompile(`[.\[]`)
)

// UnknownVariable is returned when a {{name}} cannot be resolved.
type UnknownVariable struct{ Name string }

func (e UnknownVariable) Error() string { return "Unknown variable {{" + e.Name + "}}" }

// GetPath reads a value by path like `data.items[0].id`, `$.a.b` or `rows[1].NAME` (keys fall back to
// a case-insensitive match).
func GetPath(obj any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" || path == "$" {
		return obj, true
	}
	if strings.HasPrefix(path, "$.") {
		path = path[2:]
	} else if strings.HasPrefix(path, "$[") {
		path = path[1:]
	}
	cur := obj
	for _, part := range pathTok.FindAllString(path, -1) {
		if strings.HasPrefix(part, "[") && isDigits(part[1:len(part)-1]) {
			i, _ := strconv.Atoi(part[1 : len(part)-1])
			l, ok := cur.([]any)
			if !ok || i >= len(l) {
				return nil, false
			}
			cur = l[i]
			continue
		}
		key := part
		if strings.HasPrefix(part, "[") {
			key = part[2 : len(part)-2]
		}
		switch c := cur.(type) {
		case map[string]any:
			if v, ok := c[key]; ok {
				cur = v
				continue
			}
			found := false
			for k, v := range c {
				if strings.EqualFold(k, key) {
					cur, found = v, true
					break
				}
			}
			if !found {
				return nil, false
			}
		case []any:
			if key == "length" {
				cur = float64(len(c))
				continue
			}
			n, err := strconv.Atoi(key)
			if err != nil {
				return nil, false
			}
			if n < 0 {
				n += len(c)
			}
			if n < 0 || n >= len(c) {
				return nil, false
			}
			cur = c[n]
		default:
			return nil, false
		}
	}
	return cur, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Functions lists the built-in {{$functions}} for the editor's help.
var Functions = []string{"$uuid", "$timestamp", "$timestampMs", "$now(%Y-%m-%d)", "$today(1)", "$randomInt(1,100)",
	"$randomString(8)", "$randomEmail"}

func randInt(lo, hi int64) int64 {
	if hi < lo {
		lo, hi = hi, lo
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(hi-lo+1))
	return lo + n.Int64()
}

func randFrom(chars string, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = chars[randInt(0, int64(len(chars)-1))]
	}
	return string(b)
}

func call(name, args string) (any, bool) {
	var a []string
	if args != "" {
		for _, x := range strings.Split(args, ",") {
			a = append(a, strings.Trim(strings.TrimSpace(x), `'"`))
		}
	}
	switch name {
	case "uuid":
		return uuid.NewString(), true
	case "timestamp":
		return strconv.FormatInt(time.Now().Unix(), 10), true
	case "timestampMs":
		return strconv.FormatInt(time.Now().UnixMilli(), 10), true
	case "now":
		f := "%Y-%m-%d %H:%M:%S"
		if len(a) > 0 {
			f = a[0]
		}
		return Strftime(time.Now(), f), true
	case "today":
		days := 0
		if len(a) > 0 {
			days, _ = strconv.Atoi(a[0])
		}
		f := "%Y-%m-%d"
		if len(a) > 1 {
			f = a[1]
		}
		return Strftime(time.Now().AddDate(0, 0, days), f), true
	case "randomInt":
		lo, hi := int64(0), int64(9999)
		if len(a) >= 2 {
			lo, _ = strconv.ParseInt(a[0], 10, 64)
			hi, _ = strconv.ParseInt(a[1], 10, 64)
		}
		return strconv.FormatInt(randInt(lo, hi), 10), true
	case "randomString":
		n := 8
		if len(a) > 0 {
			n, _ = strconv.Atoi(a[0])
		}
		return randFrom("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", n), true
	case "randomEmail":
		return "test_" + randFrom("abcdefghijklmnopqrstuvwxyz", 8) + "@example.com", true
	}
	return nil, false
}

// Strftime formats a time with Python-style % directives.
func Strftime(t time.Time, f string) string {
	var b strings.Builder
	for i := 0; i < len(f); i++ {
		if f[i] != '%' || i == len(f)-1 {
			b.WriteByte(f[i])
			continue
		}
		i++
		switch f[i] {
		case 'Y':
			b.WriteString(t.Format("2006"))
		case 'y':
			b.WriteString(t.Format("06"))
		case 'm':
			b.WriteString(t.Format("01"))
		case 'd':
			b.WriteString(t.Format("02"))
		case 'H':
			b.WriteString(t.Format("15"))
		case 'I':
			b.WriteString(t.Format("03"))
		case 'M':
			b.WriteString(t.Format("04"))
		case 'S':
			b.WriteString(t.Format("05"))
		case 'f':
			fmt.Fprintf(&b, "%06d", t.Nanosecond()/1000)
		case 'p':
			b.WriteString(t.Format("PM"))
		case 'b':
			b.WriteString(t.Format("Jan"))
		case 'B':
			b.WriteString(t.Format("January"))
		case 'a':
			b.WriteString(t.Format("Mon"))
		case 'A':
			b.WriteString(t.Format("Monday"))
		case 'j':
			fmt.Fprintf(&b, "%03d", t.YearDay())
		case 'z':
			b.WriteString(t.Format("-0700"))
		case '%':
			b.WriteByte('%')
		default:
			b.WriteByte('%')
			b.WriteByte(f[i])
		}
	}
	return b.String()
}

// Scope holds the variables visible to a run: env.*, secret.*, flow vars and extracted vars.
type Scope struct {
	Env    map[string]any
	Secret map[string]string
	Vars   map[string]any
}

// NewScope builds a scope; flow variables may refer to env and functions.
func NewScope(env map[string]any, secrets map[string]string, vars map[string]any) *Scope {
	s := &Scope{Env: env, Secret: secrets, Vars: map[string]any{}}
	for k, v := range vars {
		s.Vars[k] = v
	}
	return s
}

// Lookup resolves one expression inside {{ }}.
func (s *Scope) Lookup(expr string) (any, bool) {
	if m := funcRe.FindStringSubmatch(expr); m != nil {
		return call(m[1], m[2])
	}
	if strings.HasPrefix(expr, "env.") {
		return GetPath(s.Env, expr[4:])
	}
	if strings.HasPrefix(expr, "secret.") {
		v, ok := s.Secret[expr[7:]]
		return v, ok
	}
	head := headRe.Split(expr, 2)[0]
	if _, ok := s.Vars[head]; ok {
		return GetPath(s.Vars, expr)
	}
	if _, ok := s.Env[head]; ok {
		return GetPath(s.Env, expr)
	}
	return nil, false
}

// Render replaces {{...}} in strings (recursively in objects and arrays). A string that is exactly one
// token keeps the raw type of the value.
func (s *Scope) Render(v any) (any, error) {
	switch x := v.(type) {
	case string:
		trimmed := strings.TrimSpace(x)
		if trimmed == x {
			if m := token.FindStringSubmatchIndex(x); m != nil && m[0] == 0 && m[1] == len(x) {
				expr := x[m[2]:m[3]]
				val, ok := s.Lookup(expr)
				if !ok {
					return nil, UnknownVariable{expr}
				}
				return val, nil
			}
		}
		var err error
		out := token.ReplaceAllStringFunc(x, func(t string) string {
			expr := token.FindStringSubmatch(t)[1]
			val, ok := s.Lookup(expr)
			if !ok {
				if err == nil {
					err = UnknownVariable{expr}
				}
				return t
			}
			return ToText(val)
		})
		return out, err
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			r, err := s.Render(e)
			if err != nil {
				return nil, err
			}
			out[i] = r
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			r, err := s.Render(e)
			if err != nil {
				return nil, err
			}
			out[k] = r
		}
		return out, nil
	}
	return v, nil
}

// RenderStr renders and returns text.
func (s *Scope) RenderStr(v any) (string, error) {
	r, err := s.Render(v)
	if err != nil {
		return "", err
	}
	return ToText(r), nil
}

// Mask hides secret values in anything that goes to logs or reports.
func (s *Scope) Mask(v any) any {
	has := false
	for _, x := range s.Secret {
		if len(x) >= 3 {
			has = true
		}
	}
	if !has {
		return v
	}
	if str, ok := v.(string); ok {
		return s.maskText(str)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal([]byte(s.maskText(string(b))), &out) != nil {
		return v
	}
	return out
}

func (s *Scope) maskText(t string) string {
	for _, v := range s.Secret {
		if len(v) >= 3 {
			t = strings.ReplaceAll(t, v, "******")
			if j, err := json.Marshal(v); err == nil {
				if inner := string(j[1 : len(j)-1]); inner != v {
					t = strings.ReplaceAll(t, inner, "******")
				}
			}
		}
	}
	return t
}

// ToText turns a value into text the way it is shown and sent.
func ToText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	case bool:
		return strconv.FormatBool(x)
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	return fmt.Sprint(v)
}
