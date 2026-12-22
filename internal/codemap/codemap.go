// Package codemap stores code maps: how a program runs (screen → API → code → database), drawn by a
// coding assistant. Kind "feature" is the whole path of one feature; kind "changes" is what a branch
// changed with the paths into and out of each change. Selected nodes turn into a test flow.
package codemap

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"cleartestflow/internal/steps"
	"cleartestflow/internal/store"
)

type M = store.M

var (
	layers  = []string{"ui", "api", "logic", "db", "external", "outcome"}
	changes = map[string]bool{"added": true, "modified": true, "removed": true}
	spaces  = regexp.MustCompile(`\s+`)
)

// Guide tells a coding assistant how to draw a map.
var Guide = strings.TrimSpace(`
A code map shows how a program runs, so a person can pick where to start testing.
Save it with save_code_map. Two kinds:

kind "feature" – the user names a feature ("submit an order"). Trace it from the code: the screen or entry
  point, the API/route, the functions it calls (only the ones that decide something), the tables it reads and
  writes, other systems it calls, and the results the user can see (success and each error/branch).
kind "changes" – what the current branch changed against a base (usually main).
  1. git diff --name-only <base>...HEAD and read the diff.
  2. Each changed function/SQL/page becomes a node with change = added|modified|removed and a short
     changeNote saying what behaves differently now (not what the code text is).
  3. Add unchanged context nodes so every change is reachable: walk UP to the nearest entry points a tester
     can use (page, API, job) and DOWN to the tables/systems it touches. Context nodes have no change field.
  4. source.files lists every changed file with the node ids it maps to; files that map to nothing
     (tests, config, docs) go in with nodes: [] so nothing is silently dropped.
  5. source.commit = git rev-parse HEAD, source.branch, source.base.

Keep it readable: aim for 25 nodes or fewer. Merge look-alike results into one node (e.g. all form validation
messages of one page = one outcome node with several tests). In changes maps add only the context needed to
reach and check a change, not every endpoint that shares a model.

Locations: every node with a file also gets "anchor" = one exact line copied from that file (the line that
best identifies the node, e.g. the route decorator or the ` + "`if`" + `). ClearTestFlow searches the file for it and corrects
"line". save_code_map answers with locationCheck: fix every node listed under problems and save again.

Specs (both kinds): if the repo has a written spec for this feature or change, read it and fill "spec".
Look for openspec/changes/<change>/specs/**/spec.md (OpenSpec: "## ADDED|MODIFIED|REMOVED Requirements",
"### Requirement: ...", "#### Scenario: ..." with GIVEN/WHEN/THEN lines), openspec/specs/**, or any spec/
requirements markdown the user names. Link nodes to requirements with "requirements":["R1"].
- When a node is linked to a requirement, its tests' expected values come from the scenario's THEN, not from
  what the code does. If code and spec disagree, keep the spec's expectation and add a question.
- Do not invent a spec when there is none; leave "spec" out.
ClearTestFlow shows the gaps: requirements no node implements, and (changes maps) changed nodes no requirement asks for.

Questions: when the code does something that looks unintended or that a person must confirm (a reset link that
can be reused, an error that reveals whether an account exists, data shown to the wrong role), set "question"
on that node: one sentence a product owner can answer yes/no. Tests on a question node describe the CURRENT
behavior; ClearTestFlow leaves them out of generated flows unless the user opts in.

Conditions: tests that only pass in a special state list it in "conditions" (plain sentences, e.g.
"Fresh database", "Backend restarted with SMTP_HOST empty"). Put shared needs in setups instead.

Environment: describe what the tests need in "environment" (hosts as variables, secret NAMES with a hint where
the value comes from, database connections). ClearTestFlow can create it in one click; never put secret values in it.
If list_environments already has a matching environment, set "defaultEnvId" instead.

Map JSON:
{"kind":"feature|changes", "name":"short title", "description":"one or two sentences",
  "source":{"repoPath":"absolute path of the repo", "branch":"", "base":"main", "commit":"<sha>",
            "feature":"what the user asked for", "files":[{"path":"src/x.cs","change":"modified","nodes":["n3"]}]},
  "spec":{"title":"", "source":"openspec/changes/add-x/specs/orders/spec.md",
          "requirements":[{"id":"R1", "title":"", "change":"added|modified|removed" (delta specs only),
                           "text":"The system SHALL ...",
                           "scenarios":[{"name":"", "given":"", "when":"", "then":""}]}]},
  "environment":{"name":"", "variables":[{"key":"baseUrl","value":"http://localhost:8000"}],
                 "secrets":[{"name":"adminPassword","hint":"FIRST_SUPERUSER_PASSWORD in .env"}],
                 "databases":[{"name":"app","driver":"postgres|mssql|sqlite","server":"localhost","port":"5432",
                               "database":"app","user":"postgres","passwordSecret":"dbPassword","path":"(sqlite file)"}]},
  "setups":[{"id":"login-api","label":"Sign in by API","steps":[<test steps>]}],
  "nodes":[{"id":"n1", "layer":"` + strings.Join(layers, "|") + `", "label":"max ~6 words",
            "detail":"what this step does, 1-2 sentences", "file":"src/x.cs", "line":120,
            "anchor":"exact line from the file",
            "change":"added|modified|removed" (changes maps only), "changeNote":"",
            "entry":true (a tester can start here: a page, an API, a job),
            "requirements":["R1"], "question":"", "conditions":[""],
            "needs":["login-api"] (setup ids its tests need),
            "tests":[<test steps that prove this node works>]}],
  "edges":[{"source":"n1","target":"n2","label":"condition, only on branches (e.g. qty > stock)"}],
  "defaultEnvId":"environment id from list_environments (optional)",
  "notes":"anything uncertain: dynamic SQL, code you could not follow, assumptions"}

Layers: ui = a screen or button; api = an HTTP route/endpoint; logic = a function that decides something;
db = a table read/write or stored procedure; external = another system, queue, file or scheduled job;
outcome = a result the user sees (success message, each error code). Put every error branch on its own outcome
node, with the condition on the edge leading to it.

Test steps use the ClearTestFlow step format (same as save_flow steps): {"type","label","config"}.
- Entry and outcome nodes should have tests. db nodes: a SELECT that proves the row changed.
- logic nodes usually have no tests (they are tested through their entry point); leave tests empty.
- Steps of one node must run on their own after its setups: do not rely on variables saved by other nodes'
  tests unless that node is always upstream. Use {{env.X}} / {{secret.X}} for hosts and passwords.
- Never put real customer data or passwords in a map.

` + steps.NodeGuide)

