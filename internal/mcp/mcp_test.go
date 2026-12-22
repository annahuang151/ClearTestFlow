package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cleartestflow/internal/store"
)

func setup(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "cleartestflow-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := store.Init(filepath.Join(dir, "data")); err != nil {
		t.Fatal(err)
	}
	env, err := store.SaveEnv(M{"name": "local", "databases": []any{M{"name": "main", "driver": "sqlite", "path": "test.db"}},
		"secrets": []any{M{"name": "password", "value": "s3cret-Value"}}})
	if err != nil {
		t.Fatal(err)
	}
	return store.Str(env, "id")
}

func save(t *testing.T, args M) string {
	t.Helper()
	out, err := call("save_flow", args)
	if err != nil {
		t.Fatal(err)
	}
	return store.Str(out.(M), "id")
}

func sqlStep(label, sql string, more M) M {
	cfg := M{"connection": "main", "sql": sql}
	for k, v := range more {
		cfg[k] = v
	}
	return M{"type": "db", "label": label, "config": cfg}
}

func TestSaveFlowKeepsEverySetting(t *testing.T) {
	env := setup(t)
	step := sqlStep("a", "SELECT 1", M{"transaction": false})
	step["onFail"] = "continue"
	f := store.GetFlow(save(t, M{"name": "x", "defaultEnvId": env, "tags": []any{"db"}, "settings": M{"stopOnFail": false}, "steps": []any{step}}))
	if store.Str(f, "defaultEnvId") != env || len(store.List(f, "tags")) != 1 || store.Obj(f, "settings")["stopOnFail"] != false {
		t.Fatalf("flow settings were lost: %v", f)
	}
	data := store.Obj(store.Objs(f, "nodes")[1], "data")
	if data["onFail"] != "continue" || store.Obj(data, "config")["transaction"] != false {
		t.Fatalf("step settings were lost: %v", data)
	}
}

func TestSaveFlowRefusesWhatItDoesNotKnow(t *testing.T) {
	setup(t)
	for want, args := range map[string]M{
		`unknown field "querry"`:      {"name": "x", "steps": []any{M{"type": "db", "config": M{"querry": "SELECT 1"}}}},
		`unknown field "stopOnError"`: {"name": "x", "settings": M{"stopOnError": true}},
		`no environment has the id`:   {"name": "x", "defaultEnvId": "env_missing"},
	} {
		if _, err := call("save_flow", args); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %s, got %v", want, err)
		}
	}
	if n := len(store.ListFlows()); n != 0 {
		t.Fatalf("%d refused flows were saved", n)
	}
	if err := checkArgs("run_flow", M{"id": "x", "environment": "y"}); err == nil || !strings.Contains(err.Error(), "environment") {
		t.Fatalf("got %v", err)
	}
}

func TestRunUsesDefaultEnvironmentAndContinues(t *testing.T) {
	env := setup(t)
	failing := sqlStep("fails", "SELECT 1 AS n", M{"assertions": []any{M{"source": "rows", "path": "n", "op": "equals", "expected": "2"}}})
	failing["onFail"] = "continue"
	inTx := sqlStep("vacuum in a transaction", "VACUUM", nil)
	inTx["onFail"] = "continue"
	id := save(t, M{"name": "x", "defaultEnvId": env, "steps": []any{failing, inTx,
		sqlStep("vacuum without", "VACUUM", M{"transaction": false}),
		M{"type": "log", "label": "secret", "config": M{"message": "pw {{secret.password}}"}}}})
	out, err := call("run_flow", M{"id": id})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, s := range out.(M)["steps"].([]M) {
		if l := store.Str(s, "label"); l != "Start" && l != "End" {
			got = append(got, l+"="+store.Str(s, "status"))
		}
	}
	want := "fails=failed vacuum in a transaction=error vacuum without=passed secret=passed"
	if strings.Join(got, " ") != want {
		t.Fatalf("got  %s\nwant %s", strings.Join(got, " "), want)
	}
	_ = filepath.WalkDir(store.Data, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("s3cret-Value")) {
				t.Errorf("the secret is readable in %s", p)
			}
		}
		return nil
	})
}

func TestServeReportsRefusedArguments(t *testing.T) {
	setup(t)
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_flows","arguments":{"filter":"x"}}}` + "\n"
	var out bytes.Buffer
	Serve(strings.NewReader(in), &out)
	var msg M
	if err := json.Unmarshal(out.Bytes(), &msg); err != nil {
		t.Fatal(err)
	}
	if store.Obj(msg, "result")["isError"] != true || !strings.Contains(out.String(), "filter") {
		t.Fatalf("got %s", out.String())
	}
}
