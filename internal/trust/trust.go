// Package trust manages the allowlist of directories that may load
// secrets automatically via the shell hook (direnv style: one file per
// path, named after the path hash).
package trust

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// storeDir returns the allowlist directory (~/.config/bwenv/allow,
// respects $XDG_CONFIG_HOME).
func storeDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "bwenv", "allow"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "bwenv", "allow"), nil
}

// normalize resolves symlinks and makes the path absolute, so that all
// spellings of the same directory yield the same entry.
func normalize(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		// Directory does not exist (yet) — the absolute path is enough.
		return abs, nil //nolint:nilerr // deliberate fallback
	}
	return resolved, nil
}

func entryPath(dir string) (string, string, error) {
	store, err := storeDir()
	if err != nil {
		return "", "", err
	}
	norm, err := normalize(dir)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(norm))
	return filepath.Join(store, hex.EncodeToString(sum[:])), norm, nil
}

// Allow permits auto-load for dir.
func Allow(dir string) error {
	entry, norm, err := entryPath(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(entry), 0o700); err != nil {
		return err
	}
	return os.WriteFile(entry, []byte(norm+"\n"), 0o600)
}

// Deny removes dir from the allowlist (no error if absent).
func Deny(dir string) error {
	entry, _, err := entryPath(dir)
	if err != nil {
		return err
	}
	err = os.Remove(entry)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// IsAllowed reports whether dir is allowed for auto-load.
func IsAllowed(dir string) (bool, error) {
	entry, _, err := entryPath(dir)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(entry)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
