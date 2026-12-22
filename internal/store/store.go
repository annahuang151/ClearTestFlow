// Package store keeps all ClearTestFlow data as JSON files under one data folder.
//
// The window and the MCP process are separate processes that share this folder, so every write goes
// through a temp file + rename (readers never see half a file) and read-modify-write of shared files
// holds a lock file (data/.lock) that both processes respect.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// M is a JSON object.
type M = map[string]any

var (
	Data  string
	Flows string
	Runs  string
	Maps  string
	mu    sync.Mutex
)

// ErrConflict means the file was changed by someone else since it was read.
var ErrConflict = errors.New("changed elsewhere")

// ErrNotFound marks a missing record.
var ErrNotFound = errors.New("not found")

// Init sets the data folder and creates its sub folders.
func Init(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	Data = abs
	Flows = filepath.Join(Data, "flows")
	Runs = filepath.Join(Data, "runs")
	Maps = filepath.Join(Data, "maps")
	for _, p := range []string{Data, Flows, Runs, Maps} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// DataPath resolves a path relative to the data folder; absolute paths are returned as they are.
func DataPath(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(Data, p)
}

// MovedDataPath maps a missing absolute path inside an earlier location of the data folder
// (e.g. C:\old\data\demo.db) to the same file under the current data folder, as a relative path.
func MovedDataPath(p string) (string, bool) {
	if p == "" || !filepath.IsAbs(p) {
		return p, false
	}
	if _, err := os.Stat(p); err == nil {
		return p, false
	}
	parts := strings.Split(filepath.Clean(p), string(filepath.Separator))
	base := filepath.Base(Data)
	for i := len(parts) - 2; i >= 0; i-- {
		if !strings.EqualFold(parts[i], base) {
			continue
		}
		rel := filepath.Join(parts[i+1:]...)
		if _, err := os.Stat(filepath.Join(Data, rel)); err == nil {
			return rel, true
		}
	}
	return p, false
}

// NewID returns a short sortable id: prefix + time + random.
func NewID(prefix string) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s_%x%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(b))
}

// Now is local time in ISO format, second precision.
func Now() string { return time.Now().Format("2006-01-02T15:04:05") }

// Lock serialises read-modify-write across goroutines and processes; call the returned func to release.
func Lock() func() {
	mu.Lock()
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(filepath.Join(Data, ".lock")),
		windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_HIDDEN, 0)
	if err != nil {
		return mu.Unlock
	}
	ol := new(windows.Overlapped)
	if windows.LockFileEx(h, windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, ol) != nil {
		windows.CloseHandle(h)
		return mu.Unlock
	}
	return func() {
		_ = windows.UnlockFileEx(h, 0, 1, 0, ol)
		windows.CloseHandle(h)
		mu.Unlock()
	}
}

func retry(f func() error) error {
	var err error
	for i := 0; i < 25; i++ {
		if err = f(); err == nil || errors.Is(err, os.ErrNotExist) {
			return err
		}
		time.Sleep(time.Duration(10+i*10) * time.Millisecond)
	}
	return err
}

// ReadJSON decodes a file into v; a missing file leaves v untouched and returns false.
func ReadJSON(path string, v any) bool {
	var b []byte
	err := retry(func() (e error) { b, e = os.ReadFile(path); return })
	if err != nil || len(b) == 0 {
		return false
	}
	return json.Unmarshal(b, v) == nil
}

// WriteJSON writes v atomically (temp file + rename), retrying while another process holds the file.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, b)
}

// WriteFile writes bytes atomically.
func WriteFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := retry(func() error { return os.Rename(tmp, path) }); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func readM(path string) M {
	var m M
	if ReadJSON(path, &m) {
		return m
	}
	return nil
}

func readList(path string) []M {
	var l []M
	ReadJSON(path, &l)
	if l == nil {
		l = []M{}
	}
	return l
}

// Clone deep-copies a JSON value.
func Clone[T any](v T) T {
	var out T
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &out)
	return out
}

// ---------- small accessors for JSON objects ----------

