// Package check evaluates assertion rows (equals, contains, greaterThan ...).
package check

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"cleartestflow/internal/tmpl"
)

// Ops lists the supported operators.
var Ops = []string{"equals", "notEquals", "contains", "notContains", "greaterThan", "lessThan", "greaterOrEqual",
	"lessOrEqual", "exists", "notExists", "isEmpty", "isNotEmpty", "matches", "in"}

func num(v any) (float64, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
}

func isNullish(v any) bool {
	if v == nil {
		return true
	}
	s := strings.ToLower(tmpl.ToText(v))
	return s == "" || s == "null" || s == "none"
}

func looseEq(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	if a == nil || b == nil {
		return isNullish(a) && isNullish(b)
	}
	if x, ok := num(a); ok {
		if y, ok2 := num(b); ok2 {
			return x == y
		}
	}
	_, am := a.(map[string]any)
	_, al := a.([]any)
	_, bm := b.(map[string]any)
	_, bl := b.([]any)
	if am || al || bm || bl {
		parse := func(v any) (any, bool) {
			if s, ok := v.(string); ok {
				var out any
				return out, json.Unmarshal([]byte(s), &out) == nil
			}
			return v, true
		}
		x, ok1 := parse(a)
		y, ok2 := parse(b)
		return ok1 && ok2 && reflect.DeepEqual(x, y)
	}
	return tmpl.ToText(a) == tmpl.ToText(b)
}

// Compare applies one comparison operator.
func Compare(actual any, op string, expected any, found bool) (bool, error) {
	switch op {
	case "exists":
		return found, nil
	case "notExists":
		return !found, nil
	}
	if !found {
		return false, nil
	}
	switch op {
	case "equals":
		return looseEq(actual, expected), nil
	case "notEquals":
		return !looseEq(actual, expected), nil
	case "contains", "notContains":
		var hit bool
		switch a := actual.(type) {
		case []any:
			for _, x := range a {
				if looseEq(x, expected) {
					hit = true
					break
				}
			}
		case map[string]any:
			_, hit = a[tmpl.ToText(expected)]
		default:
			hit = strings.Contains(tmpl.ToText(actual), tmpl.ToText(expected))
		}
		return hit == (op == "contains"), nil
	case "greaterThan", "lessThan", "greaterOrEqual", "lessOrEqual":
		a, ok1 := num(actual)
		b, ok2 := num(expected)
		if !ok1 || !ok2 {
			return false, nil
		}
		return map[string]bool{"greaterThan": a > b, "lessThan": a < b, "greaterOrEqual": a >= b, "lessOrEqual": a <= b}[op], nil
	case "isEmpty", "isNotEmpty":
		empty := actual == nil
		switch a := actual.(type) {
		case string:
			empty = a == ""
		case []any:
			empty = len(a) == 0
		case map[string]any:
			empty = len(a) == 0
		}
		return empty == (op == "isEmpty"), nil
	case "matches":
		re, err := regexp.Compile(tmpl.ToText(expected))
		if err != nil {
			return false, err
		}
		return re.MatchString(tmpl.ToText(actual)), nil
	case "in":
		var options []any
		if l, ok := expected.([]any); ok {
			options = l
		} else {
			for _, x := range strings.Split(tmpl.ToText(expected), ",") {
				options = append(options, strings.TrimSpace(x))
			}
		}
		for _, o := range options {
			if looseEq(actual, o) {
				return true, nil
			}
		}
		return false, nil
	}
	return false, fmt.Errorf("unknown operator %s", op)
}

// Pick reads a value at a path.
func Pick(obj any, path string) (any, bool) { return tmpl.GetPath(obj, path) }

// Resolver returns (actual, found) for an assertion source and path.
type Resolver func(source, path string) (any, bool)

// Run evaluates assertion rows.
func Run(items []any, resolve Resolver, scope *tmpl.Scope) ([]map[string]any, error) {
	out := []map[string]any{}
	for _, it := range items {
		a, _ := it.(map[string]any)
		if a == nil || a["enabled"] == false {
			continue
		}
		source, path, op := str(a, "source", "body"), str(a, "path", ""), str(a, "op", "equals")
		expected, rerr := scope.Render(orEmpty(a["expected"]))
		if rerr != nil {
			return nil, rerr
		}
		actual, found := resolve(source, path)
		var errText any
		ok, err := Compare(actual, op, expected, found)
		if err != nil {
			ok, errText = false, err.Error()
		}
		shown := any("(not found)")
		if found {
			shown = Short(actual)
		}
		out = append(out, map[string]any{"source": source, "path": path, "op": op, "expected": expected,
			"actual": shown, "passed": ok, "error": errText})
	}
	return out, nil
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

func str(m map[string]any, k, def string) string {
	if v, ok := m[k].(string); ok && v != "" {
		return v
	}
	return def
}

// Short gives a value as text of at most 500 characters.
func Short(v any) string {
	var s string
	if x, ok := v.(string); ok {
		s = x
	} else {
		b, _ := json.Marshal(v)
		s = string(b)
	}
	if r := []rune(s); len(r) > 500 {
		return string(r[:500]) + "…"
	}
	return s
}
