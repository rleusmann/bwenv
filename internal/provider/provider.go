// Package provider defines the Provider interface and the
// Bitwarden implementation via `bw serve`.
package provider

import "context"

// SecretRef references a single secret in the vault.
// Either ItemID or Item (name) must be set.
type SecretRef struct {
	Env    string // target environment variable
	ItemID string // vault item ID (takes precedence over Item)
	Item   string // vault item name
	Field  string // uri | username | password | <custom-field-name>
}

// Secret is a resolved secret value.
type Secret struct {
	Value string
}

// Provider resolves SecretRefs against a backend.
type Provider interface {
	Fetch(ctx context.Context, refs []SecretRef) (map[string]Secret, error)
	HealthCheck(ctx context.Context) error
}

// VaultStatus is the lock state of the vault.
type VaultStatus string

const (
	StatusLocked          VaultStatus = "locked"
	StatusUnlocked        VaultStatus = "unlocked"
	StatusUnauthenticated VaultStatus = "unauthenticated"
)
