// Package ai asks Claude to draft a test flow from a plain-language request.
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"cleartestflow/internal/steps"
	"cleartestflow/internal/store"
)

type M = store.M

// Error is a message meant for the user.
type Error struct{ Msg string }

func (e Error) Error() string { return e.Msg }

var system = `You design automated test flows for a visual test runner. A flow is a top-to-bottom list of nodes.
` + steps.NodeGuide + `

Rules:
- Use only endpoints, pages, variables and database connections that appear in the context. If something the
  request needs is missing (an endpoint, a login, a table), still build the best flow you can and list what is
  missing or assumed in ` + "`notes`" + `.
- Chain data between steps with extract + {{variables}} instead of hard-coding ids.
- Give every step a short label (max 6 words) in the user's language.
- Add assertions that prove the behaviour the user described, not just status codes.
- config_json must be a JSON object string matching the node type above.
- Write ` + "`notes`" + ` in the user's language, short bullet-style sentences.
`

var outputSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"name":        map[string]any{"type": "string"},
		"description": map[string]any{"type": "string"},
		"steps": map[string]any{"type": "array", "items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"type":        map[string]any{"type": "string", "enum": []string{"http", "ui", "db", "wait", "setVar", "assert", "log"}},
				"label":       map[string]any{"type": "string"},
				"config_json": map[string]any{"type": "string"},
			},
			"required":             []string{"type", "label", "config_json"},
			"additionalProperties": false,
		}},
		"notes": map[string]any{"type": "string"},
	},
	"required":             []string{"name", "description", "steps", "notes"},
	"additionalProperties": false,
}

var wordRe = regexp.MustCompile(`[A-Za-z0-9_]{3,}|[\x{4e00}-\x{9fff}]{2,}`)

func jsonText(v any, indent bool) string {
	var b []byte
	if indent {
		b, _ = json.MarshalIndent(v, "", " ")
	} else {
		b, _ = json.Marshal(v)
	}
	return string(b)
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func libraryContext(prompt string, limit int) []M {
	lib := store.ListLibrary()
	words := map[string]bool{}
	for _, w := range wordRe.FindAllString(prompt, -1) {
		words[strings.ToLower(w)] = true
	}
	score := func(it M) int {
		hay := strings.ToLower(fmt.Sprintf("%v %v %v", it["path"], it["name"], it["group"]))
		n := 0
		for w := range words {
			if strings.Contains(hay, w) {
				n++
			}
		}
		return n
	}
	sort.SliceStable(lib, func(i, j int) bool { return score(lib[i]) > score(lib[j]) })
	if len(lib) > limit {
		lib = lib[:limit]
	}
	out := []M{}
	for _, it := range lib {
		scheme := store.Str(it, "scheme")
		if scheme == "" {
			scheme = "http"
		}
		var body any = cut(store.Str(it, "body"), 800)
		if body == "" {
			body = it["form"]
		}
		headers := []string{}
		for _, h := range store.Objs(it, "headers") {
			if len(headers) < 8 {
				headers = append(headers, store.Str(h, "key")+": "+store.Str(h, "value"))
			}
		}
		out = append(out, M{"method": it["method"], "url": scheme + "://" + store.Str(it, "host") + store.Str(it, "path"),
			"name": it["name"], "bodyType": it["bodyType"], "bodySample": body, "headers": headers,
			"status": it["status"], "responseSample": cut(jsonText(it["responseSample"], false), 1200)})
	}
	return out
}

// BuildContext is the text block with everything the model may use.
func BuildContext(prompt string, env, flow, dbSchema M) string {
	var parts []string
	if env != nil {
		vars := M{}
		for _, v := range store.Objs(env, "variables") {
			if k := store.Str(v, "key"); k != "" {
				vars[k] = store.Str(v, "value")
			}
		}
		dbs := []M{}
		for _, d := range store.Objs(env, "databases") {
			dbs = append(dbs, M{"name": d["name"], "driver": d["driver"]})
		}
		names := env["secretNames"]
		if names == nil {
			names = []any{}
		}
		parts = append(parts, "Environment '"+store.Str(env, "name")+"':\n"+jsonText(M{
			"variables": vars, "secrets (use as {{secret.NAME}})": names, "databases": dbs}, true))
	}
	if lib := libraryContext(prompt, 60); len(lib) > 0 {
		parts = append(parts, "API library (captured endpoints):\n"+jsonText(lib, true))
	} else {
		parts = append(parts, "API library: empty.")
	}
	if dbSchema != nil {
		parts = append(parts, "Database schema:\n"+cut(jsonText(dbSchema, false), 30000))
	}
	if flow != nil && len(store.List(flow, "nodes")) > 0 {
		list := []M{}
		for _, n := range store.Objs(flow, "nodes") {
			t := store.Str(n, "type")
			if t == "start" || t == "end" {
				continue
			}
			d := store.Obj(n, "data")
			list = append(list, M{"type": t, "label": d["label"], "config": d["config"]})
		}
		parts = append(parts, "Current flow (modify it when the request asks for changes):\n"+cut(jsonText(list, false), 30000))
	}
	return strings.Join(parts, "\n\n")
}

// Generate returns {name, description, steps:[{type,label,config}], notes, usage}.
func Generate(prompt string, env, flow, dbSchema M, language string) (M, error) {
	settings := store.GetSettings(true)
	key := store.Str(settings, "aiApiKey")
	if key == "" {
		key = os.Getenv("ANTHROPIC_API_KEY")
	}
	if key == "" {
		return nil, Error{"AI key is missing or invalid. Set it in Settings (or ANTHROPIC_API_KEY)."}
	}
	model := store.Str(settings, "aiModel")
	if model == "" {
		model = "claude-opus-5-5"
	}
	effort := store.Str(settings, "aiEffort")
	if effort == "" {
		effort = "medium"
	}
	lang := "English"
	if strings.HasPrefix(language, "zh") {
		lang = "Traditional Chinese"
	}
	user := BuildContext(prompt, env, flow, dbSchema) + "\n\n---\nUser language: " + lang + "\nTest the following:\n" + prompt

	client := anthropic.NewClient(option.WithAPIKey(key))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	resp, err := client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: 16000,
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: anthropic.BetaOutputConfigEffort(effort),
			Format: anthropic.BetaJSONOutputFormatParam{Schema: outputSchema},
		},
		System:   []anthropic.BetaTextBlockParam{{Text: system}},
		Messages: []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(user))},
	})
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			switch apiErr.StatusCode {
			case 401:
				return nil, Error{"AI key is missing or invalid. Set it in Settings (or ANTHROPIC_API_KEY)."}
			case 403:
				return nil, Error{"AI key has no permission: " + apiErr.Error()}
			case 429:
				return nil, Error{"AI rate limit reached, try again later."}
			}
			return nil, Error{fmt.Sprintf("AI request failed (%d): %s", apiErr.StatusCode, apiErr.Error())}
		}
		return nil, Error{"Cannot reach the AI service: " + err.Error()}
	}
	switch resp.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return nil, Error{"The AI declined this request."}
	case anthropic.BetaStopReasonMaxTokens:
		return nil, Error{"The AI answer was cut off; try a smaller request."}
	}
	text := ""
	for _, b := range resp.Content {
		if b.Type == "text" {
			text = b.Text
			break
		}
	}
	var data M
	if json.Unmarshal([]byte(text), &data) != nil || data == nil {
		return nil, Error{"The AI answer was not valid JSON."}
	}
	out := steps.Normalize(data)
	out["usage"] = M{"input": resp.Usage.InputTokens, "output": resp.Usage.OutputTokens}
	return out, nil
}