// Str reads a string field ("" when missing or not a string; numbers are formatted).
func Str(m M, k string) string {
	switch v := m[k].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprint(v)
	case bool:
		return fmt.Sprint(v)
	}
	return ""
}

// Obj reads an object field (nil when missing).
func Obj(m M, k string) M {
	if v, ok := m[k].(map[string]any); ok {
		return v
	}
	return nil
}

// List reads an array field (nil when missing).
func List(m M, k string) []any {
	if v, ok := m[k].([]any); ok {
		return v
	}
	return nil
}

// Objs reads an array field keeping only objects.
func Objs(m M, k string) []M {
	var out []M
	for _, x := range List(m, k) {
		if o, ok := x.(map[string]any); ok {
			out = append(out, o)
		}
	}
	return out
}

// Truthy is Python-style truthiness of a field.
func Truthy(m M, k string) bool { return IsTruthy(m[k]) }

// IsTruthy is Python-style truthiness of a value.
func IsTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case int:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// Num reads a number field (strings are parsed).
func Num(m M, k string, def float64) float64 {
	switch v := m[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		var f float64
		if _, err := fmt.Sscan(strings.TrimSpace(v), &f); err == nil {
			return f
		}
	}
	return def
}

func or(m M, k string, def any) {
	if _, ok := m[k]; !ok || m[k] == nil {
		m[k] = def
	}
}

// ---------- flows ----------

// ListFlows returns all flows, newest change first, without node details.
func ListFlows() []M {
	out := []M{}
	files, _ := filepath.Glob(filepath.Join(Flows, "*.json"))
	for _, p := range files {
		f := readM(p)
		if f == nil {
			continue
		}
		s := M{"nodeCount": len(List(f, "nodes"))}
		for _, k := range []string{"id", "name", "description", "tags", "updatedAt", "createdAt", "lastRun", "version"} {
			s[k] = f[k]
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool { return Str(out[i], "updatedAt") > Str(out[j], "updatedAt") })
	return out
}

// GetFlow returns one flow or nil.
func GetFlow(id string) M { return readM(filepath.Join(Flows, id+".json")) }

// SaveFlow inserts or updates a flow. A flow carrying an older "version" than the file is refused.
func SaveFlow(f M) (M, error) {
	defer Lock()()
	if Str(f, "id") == "" {
		f["id"] = NewID("flow")
		f["createdAt"] = Now()
	}
	old := readM(filepath.Join(Flows, Str(f, "id")+".json"))
	if old == nil {
		old = M{}
	}
	if _, has := f["version"]; has && old["version"] != nil && Num(f, "version", 0) < Num(old, "version", 0) {
		return nil, ErrConflict
	}
	or(f, "createdAt", firstNonEmpty(Str(old, "createdAt"), Now()))
	if _, ok := f["lastRun"]; !ok && old["lastRun"] != nil {
		f["lastRun"] = old["lastRun"]
	}
	or(f, "name", "Untitled flow")
	or(f, "description", "")
	or(f, "tags", []any{})
	or(f, "nodes", []any{})
	or(f, "edges", []any{})
	or(f, "settings", M{})
	f["version"] = Num(old, "version", 0) + 1
	f["updatedAt"] = Now()
	return f, WriteJSON(filepath.Join(Flows, Str(f, "id")+".json"), f)
}

// SetFlowLastRun stores the latest run summary without changing the flow's version or updatedAt.
func SetFlowLastRun(id string, info M) {
	defer Lock()()
	p := filepath.Join(Flows, id+".json")
	if f := readM(p); f != nil {
		f["lastRun"] = info
		_ = WriteJSON(p, f)
	}
}

// DeleteFlow removes a flow file.
func DeleteFlow(id string) { os.Remove(filepath.Join(Flows, filepath.Base(id)+".json")) }

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// ---------- environments & secrets ----------

func envsPath() string    { return filepath.Join(Data, "environments.json") }
func secretsPath() string { return filepath.Join(Data, "secrets.json") }

func readSecrets() map[string]map[string]string {
	sec := map[string]map[string]string{}
	ReadJSON(secretsPath(), &sec)
	return sec
}

// ListEnvs returns environments with secret names but no secret values.
func ListEnvs() []M {
	envs := readList(envsPath())
	sec := readSecrets()
	for _, e := range envs {
		names := []any{}
		keys := make([]string, 0)
		for k := range sec[Str(e, "id")] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			names = append(names, k)
		}
		e["secretNames"] = names
	}
	return envs
}

