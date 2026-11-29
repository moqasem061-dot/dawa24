package config

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testKey(b byte, n int) string {
	k := make([]byte, n)
	for i := range k {
		k[i] = b
	}
	return base64.StdEncoding.EncodeToString(k)
}

func stryveEnv(t *testing.T) {
	t.Helper()
	setMinimalProdEnv(t)
	for _, k := range []string{
		"STRYVE_ENABLED", "STRYVE_BASE_URL", "STRYVE_PAY_HOSTS", "STRYVE_GLOBAL_RPM",
		"SECRETS_ENCRYPTION_KEYS", "SECRETS_ENCRYPTION_KEYS_FILE", "SECRETS_ACTIVE_KEY_ID",
	} {
		t.Setenv(k, "")
	}
}

func TestStryveDisabledNeedsNothing(t *testing.T) {
	stryveEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Stryve.Enabled {
		t.Error("Stryve must default to off")
	}
}

func TestStryveConfig(t *testing.T) {
	good := "v1:" + testKey(1, 32)
	base := "https://api.stryve.example"
	for _, tc := range []struct {
		name    string
		env     string
		set     map[string]string
		wantErr string // substring; empty = success
	}{
		{"valid", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": base,
			"SECRETS_ENCRYPTION_KEYS": good, "SECRETS_ACTIVE_KEY_ID": "v1"}, ""},
		{"missing key", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": base,
			"SECRETS_ACTIVE_KEY_ID": "v1"}, "SECRETS_ENCRYPTION_KEYS"},
		{"short key", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": base,
			"SECRETS_ENCRYPTION_KEYS": "v1:" + testKey(1, 16), "SECRETS_ACTIVE_KEY_ID": "v1"}, "32 bytes"},
		{"duplicate key id", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": base,
			"SECRETS_ENCRYPTION_KEYS": good + ",v1:" + testKey(2, 32), "SECRETS_ACTIVE_KEY_ID": "v1"}, "twice"},
		{"active key not in ring", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": base,
			"SECRETS_ENCRYPTION_KEYS": good, "SECRETS_ACTIVE_KEY_ID": "v2"}, "SECRETS_ACTIVE_KEY_ID"},
		{"no active key id", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": base,
			"SECRETS_ENCRYPTION_KEYS": good}, "SECRETS_ACTIVE_KEY_ID"},
		{"http base url in prod", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": "http://api.stryve.example",
			"SECRETS_ENCRYPTION_KEYS": good, "SECRETS_ACTIVE_KEY_ID": "v1"}, "https"},
		{"http base url in dev", "dev", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": "http://127.0.0.1:9999",
			"SECRETS_ENCRYPTION_KEYS": good, "SECRETS_ACTIVE_KEY_ID": "v1"}, ""},
		{"missing base url", "prod", map[string]string{
			"STRYVE_ENABLED":          "true",
			"SECRETS_ENCRYPTION_KEYS": good, "SECRETS_ACTIVE_KEY_ID": "v1"}, "STRYVE_BASE_URL"},
		{"base url with userinfo", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": "https://u:p@api.stryve.example",
			"SECRETS_ENCRYPTION_KEYS": good, "SECRETS_ACTIVE_KEY_ID": "v1"}, "STRYVE_BASE_URL"},
		{"pay host with scheme", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": base,
			"STRYVE_PAY_HOSTS":        "https://pay.stryve.example",
			"SECRETS_ENCRYPTION_KEYS": good, "SECRETS_ACTIVE_KEY_ID": "v1"}, "STRYVE_PAY_HOSTS"},
		{"bad rpm", "prod", map[string]string{
			"STRYVE_ENABLED": "true", "STRYVE_BASE_URL": base, "STRYVE_GLOBAL_RPM": "0",
			"SECRETS_ENCRYPTION_KEYS": good, "SECRETS_ACTIVE_KEY_ID": "v1"}, "STRYVE_GLOBAL_RPM"},
		{"keys set while disabled are still validated", "prod", map[string]string{
			"SECRETS_ENCRYPTION_KEYS": "v1:" + testKey(1, 16), "SECRETS_ACTIVE_KEY_ID": "v1"}, "32 bytes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stryveEnv(t)
			t.Setenv("APP_ENV", tc.env)
			for k, v := range tc.set {
				t.Setenv(k, v)
			}
			cfg, err := Load()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Load: %v", err)
				}
				if !cfg.Stryve.Enabled || cfg.Stryve.GlobalRPM != 60 {
					t.Errorf("Stryve = %+v", cfg.Stryve)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected an error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error %q does not contain %q", err, tc.wantErr)
			}
			// The error text must never echo key material.
			for _, secret := range []string{testKey(1, 32), testKey(1, 16), testKey(2, 32)} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error leaks key material: %v", err)
				}
			}
		})
	}
}

