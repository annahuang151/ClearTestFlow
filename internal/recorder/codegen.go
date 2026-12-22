package recorder

import (
	"fmt"
	"strconv"
	"strings"

	"cleartestflow/internal/store"
)

// A tiny reader for the one-line Python statements Playwright codegen writes, e.g.
//   page.get_by_role("button", name="Sign in").click()
//   expect(page.get_by_text("Saved")).to_be_visible()

type pyCall struct {
	name   string
	args   []any
	kwargs map[string]any
	isCall bool
}

type parser struct {
	s   []rune
	pos int
}

func (p *parser) ws() {
	for p.pos < len(p.s) && (p.s[p.pos] == ' ' || p.s[p.pos] == '\t') {
		p.pos++
	}
}

func (p *parser) peek() rune {
	if p.pos < len(p.s) {
		return p.s[p.pos]
	}
	return 0
}

func (p *parser) ident() (string, bool) {
	p.ws()
	start := p.pos
	for p.pos < len(p.s) {
		r := p.s[p.pos]
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9' && p.pos > start) {
			p.pos++
			continue
		}
		break
	}
	return string(p.s[start:p.pos]), p.pos > start
}

func (p *parser) str() (string, bool) {
	p.ws()
	q := p.peek()
	if q != '"' && q != '\'' {
		return "", false
	}
	p.pos++
	var b strings.Builder
	for p.pos < len(p.s) {
		r := p.s[p.pos]
		if r == '\\' && p.pos+1 < len(p.s) {
			n := p.s[p.pos+1]
			switch n {
			case 'n':
				b.WriteRune('\n')
			case 't':
				b.WriteRune('\t')
			case '\\', '"', '\'':
				b.WriteRune(n)
			default:
				b.WriteRune('\\')
				b.WriteRune(n)
			}
			p.pos += 2
			continue
		}
		if r == q {
			p.pos++
			return b.String(), true
		}
		b.WriteRune(r)
		p.pos++
	}
	return "", false
}

// value reads a literal: string, number, True/False/None, list, or re.compile("x") (kept as its pattern).
func (p *parser) value() (any, bool) {
	p.ws()
	switch r := p.peek(); {
	case r == '"' || r == '\'':
		return p.str()
	case r == '[':
		p.pos++
		var out []any
		for {
			p.ws()
			if p.peek() == ']' {
				p.pos++
				return out, true
			}
			v, ok := p.value()
			if !ok {
				return nil, false
			}
			out = append(out, v)
			p.ws()
			if p.peek() == ',' {
				p.pos++
			}
		}
	case r == '-' || (r >= '0' && r <= '9'):
		start := p.pos
		p.pos++
		for p.pos < len(p.s) && (p.s[p.pos] == '.' || (p.s[p.pos] >= '0' && p.s[p.pos] <= '9')) {
			p.pos++
		}
		f, err := strconv.ParseFloat(string(p.s[start:p.pos]), 64)
		return f, err == nil
	default:
		id, ok := p.ident()
		if !ok {
			return nil, false
		}
		switch id {
		case "True":
			return true, true
		case "False":
			return false, true
		case "None":
			return nil, true
		case "re":
			if p.peek() == '.' {
				p.pos++
				if fn, _ := p.ident(); fn == "compile" && p.peek() == '(' {
					p.pos++
					v, ok := p.value()
					p.ws()
					for p.pos < len(p.s) && p.s[p.pos] != ')' {
						p.pos++
					}
					p.pos++
					return v, ok
				}
			}
		}
		return nil, false
	}
}

// chain reads name(.name | (args))* and returns the parts from the left.
func (p *parser) chain() ([]pyCall, bool) {
	id, ok := p.ident()
	if !ok {
		return nil, false
	}
	parts := []pyCall{{name: id}}
	for {
		p.ws()
		switch p.peek() {
		case '.':
			p.pos++
			n, ok := p.ident()
			if !ok {
				return nil, false
			}
			parts = append(parts, pyCall{name: n})
		case '(':
			p.pos++
			last := &parts[len(parts)-1]
			last.isCall = true
			last.kwargs = map[string]any{}
			for {
				p.ws()
				if p.peek() == ')' {
					p.pos++
					break
				}
				save := p.pos
				if k, ok := p.ident(); ok {
					p.ws()
					if p.peek() == '=' {
						p.pos++
						v, ok := p.value()
						if !ok {
							return nil, false
						}
						last.kwargs[k] = v
						goto next
					}
					p.pos = save
					if k == "page" || strings.HasPrefix(k, "page") {
						inner, ok := p.chain()
						if !ok {
							return nil, false
						}
						last.args = append(last.args, inner)
						goto next
					}
				}
				{
					v, ok := p.value()
					if !ok {
						return nil, false
					}
					last.args = append(last.args, v)
				}
			next:
				p.ws()
				if p.peek() == ',' {
					p.pos++
				}
			}
		default:
			return parts, true
		}
	}
}

