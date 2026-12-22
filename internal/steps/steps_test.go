package steps

import (
	"strings"
	"testing"

	"cleartestflow/internal/store"
)

func TestStepFlagsReachTheCanvas(t *testing.T) {
	list := store.List(Normalize(M{"steps": []any{
		M{"type": "db", "label": "a", "onFail": "continue", "config": M{"sql": "SELECT 1", "transaction": false}},
		M{"type": "wait", "label": "b", "config": M{"ms": 1.0, "onFail": "continue", "disabled": true}},
	}}), "steps")
	nodes, edges := ToGraph(list)
	if len(nodes) != 4 || len(edges) != 3 {
		t.Fatalf("got %d nodes, %d edges", len(nodes), len(edges))
	}
	a, b := store.Obj(nodes[1].(M), "data"), store.Obj(nodes[2].(M), "data")
	if a["onFail"] != "continue" || store.Obj(a, "config")["transaction"] != false {
		t.Fatalf("step a lost settings: %v", a)
	}
	if b["onFail"] != "continue" || b["disabled"] != true {
		t.Fatalf("step b lost settings: %v", b)
	}
	if _, left := store.Obj(b, "config")["onFail"]; left {
		t.Fatal("onFail must move out of config")
	}
}

func TestCheckSteps(t *testing.T) {
	good := []any{
		M{"type": "http", "label": "x", "config": M{"method": "GET", "url": "/", "retries": 1.0}},
		M{"type": "db", "onFail": "stop", "config_json": `{"connection":"a","sql":"SELECT 1"}`},
	}
	if p := CheckSteps(good); len(p) > 0 {
		t.Fatalf("unexpected problems: %v", p)
	}
	for want, step := range map[string]M{
		`unknown field "onfail"`:   {"type": "wait", "onfail": "continue"},
		`unknown field "querry"`:   {"type": "db", "config": M{"querry": "SELECT 1"}},
		`unknown type "sql"`:       {"type": "sql"},
		`onFail must be "stop"`:    {"type": "wait", "onFail": "ignore"},
		`config is not valid JSON`: {"type": "wait", "config": "{ms:"},
		`config must be an object`: {"type": "wait", "config": []any{}},
	} {
		if got := strings.Join(CheckSteps([]any{step}), "\n"); !strings.Contains(got, want) {
			t.Errorf("want %s, got %q", want, got)
		}
	}
}

func TestCheckNodesAndSettings(t *testing.T) {
	nodes, _ := ToGraph([]any{M{"type": "log", "label": "x", "config": M{"message": "hi"}, "onFail": "continue"}})
	if p := CheckNodes(nodes); len(p) > 0 {
		t.Fatalf("unexpected problems: %v", p)
	}
	misplaced := []any{M{"type": "log", "data": M{"config": M{"onFail": "continue"}}}}
	if p := CheckNodes(misplaced); len(p) != 1 {
		t.Fatalf("onFail inside config has no effect on a node and must be reported: %v", p)
	}
	if p := CheckSettings(M{"stopOnFail": false, "stopOnError": true}); len(p) != 1 {
		t.Fatalf("got %v", p)
	}
}
