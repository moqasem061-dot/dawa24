package secretbox

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
)

// Environment variable names. They live here, not in config, so the one
// function that clears them sits next to the one that reads them.
const (
	EnvKeys     = "SECRETS_ENCRYPTION_KEYS"
	EnvKeysFile = "SECRETS_ENCRYPTION_KEYS_FILE"
	EnvActiveID = "SECRETS_ACTIVE_KEY_ID"
)

// ReadMaterial returns the raw "id:base64,..." key list from either the plain
// value or a file, never both. A file is the production form (a docker secret);
// when it is set the plain value must be empty so the keys never sit in .env or
// its backups. warn, when non-nil, is told about a key file that other users on
// the host can read. The returned text is secret: never log it.
func ReadMaterial(plain, file string, warn func(msg string)) (string, error) {
	plain, file = strings.TrimSpace(plain), strings.TrimSpace(file)
	switch {
	case plain != "" && file != "":
		return "", fmt.Errorf("%s and %s are mutually exclusive: set only one", EnvKeys, EnvKeysFile)
	case file != "":
		info, err := os.Stat(file)
		if err != nil {
			return "", fmt.Errorf("%s: cannot read key file: %w", EnvKeysFile, unwrapPath(err))
		}
		if info.IsDir() {
			return "", fmt.Errorf("%s: key file is a directory", EnvKeysFile)
		}
		if warn != nil && runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			warn("secrets key file is readable by group or others; use mode 0400")
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("%s: cannot read key file: %w", EnvKeysFile, unwrapPath(err))
		}
		text := strings.TrimSpace(string(raw))
		// A file may list one key per line; normalise to the env form.
		text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }), ",")
		return text, nil
	default:
		return plain, nil
	}
}

// unwrapPath drops the path from an *os.PathError so the message names the
// variable, not a location on disk.
func unwrapPath(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// FromMaterial builds a Box from the output of ReadMaterial.
func FromMaterial(material, activeID string) (*Box, error) {
	keys, err := ParseKeys(material)
	if err != nil {
		return nil, err
	}
	defer func() {
		for _, k := range keys {
			Zero(k)
		}
	}()
	return New(keys, strings.TrimSpace(activeID))
}

// ClearEnv removes the key variables from this process's environment once the
// ring is built, so child processes and crash dumps of the environment do not
// carry them.
func ClearEnv() {
	_ = os.Unsetenv(EnvKeys)
}
