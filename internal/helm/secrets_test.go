package helm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadValues(t *testing.T) {
	dir := t.TempDir()
	file := func(name, body string, mode os.FileMode) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	plain := file("plain.yaml", "sops: {enabled: true}\npassword: open", 0o600)
	secret := file("secret.yaml", "password: ENC[AES256_GCM,data:x]\nsops:\n  mac: ENC[y]\n", 0o600)
	t.Setenv("PATH", dir)

	if got, err := readValues(plain); err != nil || got["password"] != "open" {
		t.Errorf("plain: %v, %v", got, err)
	}
	if _, err := readValues(secret); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("without sops: %v", err)
	}
	file("sops", "#!/bin/sh\necho 'password: opened'\n", 0o700)
	if got, err := readValues(secret); err != nil || got["password"] != "opened" {
		t.Errorf("encrypted: %v, %v", got, err)
	}
	ReadOnly = true
	_, err := readValues(secret)
	ReadOnly = false
	if err == nil {
		t.Error("an AI agent got decrypted values")
	}
	file("sops", "#!/bin/sh\necho 'no key found' >&2\nexit 128\n", 0o700)
	if _, err := readValues(secret); err == nil || !strings.Contains(err.Error(), "no key found") {
		t.Errorf("without a key: %v", err)
	}
}
