package steps

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"cleartestflow/internal/store"
)

var (
	stepKeys   = []string{"type", "label", "config", "config_json", "onFail", "disabled"}
	dataKeys   = []string{"label", "config", "onFail", "disabled"}
	commonKeys = []string{"assertions", "extract", "retries", "retryDelayMs"}
	configKeys = map[string][]string{
		"http": {"method", "url", "headers", "query", "bodyType", "body", "form", "timeoutMs"},
		"ui": {"action", "url", "by", "target", "name", "exact", "nth", "first", "value", "saveAs", "attribute",
			"fromInput", "state", "selectBy", "waitUntil", "timeoutMs"},
		"db":     {"connection", "sql", "transaction"},
		"wait":   {"ms"},
		"setVar": {"vars"},
		"assert": {},
		"log":    {"message"},
	}
	settingKeys = []string{"stopOnFail", "dbMode", "dbRollbackOnFail", "screenshots", "uiTimeoutMs", "viewport", "video"}
)

// Unknown lists the keys of m that are not in allowed.
func Unknown(m M, allowed []string) []string {
	out := []string{}
	for k := range m {
		if !slices.Contains(allowed, k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// CheckSteps reports everything in a step list that a run would ignore or not understand.
func CheckSteps(list []any) []string {
	out := []string{}
	for i, x := range list {
		s, ok := x.(map[string]any)
		if !ok {
			out = append(out, fmt.Sprintf("step %d is not an object", i+1))
			continue
		}
		where := name(i, store.Str(s, "label"))
		for _, k := range Unknown(s, stepKeys) {
			out = append(out, fmt.Sprintf("%s: unknown field %q", where, k))
		}
		raw, has := s["config_json"]
		if !has {
			raw = s["config"]
		}
		var cfg M
		switch r := raw.(type) {
		case nil:
		case map[string]any:
			cfg = r
		case string:
			if json.Unmarshal([]byte(r), &cfg) != nil {
				out = append(out, where+": config is not valid JSON")
			}
		default:
			out = append(out, where+": config must be an object")
		}
		flags := M{}
		for _, k := range stepFlags {
			if v, ok := s[k]; ok {
				flags[k] = v
			} else if v, ok := cfg[k]; ok {
				flags[k] = v
			}
		}
		out = append(out, checkStep(where, store.Str(s, "type"), cfg, flags, stepFlags)...)
	}
	return out
}

// CheckNodes does the same as CheckSteps for canvas nodes.
func CheckNodes(nodes []any) []string {
	out := []string{}
	for i, x := range nodes {
		n, _ := x.(map[string]any)
		typ := store.Str(n, "type")
		if typ == "start" || typ == "end" {
			continue
		}
		data := store.Obj(n, "data")
		where := name(i, store.Str(data, "label"))
		for _, k := range Unknown(data, dataKeys) {
			out = append(out, fmt.Sprintf("%s: unknown field %q in data", where, k))
		}
		out = append(out, checkStep(where, typ, store.Obj(data, "config"), data, nil)...)
	}
	return out
}

// CheckSettings reports unknown flow settings.
func CheckSettings(s M) []string {
	out := []string{}
	for _, k := range Unknown(s, settingKeys) {
		out = append(out, fmt.Sprintf("settings: unknown field %q", k))
	}
	return out
}

func name(i int, label string) string {
	if label == "" {
		return fmt.Sprintf("step %d", i+1)
	}
	return fmt.Sprintf("step %d (%s)", i+1, label)
}

func checkStep(where, typ string, cfg, flags M, extra []string) []string {
	known, ok := configKeys[typ]
	if !ok {
		return []string{fmt.Sprintf("%s: unknown type %q", where, typ)}
	}
	out := []string{}
	allowed := slices.Concat(known, commonKeys, extra)
	for _, k := range Unknown(cfg, allowed) {
		out = append(out, fmt.Sprintf("%s: unknown field %q in config", where, k))
	}
	if v, has := flags["onFail"]; has && v != "stop" && v != "continue" {
		out = append(out, fmt.Sprintf("%s: onFail must be \"stop\" or \"continue\", not %q", where, strings.TrimSpace(fmt.Sprint(v))))
	}
	return out
}
