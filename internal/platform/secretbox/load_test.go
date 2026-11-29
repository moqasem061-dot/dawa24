package secretbox

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func material(ids ...string) string {
	parts := make([]string, 0, len(ids))
	for i, id := range ids {
		parts = append(parts, id+":"+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{byte(i + 1)}, 32)))
	}
	return strings.Join(parts, ",")
}

func TestReadMaterialMutuallyExclusive(t *testing.T) {
	f := filepath.Join(t.TempDir(), "keys")
	_ = os.WriteFile(f, []byte(material("v1")), 0o400)
	if _, err := ReadMaterial(material("v1"), f, nil); err == nil {
		t.Fatal("expected an error when both the plain value and the file are set")
	}
}

func TestReadMaterialFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "keys")
	m := material("v1", "v2")
	// One key per line is accepted, with a trailing newline.
	_ = os.WriteFile(f, []byte(strings.ReplaceAll(m, ",", "\n")+"\n"), 0o400)
	got, err := ReadMaterial("", f, nil)
	if err != nil || got != m {
		t.Fatalf("got %q, %v", got, err)
	}
	box, err := FromMaterial(got, "v2")
	if err != nil || box.ActiveKeyID() != "v2" {
		t.Fatalf("FromMaterial: %v", err)
	}
}

func TestReadMaterialUnreadableFileDoesNotLeakPath(t *testing.T) {
	_, err := ReadMaterial("", filepath.Join(t.TempDir(), "missing-secret-file"), nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "missing-secret-file") {
		t.Errorf("error leaks the path: %v", err)
	}
}

func TestReadMaterialPlain(t *testing.T) {
	m := material("v1")
	if got, err := ReadMaterial(" "+m+" ", "", nil); err != nil || got != m {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestFromMaterialActiveMustExist(t *testing.T) {
	if _, err := FromMaterial(material("v1"), "v2"); err == nil {
		t.Fatal("expected an error for a missing active key")
	}
}

func TestClearEnv(t *testing.T) {
	t.Setenv(EnvKeys, material("v1"))
	ClearEnv()
	if os.Getenv(EnvKeys) != "" {
		t.Fatal("env var not cleared")
	}
}