func parseLine(line string) ([]pyCall, bool) {
	p := &parser{s: []rune(line)}
	parts, ok := p.chain()
	p.ws()
	if !ok || p.pos != len(p.s) {
		return nil, false
	}
	return parts, true
}

var actions = map[string]string{"click": "click", "dblclick": "dblclick", "fill": "fill", "press": "press", "check": "check",
	"uncheck": "uncheck", "select_option": "select", "hover": "hover", "set_input_files": "upload"}

var byOf = map[string]string{"get_by_role": "role", "get_by_text": "text", "get_by_label": "label",
	"get_by_placeholder": "placeholder", "get_by_test_id": "testid", "locator": "css"}

func arg0(c pyCall) string {
	if len(c.args) > 0 {
		if s, ok := c.args[0].(string); ok {
			return s
		}
	}
	return ""
}

func selectorPiece(c pyCall) (string, bool) {
	a0 := arg0(c)
	switch c.name {
	case "get_by_role":
		if n, ok := c.kwargs["name"].(string); ok && n != "" {
			return fmt.Sprintf(`role=%s[name="%s"]`, a0, n), true
		}
		return "role=" + a0, true
	case "get_by_text":
		if c.kwargs["exact"] == true {
			return `text="` + a0 + `"`, true
		}
		return "text=" + a0, true
	case "get_by_label":
		if c.kwargs["exact"] == true {
			return `internal:label="` + a0 + `"s`, true
		}
		return `internal:label="` + a0 + `"i`, true
	case "get_by_placeholder":
		return `internal:attr=[placeholder="` + a0 + `"i]`, true
	case "get_by_test_id":
		return `internal:testid=[data-testid="` + a0 + `"s]`, true
	case "locator":
		return a0, true
	}
	return "", false
}

// locatorCfg builds ui node locator fields from a chain without its page head and action tail.
func locatorCfg(parts []pyCall) store.M {
	var locs []pyCall
	cfg := store.M{}
	for _, c := range parts {
		if _, ok := byOf[c.name]; ok {
			locs = append(locs, c)
		}
		switch c.name {
		case "nth":
			if len(c.args) > 0 {
				cfg["nth"] = c.args[0]
			}
		case "first":
			cfg["nth"] = 0.0
		case "last":
			cfg["nth"] = -1.0
		}
	}
	if len(locs) == 1 {
		c := locs[0]
		cfg["by"] = byOf[c.name]
		cfg["target"] = arg0(c)
		if n, ok := c.kwargs["name"].(string); ok && c.name == "get_by_role" && n != "" {
			cfg["name"] = n
		}
		if c.kwargs["exact"] == true {
			cfg["exact"] = true
		}
		return cfg
	}
	if len(locs) == 0 {
		return nil
	}
	var pieces []string
	for _, c := range locs {
		s, ok := selectorPiece(c)
		if !ok {
			return nil
		}
		pieces = append(pieces, s)
	}
	cfg["by"] = "css"
	cfg["target"] = strings.Join(pieces, " >> ")
	return cfg
}

func label(action string, cfg store.M) string {
	words := map[string]string{"click": "Click", "dblclick": "Double-click", "fill": "Fill", "press": "Press", "check": "Check",
		"uncheck": "Uncheck", "select": "Select", "hover": "Hover", "upload": "Upload", "open": "Open", "assert": "Check",
		"download": "Download"}
	tgt := store.Str(cfg, "name")
	if tgt == "" {
		tgt = store.Str(cfg, "target")
	}
	w := words[action]
	if w == "" {
		w = action
	}
	s := strings.TrimSpace(w + " " + tgt)
	if action == "fill" && cfg["value"] != nil {
		s += " = " + store.Str(cfg, "value")
	}
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return s
}

var skipPrefixes = []string{"#", "import", "from", "def ", "with sync_playwright", "browser", "context", "run(", "page = ",
	"download = ", "page1 = ", "return"}