func path(id string) string { return filepath.Join(store.Maps, filepath.Base(id)+".json") }

func strs(v any) []any {
	out := []any{}
	l, _ := v.([]any)
	for _, x := range l {
		if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Normalize fills defaults and drops broken references so the page can always draw the map.
func Normalize(m M) M {
	if k := store.Str(m, "kind"); k != "feature" && k != "changes" {
		m["kind"] = "feature"
	}
	for k, def := range map[string]any{"name": "Untitled map", "description": "", "notes": ""} {
		if _, ok := m[k]; !ok || m[k] == nil {
			m[k] = def
		}
	}
	if store.Obj(m, "source") == nil {
		m["source"] = M{}
	}
	setups := []any{}
	for _, s := range store.Objs(m, "setups") {
		if store.Str(s, "id") != "" {
			s["steps"] = store.List(steps.Normalize(M{"steps": s["steps"]}), "steps")
			setups = append(setups, s)
		}
	}
	m["setups"] = setups
	reqIDs := map[string]bool{}
	if spec := store.Obj(m, "spec"); len(spec) > 0 {
		reqs := []any{}
		for i, r := range store.Objs(spec, "requirements") {
			if store.Str(r, "id") == "" {
				r["id"] = fmt.Sprintf("R%d", i+1)
			} else {
				r["id"] = store.Str(r, "id")
			}
			if !changes[store.Str(r, "change")] {
				delete(r, "change")
			}
			sc := []any{}
			for _, s := range store.Objs(r, "scenarios") {
				sc = append(sc, s)
			}
			r["scenarios"] = sc
			reqs = append(reqs, r)
			reqIDs[store.Str(r, "id")] = true
		}
		spec["requirements"] = reqs
	} else {
		delete(m, "spec")
	}
	nodes, seen := []any{}, map[string]bool{}
	for i, n := range store.Objs(m, "nodes") {
		id := store.Str(n, "id")
		if id == "" {
			id = fmt.Sprintf("n%d", i+1)
		}
		n["id"] = id
		if seen[id] {
			continue
		}
		seen[id] = true
		if !contains(layers, store.Str(n, "layer")) {
			n["layer"] = "logic"
		}
		if !changes[store.Str(n, "change")] {
			delete(n, "change")
		}
		if store.Str(n, "label") == "" {
			n["label"] = id
		}
		n["tests"] = store.List(steps.Normalize(M{"steps": n["tests"]}), "steps")
		n["needs"] = strs(n["needs"])
		n["conditions"] = strs(n["conditions"])
		reqs := []any{}
		for _, r := range strs(n["requirements"]) {
			if reqIDs[r.(string)] {
				reqs = append(reqs, r)
			}
		}
		n["requirements"] = reqs
		if strings.TrimSpace(store.Str(n, "question")) == "" {
			delete(n, "question")
		}
		if l := lineOf(n); l > 0 {
			n["line"] = l
		} else {
			n["line"] = nil
		}
		nodes = append(nodes, n)
	}
	m["nodes"] = nodes
	edges := []any{}
	for _, e := range store.Objs(m, "edges") {
		s, t := store.Str(e, "source"), store.Str(e, "target")
		if seen[s] && seen[t] {
			edges = append(edges, M{"source": s, "target": t, "label": store.Str(e, "label")})
		}
	}
	m["edges"] = edges
	return m
}

func lineOf(n M) int {
	switch v := n["line"].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case string:
		i, _ := strconv.Atoi(strings.TrimSpace(v))
		return i
	}
	return 0
}

func norm(s string) string { return strings.TrimSpace(spaces.ReplaceAllString(s, " ")) }

// CheckLocations finds each node's anchor line in its file, corrects "line" and marks nodes whose location
// cannot be confirmed.
func CheckLocations(m M) M {
	repo := store.DataPath(store.Str(store.Obj(m, "source"), "repoPath"))
	var root string
	if repo != "" {
		if st, err := os.Stat(repo); err == nil && st.IsDir() {
			root, _ = filepath.Abs(repo)
		}
	}
	out := M{"checked": 0, "fixed": 0, "problems": []any{}}
	if root == "" {
		out["note"] = "source.repoPath is missing or not a folder; locations were not checked"
	}
	cache := map[string][]string{}
	checked, fixed := 0, 0
	problems := []any{}
	for _, n := range store.Objs(m, "nodes") {
		delete(n, "locationIssue")
		file := store.Str(n, "file")
		if file == "" || root == "" {
			continue
		}
		p, _ := filepath.Abs(filepath.Join(root, file))
		rel, err := filepath.Rel(root, p)
		st, serr := os.Stat(p)
		line := lineOf(n)
		if err != nil || strings.HasPrefix(rel, "..") || serr != nil || st.IsDir() {
			n["locationIssue"] = "fileNotFound"
		} else {
			lines, ok := cache[p]
			if !ok {
				b, _ := os.ReadFile(p)
				lines = strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
				if len(lines) > 0 && lines[len(lines)-1] == "" {
					lines = lines[:len(lines)-1]
				}
				cache[p] = lines
			}
			anchor := ""
			for _, x := range strings.Split(store.Str(n, "anchor"), "\n") {
				if strings.TrimSpace(x) != "" {
					anchor = norm(x)
					break
				}
			}
			switch {
			case anchor != "":
				best := 0
				for i, l := range lines {
					if strings.Contains(norm(l), anchor) {
						h := i + 1
						ref := line
						if ref == 0 {
							ref = h
						}
						if best == 0 || abs(h-ref) < abs(best-ref) {
							best = h
						}
					}
				}
				if best == 0 {
					n["locationIssue"] = "anchorNotFound"
				} else if best != line {
					n["line"] = best
					fixed++
				}
			case line > 0 && (line < 1 || line > len(lines)):
				n["locationIssue"] = "lineOutOfRange"
			case line > 0:
				n["locationIssue"] = "noAnchor"
			}
		}
		checked++
		if issue := store.Str(n, "locationIssue"); issue != "" {
			problems = append(problems, M{"node": n["id"], "file": file, "line": n["line"], "issue": issue})
		}
	}
	out["checked"], out["fixed"], out["problems"] = checked, fixed, problems
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// Gaps compares spec and code: requirements nothing implements, and changed nodes no requirement asks for.
func Gaps(m M) any {
	spec := store.Obj(m, "spec")
	if spec == nil {
		return nil
	}
	linked := map[string]bool{}
	for _, n := range store.Objs(m, "nodes") {
		for _, r := range store.List(n, "requirements") {
			linked[fmt.Sprint(r)] = true
		}
	}
	noCode := []any{}
	for _, r := range store.Objs(spec, "requirements") {
		if !linked[store.Str(r, "id")] && store.Str(r, "change") != "removed" {
			noCode = append(noCode, r["id"])
		}
	}
	noSpec := []any{}
	if store.Str(m, "kind") == "changes" {
		for _, n := range store.Objs(m, "nodes") {
			if store.Str(n, "change") != "" && len(store.List(n, "requirements")) == 0 {
				noSpec = append(noSpec, n["id"])
			}
		}
	}
	return M{"requirementsWithoutCode": noCode, "changesWithoutRequirement": noSpec}
}

func count(nodes []M, f func(M) bool) int {
	c := 0
	for _, n := range nodes {
		if f(n) {
			c++
		}
	}
	return c
}

// List returns map summaries, newest first.
func List() []M {
	out := []M{}
	files, _ := filepath.Glob(filepath.Join(store.Maps, "*.json"))
	for _, p := range files {
		var m M
		if !store.ReadJSON(p, &m) {
			continue
		}
		nodes := store.Objs(m, "nodes")
		g := store.Obj(m, "gaps")
		src := store.Obj(m, "source")
		s := M{"nodeCount": len(nodes),
			"changed":   count(nodes, func(n M) bool { return store.Str(n, "change") != "" }),
			"questions": count(nodes, func(n M) bool { return store.Str(n, "question") != "" }),
			"gaps":      len(store.List(g, "requirementsWithoutCode")) + len(store.List(g, "changesWithoutRequirement")),
			"hasSpec":   len(store.Obj(m, "spec")) > 0,
			"branch":    nilIfEmpty(store.Str(src, "branch")), "feature": nilIfEmpty(store.Str(src, "feature"))}
		for _, k := range []string{"id", "kind", "name", "description", "updatedAt", "createdAt"} {
			s[k] = m[k]
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return store.Str(out[i], "updatedAt") > store.Str(out[j], "updatedAt") })
	return out
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Get returns one map with a freshness check against its repo, or nil.
func Get(id string) M {
	var m M
	if !store.ReadJSON(path(id), &m) {
		return nil
	}
	m["freshness"] = Freshness(store.Obj(m, "source"))
	m["envName"] = nil
	if envID := store.Str(m, "defaultEnvId"); envID != "" {
		if e := store.GetEnv(envID); e != nil {
			m["envName"] = e["name"]
		}
	}
	return m
}

// Save inserts or updates a map; corrects locations and records spec gaps.
func Save(m M) (M, error) {
	m = Normalize(m)
	for _, k := range []string{"freshness", "envName", "locationCheck"} {
		delete(m, k)
	}
	unlock := store.Lock()
	defer unlock()
	if store.Str(m, "id") == "" {
		m["id"] = store.NewID("map")
	}
	var old M
	store.ReadJSON(path(store.Str(m, "id")), &old)
	if old == nil {
		old = M{}
	}
	if _, has := m["version"]; has && old["version"] != nil && store.Num(m, "version", 0) < store.Num(old, "version", 0) {
		return nil, store.ErrConflict
	}
	check := CheckLocations(m)
	m["gaps"] = Gaps(m)
	m["createdAt"] = firstOf(store.Str(old, "createdAt"), store.Str(m, "createdAt"), store.Now())
	m["updatedAt"] = store.Now()
	m["version"] = store.Num(old, "version", 0) + 1
	if err := store.WriteJSON(path(store.Str(m, "id")), m); err != nil {
		return nil, err
	}
	res := M{}
	for k, v := range m {
		res[k] = v
	}
	res["locationCheck"] = check
	return res, nil
}

func firstOf(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// Delete removes a map.
func Delete(id string) { os.Remove(path(id)) }

// CreateEnv creates the environment a map describes (secrets empty) and makes it the map's default.
func CreateEnv(m M) (M, error) {
	tpl := store.Obj(m, "environment")
	if len(tpl) == 0 {
		return nil, fmt.Errorf("this map has no environment")
	}
	vars, dbs, secs := []any{}, []any{}, []any{}
	for _, v := range store.Objs(tpl, "variables") {
		if store.Str(v, "key") != "" {
			vars = append(vars, M{"key": v["key"], "value": store.Str(v, "value")})
		}
	}
	for _, d := range store.Objs(tpl, "databases") {
		if store.Str(d, "name") != "" {
			dbs = append(dbs, d)
		}
	}
	for _, s := range store.Objs(tpl, "secrets") {
		if store.Str(s, "name") != "" {
			secs = append(secs, M{"name": s["name"], "value": ""})
		}
	}
	env, err := store.SaveEnv(M{"name": firstOf(store.Str(tpl, "name"), store.Str(m, "name")), "variables": vars,
		"databases": dbs, "secrets": secs})
	if err != nil {
		return nil, err
	}
	m["defaultEnvId"] = env["id"]
	delete(m, "version")
	if _, err := Save(m); err != nil {
		return nil, err
	}
	return env, nil
}

func git(repo string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Freshness compares the commit a map was drawn from with the repo's HEAD now.
func Freshness(src M) any {
	repo, commit := store.DataPath(store.Str(src, "repoPath")), store.Str(src, "commit")
	if repo == "" || commit == "" {
		return nil
	}
	if st, err := os.Stat(repo); err != nil || !st.IsDir() {
		return nil
	}
	head := git(repo, "rev-parse", "HEAD")
	if head == "" {
		return nil
	}
	branch := git(repo, "rev-parse", "--abbrev-ref", "HEAD")
	return M{"head": head, "branch": branch, "stale": !strings.HasPrefix(head, commit) && !strings.HasPrefix(commit, head)}
}

// Order returns selected node ids in run order: upstream first, then by map order.
func Order(m M, ids []string) []string {
	nodes := store.Objs(m, "nodes")
	pos := map[string]int{}
	preds := map[string][]string{}
	for i, n := range nodes {
		pos[store.Str(n, "id")] = i
		preds[store.Str(n, "id")] = nil
	}
	for _, e := range store.Objs(m, "edges") {
		t := store.Str(e, "target")
		preds[t] = append(preds[t], store.Str(e, "source"))
	}
	depth := map[string]int{}
	var d func(id string, stack map[string]bool) int
	d = func(id string, stack map[string]bool) int {
		if v, ok := depth[id]; ok {
			return v
		}
		if stack[id] {
			return 0
		}
		stack[id] = true
		best := -1
		for _, p := range preds[id] {
			if v := d(p, stack); v > best {
				best = v
			}
		}
		delete(stack, id)
		depth[id] = best + 1
		return depth[id]
	}
	keep, seen := []string{}, map[string]bool{}
	for _, id := range ids {
		if _, ok := pos[id]; ok && !seen[id] {
			seen[id] = true
			keep = append(keep, id)
		}
	}
	sort.SliceStable(keep, func(i, j int) bool {
		di, dj := d(keep[i], map[string]bool{}), d(keep[j], map[string]bool{})
		if di != dj {
			return di < dj
		}
		return pos[keep[i]] < pos[keep[j]]
	})
	return keep
}

// ToFlow builds and saves a test flow from selected nodes; question nodes are skipped unless asked for.
func ToFlow(m M, ids []string, name string, withSetup, withQuestions bool) (M, error) {
	byID := map[string]M{}
	for _, n := range store.Objs(m, "nodes") {
		byID[store.Str(n, "id")] = n
	}
	picked := Order(m, ids)
	setups := map[string]M{}
	for _, s := range store.Objs(m, "setups") {
		setups[store.Str(s, "id")] = s
	}
	var run []string
	skipped := []any{}
	for _, id := range picked {
		if withQuestions || store.Str(byID[id], "question") == "" {
			run = append(run, id)
		} else {
			skipped = append(skipped, byID[id]["label"])
		}
	}
	stepsList, used := []any{}, map[string]bool{}
	untested, conditions := []any{}, []any{}
	if withSetup {
		for _, id := range run {
			for _, sid := range store.List(byID[id], "needs") {
				s := fmt.Sprint(sid)
				if st, ok := setups[s]; ok && !used[s] {
					used[s] = true
					stepsList = append(stepsList, store.List(st, "steps")...)
				}
			}
		}
	}
	condSeen := map[string]bool{}
	for _, id := range run {
		n := byID[id]
		for _, c := range store.List(n, "conditions") {
			if cs := fmt.Sprint(c); !condSeen[cs] {
				condSeen[cs] = true
				conditions = append(conditions, cs)
			}
		}
		if t := store.List(n, "tests"); len(t) > 0 {
			stepsList = append(stepsList, t...)
		} else {
			untested = append(untested, n["label"])
		}
	}
	nodes, edges := steps.ToGraph(stepsList)
	labels := []string{}
	for _, id := range picked {
		labels = append(labels, store.Str(byID[id], "label"))
	}
	desc := store.Str(m, "name") + ": " + strings.Join(labels, " → ")
	if len(conditions) > 0 {
		desc += "\nBefore running: " + joinAny(conditions, "; ")
	}
	if len(untested) > 0 {
		desc += "\nNo direct test, covered by earlier steps: " + joinAny(untested, ", ")
	}
	if len(skipped) > 0 {
		desc += "\nLeft out (behavior to confirm): " + joinAny(skipped, ", ")
	}
	if name == "" {
		first := ""
		if len(labels) > 0 {
			first = labels[0]
		}
		name = store.Str(m, "name") + " · " + first
	}
	pickedAny := []any{}
	for _, p := range picked {
		pickedAny = append(pickedAny, p)
	}
	flow, err := store.SaveFlow(M{"name": name, "description": desc, "tags": []any{"code-map"}, "nodes": nodes,
		"edges": edges, "settings": M{"stopOnFail": false, "dbMode": "commit", "screenshots": "every", "video": true},
		"defaultEnvId": m["defaultEnvId"], "fromMap": M{"id": m["id"], "nodes": pickedAny}})
	if err != nil {
		return nil, err
	}
	return M{"flow": M{"id": flow["id"], "name": flow["name"]}, "steps": len(stepsList), "untested": untested,
		"skippedQuestions": skipped, "conditions": conditions}, nil
}

func joinAny(xs []any, sep string) string {
	s := make([]string, len(xs))
	for i, x := range xs {
		s[i] = fmt.Sprint(x)
	}
	return strings.Join(s, sep)
}
