// Package runs starts flow runs in the background and serves their events.
package runs

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"cleartestflow/internal/runner"
	"cleartestflow/internal/store"
)

type M = store.M

type state struct {
	mu     sync.Mutex
	events []M
	done   bool
}

var (
	mu     sync.Mutex
	active = map[string]*state{}
	// OnEnd is called after a run is finished and saved (the window uses it to refresh).
	OnEnd func(runID string)
)

// Start writes input.json (secret names only) and run.json and executes the flow in a goroutine.
func Start(flow M, envID string, options M, trigger string) (string, error) {
	var env M
	if envID != "" {
		if env = store.GetEnv(envID); env == nil {
			return "", fmt.Errorf("environment not found")
		}
	}
	id := store.NewID("run")
	dir := store.RunDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	secrets := map[string]string{}
	if envID != "" {
		secrets = store.EnvSecrets(envID)
	}
	names := make([]string, 0, len(secrets))
	for k := range secrets {
		names = append(names, k)
	}
	input := M{"flow": flow, "env": env, "options": options}
	if err := store.WriteJSON(filepath.Join(dir, "input.json"), M{"flow": flow, "env": env, "secretNames": names,
		"options": options}); err != nil {
		return "", err
	}
	opts := M{}
	for k, v := range options {
		if k != "onlyNodes" {
			opts[k] = v
		}
	}
	snap := M{}
	for _, k := range []string{"nodes", "edges", "settings", "name"} {
		snap[k] = flow[k]
	}
	var envName any
	if env != nil {
		envName = env["name"]
	}
	run := M{"id": id, "flowId": flow["id"], "flowName": flow["name"], "envId": envID, "envName": envName,
		"status": "running", "startedAt": store.Now(), "trigger": trigger, "options": opts, "flow": snap,
		"pid": os.Getpid()}
	if err := store.SaveRun(run); err != nil {
		return "", err
	}
	st := &state{}
	mu.Lock()
	active[id] = st
	mu.Unlock()
	input = store.Clone(input)
	input["secrets"] = secretValues(secrets)
	go execute(id, dir, input, st)
	return id, nil
}

func secretValues(secrets map[string]string) M {
	out := M{}
	for k, v := range secrets {
		out[k] = v
	}
	return out
}

func execute(id, dir string, input M, st *state) {
	final := runner.Execute(dir, input, func(evt M) {
		st.mu.Lock()
		st.events = append(st.events, evt)
		st.mu.Unlock()
	})
	run := store.GetRun(id)
	if run == nil {
		run = M{"id": id}
	}
	for _, k := range []string{"status", "durationMs", "summary", "video", "results", "variables"} {
		run[k] = final[k]
	}
	run["endedAt"] = store.Now()
	_ = store.SaveRun(run)
	if fid := store.Str(run, "flowId"); fid != "" {
		store.SetFlowLastRun(fid, M{"runId": id, "status": run["status"], "at": run["endedAt"],
			"durationMs": run["durationMs"], "summary": run["summary"]})
	}
	st.mu.Lock()
	st.done = true
	st.mu.Unlock()
	if OnEnd != nil {
		OnEnd(id)
	}
}

// Running counts runs still executing in this process.
func Running() int {
	mu.Lock()
	defer mu.Unlock()
	n := 0
	for _, s := range active {
		s.mu.Lock()
		if !s.done {
			n++
		}
		s.mu.Unlock()
	}
	return n
}

// Events returns the events of a run from index `from` on and whether the run has ended.
// Runs started by another process are read from their events.jsonl.
func Events(id string, from int) ([]M, bool) {
	mu.Lock()
	st := active[id]
	mu.Unlock()
	if st != nil {
		st.mu.Lock()
		defer st.mu.Unlock()
		if from > len(st.events) {
			from = len(st.events)
		}
		return append([]M{}, st.events[from:]...), st.done
	}
	var out []M
	if f, err := os.Open(filepath.Join(store.RunDir(id), "events.jsonl")); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		i := 0
		for sc.Scan() {
			if i >= from {
				var e M
				if json.Unmarshal(sc.Bytes(), &e) == nil {
					out = append(out, e)
				}
			}
			i++
		}
		f.Close()
	}
	run := store.GetRun(id)
	done := run == nil || store.Str(run, "status") != "running"
	if done && run != nil && len(out) == 0 && from == 0 {
		out = append(out, M{"type": "run_end", "status": run["status"]})
	}
	return out, done
}

// Stop asks a run to stop (works across processes through a STOP file).
func Stop(id string) {
	d := store.RunDir(id)
	if _, err := os.Stat(d); err == nil {
		_ = os.WriteFile(filepath.Join(d, "STOP"), []byte("stop"), 0o644)
	}
}
