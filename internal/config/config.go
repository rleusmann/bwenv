// Package config reads and validates bwenv.yaml.
//
// The file contains only references to vault items — never secret
// values or passwords.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// FileName is the name of the project configuration file.
const FileName = "bwenv.yaml"

// Config is the parsed bwenv.yaml.
type Config struct {
	Version  int           `yaml:"version"`
	Provider Provider      `yaml:"provider"`
	Secrets  []SecretEntry `yaml:"secrets"`
	Global   []SecretEntry `yaml:"global"`
}

// Provider describes the secret backend.
type Provider struct {
	Type   string `yaml:"type"`
	Server string `yaml:"server"`
	Email  string `yaml:"email"`
}

// SecretEntry is an entry under secrets: or global:.
// Either Item/ItemID+Field (single secret) or From+Strategy (bulk).
type SecretEntry struct {
	Env      string `yaml:"env"`
	Item     string `yaml:"item"`
	ItemID   string `yaml:"item_id"`
	Field    string `yaml:"field"`
	From     *From  `yaml:"from"`
	Strategy string `yaml:"strategy"`
}

// From describes a bulk source.
type From struct {
	Folder string `yaml:"folder"`
}

// Load reads, expands (${VAR} in provider.server/email), and validates
// a bwenv.yaml.
func Load(path string) (*Config, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path comes from the caller (CLI/hook), not server input
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}

	if err := cfg.expandEnv(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &cfg, nil
}

// GlobalPath returns the path of the global bwenv config
// (~/.config/bwenv/config.yaml, respects $XDG_CONFIG_HOME).
func GlobalPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "bwenv", "config.yaml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "bwenv", "config.yaml"), nil
}

// Find searches upwards from dir for a bwenv.yaml.
func Find(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		candidate := filepath.Join(dir, FileName)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no %s found (searching upwards from %s)", FileName, dir)
		}
		dir = parent
	}
}

// expandEnv resolves ${VAR} references in provider.server and provider.email.
// Unset variables are an error.
func (c *Config) expandEnv() error {
	var missing []string
	expand := func(s string) string {
		return os.Expand(s, func(name string) string {
			val, ok := os.LookupEnv(name)
			if !ok {
				missing = append(missing, name)
			}
			return val
		})
	}
	c.Provider.Server = expand(c.Provider.Server)
	c.Provider.Email = expand(c.Provider.Email)
	if len(missing) > 0 {
		return fmt.Errorf("environment variable(s) not set: %v", missing)
	}
	return nil
}

func (c *Config) validate() error {
	if c.Version != 1 {
		return fmt.Errorf("unsupported config version %d (expected: 1)", c.Version)
	}
	for i, e := range c.Secrets {
		if err := e.validate(); err != nil {
			return fmt.Errorf("secrets[%d]: %w", i, err)
		}
	}
	for i, e := range c.Global {
		if err := e.validate(); err != nil {
			return fmt.Errorf("global[%d]: %w", i, err)
		}
	}
	return nil
}

func (e *SecretEntry) validate() error {
	isBulk := e.From != nil
	isSingle := e.Item != "" || e.ItemID != ""

	switch {
	case isBulk && isSingle:
		return errors.New("item/item_id and from are mutually exclusive")
	case isBulk:
		if e.From.Folder == "" {
			return errors.New("from.folder is missing")
		}
		if e.Strategy != "field-name-as-env" {
			return fmt.Errorf("unknown strategy %q (supported: field-name-as-env)", e.Strategy)
		}
		if e.Env != "" || e.Field != "" {
			return errors.New("env/field are not allowed in from entries")
		}
	case isSingle:
		if e.Env == "" {
			return errors.New("env is missing")
		}
		if e.Field == "" {
			return errors.New("field is missing")
		}
	default:
		return errors.New("neither item/item_id nor from specified")
	}
	return nil
}
