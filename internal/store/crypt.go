package store

import (
	"encoding/base64"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const sealedPrefix = "dpapi:"

// seal encrypts a value with Windows DPAPI, so only this Windows user on this computer can read it.
func seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	b := []byte(plain)
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return "", fmt.Errorf("Windows could not encrypt the value: %w", err)
	}
	return sealedPrefix + base64.StdEncoding.EncodeToString(takeBlob(out)), nil
}

// unseal reads a stored value. Values saved by older versions are plain text and are returned as they are;
// false means the value was encrypted by another Windows user or computer.
func unseal(stored string) (string, bool) {
	enc, sealed := strings.CutPrefix(stored, sealedPrefix)
	if !sealed {
		return stored, true
	}
	b, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(b) == 0 {
		return "", false
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	if windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out) != nil {
		return "", false
	}
	return string(takeBlob(out)), true
}

func takeBlob(d windows.DataBlob) []byte {
	if d.Data == nil {
		return nil
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(d.Data)))
	return append([]byte(nil), unsafe.Slice(d.Data, d.Size)...)
}

// SealStored encrypts secrets and the AI key that an older version saved as plain text.
func SealStored() error {
	defer Lock()()
	sec, changed := readSecrets(), false
	for _, values := range sec {
		for k, v := range values {
			if v == "" || strings.HasPrefix(v, sealedPrefix) {
				continue
			}
			s, err := seal(v)
			if err != nil {
				return err
			}
			values[k], changed = s, true
		}
	}
	if changed {
		if err := WriteJSON(secretsPath(), sec); err != nil {
			return err
		}
	}
	var s M
	if ReadJSON(settingsPath(), &s) {
		if key := Str(s, "aiApiKey"); key != "" && !strings.HasPrefix(key, sealedPrefix) {
			enc, err := seal(key)
			if err != nil {
				return err
			}
			s["aiApiKey"] = enc
			return WriteJSON(settingsPath(), s)
		}
	}
	return nil
}