// GetEnv returns one environment (no secret values) or nil.
func GetEnv(id string) M {
	for _, e := range ListEnvs() {
		if Str(e, "id") == id {
			return e
		}
	}
	return nil
}

// SaveEnv inserts or updates an environment; secret values go to secrets.json.
// A secret sent with value null keeps its stored value.
func SaveEnv(env M) (M, error) {
	incoming, hasSecrets := env["secrets"]
	items, _ := incoming.([]any)
	sealed := map[string]string{}
	for _, it := range items {
		o, _ := it.(map[string]any)
		if v, ok := o["value"]; ok && v != nil {
			enc, err := seal(fmt.Sprint(v))
			if err != nil {
				return nil, err
			}
			sealed[strings.TrimSpace(Str(o, "name"))] = enc
		}
	}
	unlock := Lock()
	envs := readList(envsPath())
	delete(env, "secrets")
	delete(env, "secretNames")
	if Str(env, "id") == "" {
		env["id"] = NewID("env")
	}
	or(env, "name", "New environment")
	or(env, "variables", []any{})
	or(env, "databases", []any{})
	out := []M{}
	for _, e := range envs {
		if Str(e, "id") != Str(env, "id") {
			out = append(out, e)
		}
	}
	out = append(out, env)
	_ = WriteJSON(envsPath(), out)
	if hasSecrets && incoming != nil {
		sec := readSecrets()
		cur := sec[Str(env, "id")]
		next := map[string]string{}
		for _, it := range items {
			o, _ := it.(map[string]any)
			name := strings.TrimSpace(Str(o, "name"))
			if name == "" {
				continue
			}
			if v, ok := sealed[name]; ok {
				next[name] = v
			} else {
				next[name] = cur[name]
			}
		}
		sec[Str(env, "id")] = next
		_ = WriteJSON(secretsPath(), sec)
	}
	unlock()
	return GetEnv(Str(env, "id")), nil
}

// DeleteEnv removes an environment and its secrets.
func DeleteEnv(id string) {
	defer Lock()()
	out := []M{}
	for _, e := range readList(envsPath()) {
		if Str(e, "id") != id {
			out = append(out, e)
		}
	}
	_ = WriteJSON(envsPath(), out)
	sec := readSecrets()
	delete(sec, id)
	_ = WriteJSON(secretsPath(), sec)
}

// EnvSecrets returns the secret values of one environment (runner use only). Values encrypted by another
// Windows user or computer are left out, so using them fails as "not defined" instead of sending garbage.
func EnvSecrets(id string) map[string]string {
	out := map[string]string{}
	for k, v := range readSecrets()[id] {
		if plain, ok := unseal(v); ok {
			out[k] = plain
		}
	}
	return out
}

// ---------- API library ----------

func libPath() string { return filepath.Join(Data, "library.json") }

// ListLibrary returns saved API endpoints.
func ListLibrary() []M { return readList(libPath()) }

// SaveLibrary replaces the whole library.
func SaveLibrary(items []M) {
	defer Lock()()
	_ = WriteJSON(libPath(), items)
}

// UpdateLibrary changes the library under the lock.
func UpdateLibrary(f func([]M) []M) []M {
	defer Lock()()
	out := f(readList(libPath()))
	_ = WriteJSON(libPath(), out)
	return out
}