// ParseCodegen returns ui node configs (in order) and the lines it could not use.
func ParseCodegen(script string) ([]any, []any) {
	stepsList := []any{}
	skipped := []any{}
	pendingDownload := false
	for _, raw := range strings.Split(strings.ReplaceAll(script, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(raw, "    ") && !strings.HasPrefix(strings.TrimLeft(raw, " "), "page") &&
			!strings.HasPrefix(strings.TrimLeft(raw, " "), "expect(") && !strings.HasPrefix(strings.TrimLeft(raw, " "), "with ") {
			continue
		}
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		skip := false
		for _, pfx := range skipPrefixes {
			if strings.HasPrefix(line, pfx) {
				skip = true
			}
		}
		if skip {
			if strings.HasPrefix(line, "download = ") {
				pendingDownload = false
			}
			continue
		}
		if strings.HasPrefix(line, "with ") && strings.Contains(line, "expect_download") {
			pendingDownload = true
			continue
		}
		if strings.HasPrefix(line, "with ") || line == "context.close()" || line == "browser.close()" {
			continue
		}
		parts, ok := parseLine(line)
		if !ok {
			skipped = append(skipped, line)
			continue
		}
		if parts[0].name == "expect" {
			if len(parts) < 2 || len(parts[0].args) == 0 {
				skipped = append(skipped, line)
				continue
			}
			inner, ok := parts[0].args[0].([]pyCall)
			if !ok || len(inner) == 0 || !strings.HasPrefix(inner[0].name, "page") {
				skipped = append(skipped, line)
				continue
			}
			cfg := locatorCfg(inner[1:])
			matcher := parts[len(parts)-1]
			opMap := map[string][3]string{"to_be_visible": {"visible", "equals", "true"},
				"to_contain_text": {"text", "contains", ""}, "to_have_text": {"text", "equals", ""},
				"to_have_value": {"value", "equals", ""}}
			op, known := opMap[matcher.name]
			if cfg == nil || !known {
				skipped = append(skipped, line)
				continue
			}
			exp := any(op[2])
			if op[2] == "" {
				exp = ""
				if len(matcher.args) > 0 {
					exp = matcher.args[0]
				}
			}
			cfg["action"] = "assert"
			cfg["assertions"] = []any{store.M{"source": op[0], "path": "", "op": op[1], "expected": exp}}
			stepsList = append(stepsList, cfg)
			continue
		}
		if !strings.HasPrefix(parts[0].name, "page") {
			skipped = append(skipped, line)
			continue
		}
		if len(parts) == 2 && parts[1].name == "goto" {
			u := "/"
			if a := arg0(parts[1]); a != "" {
				u = a
			}
			stepsList = append(stepsList, store.M{"action": "open", "url": u})
			continue
		}
		last := parts[len(parts)-1]
		action, ok := actions[last.name]
		if !ok {
			skipped = append(skipped, line)
			continue
		}
		cfg := locatorCfg(parts[1 : len(parts)-1])
		if cfg == nil {
			skipped = append(skipped, line)
			continue
		}
		if pendingDownload && action == "click" {
			action = "download"
			pendingDownload = false
		}
		cfg["action"] = action
		if (action == "fill" || action == "press" || action == "select" || action == "upload") && len(last.args) > 0 {
			v := last.args[0]
			if l, ok := v.([]any); ok {
				v = ""
				if len(l) > 0 {
					v = l[0]
				}
			}
			cfg["value"] = v
		}
		if n := len(stepsList); n > 0 && action == "fill" {
			prev := stepsList[n-1].(store.M)
			same := store.Str(prev, "action") == "click"
			for _, k := range []string{"by", "target", "name", "nth"} {
				if fmt.Sprint(prev[k]) != fmt.Sprint(cfg[k]) {
					same = false
				}
			}
			if same {
				stepsList = stepsList[:n-1]
			}
		}
		stepsList = append(stepsList, cfg)
	}
	return stepsList, skipped
}

// StepsToNodes wraps ui step configs as canvas nodes laid out top to bottom.
func StepsToNodes(stepsList []any) []any {
	nodes := []any{}
	for i, x := range stepsList {
		cfg := x.(store.M)
		l := label(store.Str(cfg, "action"), cfg)
		if store.Str(cfg, "action") == "open" {
			l = "Open " + store.Str(cfg, "url")
			if r := []rune(l); len(r) > 60 {
				l = string(r[:60])
			}
		}
		nodes = append(nodes, store.M{"type": "ui", "position": store.M{"x": 0.0, "y": float64(i * 110)},
			"data": store.M{"label": l, "config": cfg}})
	}
	return nodes
}