func TestStryvePayHostsDefaultToBaseHost(t *testing.T) {
	stryveEnv(t)
	t.Setenv("STRYVE_ENABLED", "true")
	t.Setenv("STRYVE_BASE_URL", "https://API.Stryve.example")
	t.Setenv("SECRETS_ENCRYPTION_KEYS", "v1:"+testKey(1, 32))
	t.Setenv("SECRETS_ACTIVE_KEY_ID", "v1")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Stryve.PayHosts; len(got) != 1 || got[0] != "api.stryve.example" {
		t.Errorf("PayHosts = %v, want [api.stryve.example]", got)
	}
	t.Setenv("STRYVE_PAY_HOSTS", "pay.stryve.example, Checkout.Stryve.example")
	cfg, err = Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"api.stryve.example": true, "pay.stryve.example": true, "checkout.stryve.example": true}
	if len(cfg.Stryve.PayHosts) != 3 {
		t.Fatalf("PayHosts = %v", cfg.Stryve.PayHosts)
	}
	for _, h := range cfg.Stryve.PayHosts {
		if !want[h] {
			t.Errorf("unexpected host %q", h)
		}
	}
}

func TestSecretsKeysFile(t *testing.T) {
	good := "v1:" + testKey(1, 32)
	dir := t.TempDir()
	file := filepath.Join(dir, "keys")
	if err := os.WriteFile(file, []byte(good+"\n"), 0o400); err != nil {
		t.Fatal(err)
	}

	t.Run("file is used", func(t *testing.T) {
		stryveEnv(t)
		t.Setenv("STRYVE_ENABLED", "true")
		t.Setenv("STRYVE_BASE_URL", "https://api.stryve.example")
		t.Setenv("SECRETS_ENCRYPTION_KEYS_FILE", file)
		t.Setenv("SECRETS_ACTIVE_KEY_ID", "v1")
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Secrets.Keys() != good {
			t.Error("key material was not read from the file")
		}
	})
	t.Run("file and plain both set", func(t *testing.T) {
		stryveEnv(t)
		t.Setenv("STRYVE_ENABLED", "true")
		t.Setenv("STRYVE_BASE_URL", "https://api.stryve.example")
		t.Setenv("SECRETS_ENCRYPTION_KEYS_FILE", file)
		t.Setenv("SECRETS_ENCRYPTION_KEYS", good)
		t.Setenv("SECRETS_ACTIVE_KEY_ID", "v1")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "mutually exclusive") {
			t.Fatalf("err = %v, want mutually exclusive", err)
		}
	})
	t.Run("file unreadable", func(t *testing.T) {
		stryveEnv(t)
		t.Setenv("STRYVE_ENABLED", "true")
		t.Setenv("STRYVE_BASE_URL", "https://api.stryve.example")
		t.Setenv("SECRETS_ENCRYPTION_KEYS_FILE", filepath.Join(dir, "absent"))
		t.Setenv("SECRETS_ACTIVE_KEY_ID", "v1")
		_, err := Load()
		if err == nil {
			t.Fatal("expected Load to fail")
		}
		if strings.Contains(err.Error(), "absent") {
			t.Errorf("error leaks the file path: %v", err)
		}
	})
}

func TestSecretsConfigIsRedactedWhenPrinted(t *testing.T) {
	s := Secrets{keys: "v1:" + testKey(1, 32), ActiveKeyID: "v1"}
	for _, out := range []string{
		s.String(), fmt.Sprint(s), fmt.Sprint(&s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s),
	} {
		if strings.Contains(out, testKey(1, 32)) {
			t.Errorf("key material printed: %s", out)
		}
	}
}