// UpsertLibrary merges entries keyed by method+host+path and reports added/updated counts.
func UpsertLibrary(entries []M) M {
	defer Lock()()
	lib := readList(libPath())
	key := func(e M) string { return Str(e, "method") + " " + Str(e, "host") + " " + Str(e, "path") }
	idx := map[string]M{}
	for _, e := range lib {
		idx[key(e)] = e
	}
	added, updated := 0, 0
	for _, e := range entries {
		if cur, ok := idx[key(e)]; ok {
			keep := M{}
			for _, k := range []string{"id", "name", "group", "createdAt"} {
				if v, ok := cur[k]; ok {
					keep[k] = v
				}
			}
			for k, v := range e {
				cur[k] = v
			}
			for k, v := range keep {
				cur[k] = v
			}
			cur["updatedAt"] = Now()
			updated++
		} else {
			e["id"] = NewID("api")
			e["createdAt"] = Now()
			lib = append(lib, e)
			idx[key(e)] = e
			added++
		}
	}
	_ = WriteJSON(libPath(), lib)
	return M{"added": added, "updated": updated, "total": len(lib)}
}

// ---------- settings ----------

var defaultSettings = M{"aiModel": "claude-opus-5-5", "aiEffort": "medium", "language": "zh-TW"}

func settingsPath() string { return filepath.Join(Data, "settings.json") }

// GetSettings returns app settings; the AI key is only reported as set/unset unless asked for.
func GetSettings(withSecret bool) M {
	s := M{}
	for k, v := range defaultSettings {
		s[k] = v
	}
	var saved M
	ReadJSON(settingsPath(), &saved)
	for k, v := range saved {
		s[k] = v
	}
	key, _ := unseal(Str(s, "aiApiKey"))
	delete(s, "aiApiKey")
	if withSecret {
		s["aiApiKey"] = key
	} else {
		s["aiApiKeySet"] = key != ""
	}
	return s
}

// SaveSettings merges a patch; an empty aiApiKey keeps the stored key unless clearAiKey is set.
func SaveSettings(patch M) (M, error) {
	key, err := seal(Str(patch, "aiApiKey"))
	if err != nil {
		return nil, err
	}
	unlock := Lock()
	s := M{}
	ReadJSON(settingsPath(), &s)
	clear := Truthy(patch, "clearAiKey")
	for k, v := range patch {
		if k == "clearAiKey" || k == "aiApiKey" || k == "aiApiKeySet" {
			continue
		}
		s[k] = v
	}
	if clear {
		delete(s, "aiApiKey")
	} else if key != "" {
		s["aiApiKey"] = key
	}
	err = WriteJSON(settingsPath(), s)
	unlock()
	return GetSettings(false), err
}

// ---------- runs ----------

// RunDir is the folder of one run.
func RunDir(id string) string { return filepath.Join(Runs, filepath.Base(id)) }

// SaveRun writes run.json.
func SaveRun(run M) error { return WriteJSON(filepath.Join(RunDir(Str(run, "id")), "run.json"), run) }

// GetRun returns run.json of a run (a run whose process is gone is reported as interrupted).
func GetRun(id string) M {
	r := readM(filepath.Join(RunDir(id), "run.json"))
	if r != nil {
		markInterrupted(r)
	}
	return r
}

func markInterrupted(r M) {
	if Str(r, "status") != "running" {
		return
	}
	if pid := int(Num(r, "pid", 0)); pid > 0 && !ProcessAlive(pid) {
		r["status"] = "error"
		r["error"] = "ClearTestFlow was closed while this run was in progress."
	}
}

// ProcessAlive reports whether a process id still runs.
func ProcessAlive(pid int) bool {
	if pid == os.Getpid() {
		return true
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}

// ListRuns returns run summaries, newest first.
func ListRuns(flowID string, limit int) []M {
	out := []M{}
	dirs, _ := os.ReadDir(Runs)
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name() > dirs[j].Name() })
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		r := readM(filepath.Join(Runs, d.Name(), "run.json"))
		if r == nil || (flowID != "" && Str(r, "flowId") != flowID) {
			continue
		}
		markInterrupted(r)
		s := M{}
		for _, k := range []string{"id", "flowId", "flowName", "envName", "status", "startedAt", "endedAt", "durationMs", "summary", "trigger"} {
			s[k] = r[k]
		}
		out = append(out, s)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// DeleteRun removes a run folder.
func DeleteRun(id string) {
	p := RunDir(id)
	if filepath.Dir(p) == Runs {
		os.RemoveAll(p)
	}
}
