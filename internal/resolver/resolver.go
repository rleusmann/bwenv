// Package resolver maps config entries to provider refs and builds the EnvMap.
package resolver

import (
	"context"
	"fmt"

	"github.com/rleusmann/bwenv/internal/config"
	"github.com/rleusmann/bwenv/internal/provider"
)

// EnvMap is the result of the resolution: env name → plaintext value.
type EnvMap map[string]string

// FolderFetcher can be implemented by providers that support bulk
// resolution by folder.
type FolderFetcher interface {
	FetchFolder(ctx context.Context, folder string) (map[string]provider.Secret, error)
}

// Resolve resolves all entries against p. Later entries override earlier
// ones (so explicit entries can override bulk results). On error, the
// (partial) EnvMap resolved so far is returned as well, so callers can
// redact known values from error messages.
func Resolve(ctx context.Context, p provider.Provider, entries []config.SecretEntry) (EnvMap, error) {
	env := EnvMap{}
	for i, e := range entries {
		if e.From != nil {
			ff, ok := p.(FolderFetcher)
			if !ok {
				return env, fmt.Errorf("entry %d: provider does not support from/folder resolution", i)
			}
			secrets, err := ff.FetchFolder(ctx, e.From.Folder)
			if err != nil {
				return env, fmt.Errorf("folder %q: %w", e.From.Folder, err)
			}
			for name, s := range secrets {
				env[name] = s.Value
			}
			continue
		}

		secrets, err := p.Fetch(ctx, []provider.SecretRef{{
			Env:    e.Env,
			Item:   e.Item,
			ItemID: e.ItemID,
			Field:  e.Field,
		}})
		if err != nil {
			return env, fmt.Errorf("%s: %w", e.Env, err)
		}
		env[e.Env] = secrets[e.Env].Value
	}
	return env, nil
}
