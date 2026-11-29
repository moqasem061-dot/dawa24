package config

import (
	"log/slog"
	"net/url"
	"slices"
	"strings"

	"github.com/moqasem061-dot/dawa24/internal/platform/secretbox"
)

// Stryve configures the supplier-payment integration (specs/003).
//
// The deployment switch (Enabled) is read once at boot. The runtime switch is
// the platform feature flag "stryve.enabled"; see internal/platform/stryvegate.
type Stryve struct {
	Enabled bool
	// BaseURL is the only host the server ever sends credentials to. It comes
	// from the environment and never from a user: that is the SSRF boundary.
	BaseURL string
	// PayHosts are the lowercase hosts a buyer may be sent to for payment: the
	// base URL host plus any STRYVE_PAY_HOSTS entries.
	PayHosts []string
	// GlobalRPM is the request budget shared by every supplier connection per
	// minute. The default is 60, with 15 reserved for buyer calls.
	GlobalRPM int
}

// Secrets holds the key ring material used to encrypt secrets at rest. The key
// text is private to this package and redacted when the struct is printed or
// logged; read it with Keys.
type Secrets struct {
	keys        string
	ActiveKeyID string
	// Warnings are non-fatal findings from loading (for example a key file that
	// other host users can read). The composition root logs them.
	Warnings []string
}

// Keys returns the raw "id:base64,..." key list. It is secret: pass it to
// secretbox.FromMaterial and nothing else.
func (s Secrets) Keys() string { return s.keys }

// HasKeys reports whether any key material is configured.
func (s Secrets) HasKeys() bool { return s.keys != "" }

// String redacts the key material.
func (s Secrets) String() string {
	return "Secrets{keys: [redacted], activeKeyID: " + s.ActiveKeyID + "}"
}

// GoString redacts the key material for %#v.
func (s Secrets) GoString() string { return s.String() }

// LogValue redacts the key material for slog.
func (s Secrets) LogValue() slog.Value {
	return slog.GroupValue(slog.String("keys", "[redacted]"), slog.String("active_key_id", s.ActiveKeyID))
}

func loadSecrets(stryveEnabled bool, fail func(string, ...any)) Secrets {
	s := Secrets{ActiveKeyID: getStr(secretbox.EnvActiveID, "")}
	material, err := secretbox.ReadMaterial(
		getStr(secretbox.EnvKeys, ""), getStr(secretbox.EnvKeysFile, ""),
		func(msg string) { s.Warnings = append(s.Warnings, msg) },
	)
	if err != nil {
		fail("%v", err)
		return s
	}
	s.keys = material
	if material == "" {
		if stryveEnabled {
			fail("STRYVE_ENABLED=true requires %s or %s", secretbox.EnvKeys, secretbox.EnvKeysFile)
		}
		return s
	}
	keys, err := secretbox.ParseKeys(material)
	if err != nil {
		fail("%v", err)
		return s
	}
	if s.ActiveKeyID == "" {
		fail("%s is required when encryption keys are configured", secretbox.EnvActiveID)
	} else if _, ok := keys[s.ActiveKeyID]; !ok {
		fail("%s %q is not one of the configured key ids", secretbox.EnvActiveID, s.ActiveKeyID)
	}
	for _, k := range keys {
		secretbox.Zero(k)
	}
	return s
}

func loadStryve(env Env, fail func(string, ...any)) Stryve {
	cfg := Stryve{
		Enabled:   getBool("STRYVE_ENABLED", false),
		BaseURL:   strings.TrimRight(getStr("STRYVE_BASE_URL", ""), "/"),
		GlobalRPM: getInt("STRYVE_GLOBAL_RPM", 60),
	}
	if cfg.GlobalRPM < 1 || cfg.GlobalRPM > 600 {
		fail("STRYVE_GLOBAL_RPM must be between 1 and 600")
		cfg.GlobalRPM = 60
	}
	if cfg.Enabled && cfg.BaseURL == "" {
		fail("STRYVE_ENABLED=true requires STRYVE_BASE_URL")
	}
	hosts := map[string]bool{}
	if cfg.BaseURL != "" {
		u, err := url.Parse(cfg.BaseURL)
		switch {
		case err != nil || u.Host == "" || u.Hostname() == "":
			fail("STRYVE_BASE_URL must be an absolute https URL")
		case u.User != nil || u.RawQuery != "" || u.Fragment != "":
			fail("STRYVE_BASE_URL must not contain credentials, a query or a fragment")
		case u.Scheme != "https" && !(u.Scheme == "http" && env.IsDev()):
			fail("STRYVE_BASE_URL must use https outside development")
		default:
			hosts[strings.ToLower(u.Host)] = true
		}
	}
	for _, h := range getCSV("STRYVE_PAY_HOSTS") {
		h = strings.ToLower(h)
		if strings.ContainsAny(h, "/@?#*\\ ") || strings.Contains(h, "://") || h == "" {
			fail("STRYVE_PAY_HOSTS entries must be bare host names, got an invalid entry")
			continue
		}
		hosts[h] = true
	}
	for h := range hosts {
		cfg.PayHosts = append(cfg.PayHosts, h)
	}
	slices.Sort(cfg.PayHosts)
	return cfg
}
