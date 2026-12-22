package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) {
	t.Helper()
	if err := Init(filepath.Join(t.TempDir(), "data")); err != nil {
		t.Fatal(err)
	}
}

func fileText(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(Data, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSecretsAreEncryptedOnDisk(t *testing.T) {
	setup(t)
	env, err := SaveEnv(M{"name": "local", "secrets": []any{M{"name": "password", "value": "s3cret-Value"}}})
	if err != nil {
		t.Fatal(err)
	}
	if text := fileText(t, "secrets.json"); strings.Contains(text, "s3cret-Value") || !strings.Contains(text, sealedPrefix) {
		t.Fatalf("secret is readable on disk: %s", text)
	}
	if got := EnvSecrets(Str(env, "id"))["password"]; got != "s3cret-Value" {
		t.Fatalf("got %q", got)
	}
}

func TestSavingAnEnvironmentKeepsSecretsNotSentAgain(t *testing.T) {
	setup(t)
	env, _ := SaveEnv(M{"name": "local", "secrets": []any{M{"name": "password", "value": "one"}}})
	id := Str(env, "id")
	if _, err := SaveEnv(M{"id": id, "name": "renamed", "secrets": []any{M{"name": "password"}, M{"name": "key", "value": "two"}}}); err != nil {
		t.Fatal(err)
	}
	if got := EnvSecrets(id); got["password"] != "one" || got["key"] != "two" {
		t.Fatalf("got %v", got)
	}
}

func TestSealStoredEncryptsOldPlainText(t *testing.T) {
	setup(t)
	_ = WriteJSON(secretsPath(), M{"env_1": M{"password": "old-plain"}})
	_ = WriteJSON(settingsPath(), M{"aiApiKey": "key-plain", "language": "en"})
	if err := SealStored(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fileText(t, "secrets.json"), "old-plain") || strings.Contains(fileText(t, "settings.json"), "key-plain") {
		t.Fatal("plain text is still on disk")
	}
	if EnvSecrets("env_1")["password"] != "old-plain" || Str(GetSettings(true), "aiApiKey") != "key-plain" {
		t.Fatal("values changed while encrypting")
	}
	if Str(GetSettings(true), "language") != "en" {
		t.Fatal("other settings were lost")
	}
}

func TestUnreadableSecretIsLeftOut(t *testing.T) {
	setup(t)
	_ = WriteJSON(secretsPath(), M{"env_1": M{"password": sealedPrefix + "bm90IGZyb20gdGhpcyBwYw=="}})
	if v, has := EnvSecrets("env_1")["password"]; has {
		t.Fatalf("got %q", v)
	}
}

func TestOlderFlowVersionIsRefused(t *testing.T) {
	setup(t)
	first, err := SaveFlow(M{"name": "a", "nodes": []any{}, "edges": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	stale := Clone(first)
	if _, err := SaveFlow(first); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveFlow(stale); !errors.Is(err, ErrConflict) {
		t.Fatalf("got %v, want ErrConflict", err)
	}
}

func TestPathsAfterMovingTheDataFolder(t *testing.T) {
	setup(t)
	if err := os.WriteFile(filepath.Join(Data, "demo.db"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(t.TempDir(), "gone", "data", "demo.db")
	if got, moved := MovedDataPath(old); !moved || got != "demo.db" {
		t.Fatalf("got %q %v", got, moved)
	}
	if got := DataPath("demo.db"); got != filepath.Join(Data, "demo.db") {
		t.Fatalf("got %q", got)
	}
	other := filepath.Join(t.TempDir(), "gone", "data", "mine.db")
	if got, moved := MovedDataPath(other); moved || got != other {
		t.Fatalf("a file that does not exist here must stay unchanged, got %q", got)
	}
}
