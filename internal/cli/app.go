package cli

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/rleusmann/bwenv/internal/config"
	"github.com/rleusmann/bwenv/internal/format"
	"github.com/rleusmann/bwenv/internal/provider"
	"github.com/rleusmann/bwenv/internal/resolver"
)

// exitCodeError carries a child process's exit code through cobra.
type exitCodeError int

func (e exitCodeError) Error() string { return fmt.Sprintf("exit code %d", int(e)) }

// openProvider opens the secret backend: starts bw serve, checks the
// vault status, and unlocks interactively if needed. Replaceable in tests.
var openProvider = func(ctx context.Context, cfg *config.Config, allowPrompt bool) (provider.Provider, func(), error) {
	s, err := provider.StartServe(ctx, provider.ServeOptions{})
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = s.Close() }
	c := s.Client()

	st, err := c.Status(ctx)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	switch st {
	case provider.StatusUnlocked:
	case provider.StatusLocked:
		if !allowPrompt {
			cleanup()
			return nil, nil, errors.New("vault is locked — run `bwenv unlock`")
		}
		if _, err := unlockInteractive(ctx, c); err != nil {
			cleanup()
			return nil, nil, err
		}
	default:
		cleanup()
		return nil, nil, errors.New("not logged in — run `bw login` first (and `bw config server <url>` if self-hosted)")
	}
	return c, cleanup, nil
}

// unlocker is anything that can be unlocked with the master password
// (agent client or direct bw serve client).
type unlocker interface {
	Unlock(ctx context.Context, password string) error
}

// unlockInteractive unlocks u: it prefers Touch ID if set up; any
// failure there falls back cleanly to the password prompt.
func unlockInteractive(ctx context.Context, u unlocker) (viaTouchID bool, err error) {
	store := newCredStore()
	if store.Available() && store.Enrolled() {
		if pw, err := store.Retrieve("unlock bwenv"); err == nil {
			if err := u.Unlock(ctx, pw); err == nil {
				return true, nil
			}
		}
	}

	pw, err := readPassword("Master password: ")
	if err != nil {
		return false, err
	}
	return false, u.Unlock(ctx, pw)
}

// readPassword reads the master password from the terminal without echo.
var readPassword = func(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("no terminal available for the password prompt")
	}
	fmt.Fprint(os.Stderr, prompt)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// resolveProject loads the nearest bwenv.yaml and resolves its
// secrets entries. Known values are redacted from error messages.
func resolveProject(ctx context.Context, allowPrompt bool) (resolver.EnvMap, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cfgPath, err := config.Find(cwd)
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	return resolveEntries(ctx, cfg, cfg.Secrets, allowPrompt)
}

// resolveGlobal resolves the global: section of the global config.
func resolveGlobal(ctx context.Context, allowPrompt bool) (resolver.EnvMap, error) {
	path, err := config.GlobalPath()
	if err != nil {
		return nil, err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return nil, err
	}
	return resolveEntries(ctx, cfg, cfg.Global, allowPrompt)
}

// resolveEntries opens the backend (agent preferred) and resolves entries.
func resolveEntries(ctx context.Context, cfg *config.Config, entries []config.SecretEntry, allowPrompt bool) (resolver.EnvMap, error) {
	var err error
	// If an agent is running, go through it (plan §3.2) — no bw serve
	// restart per call. Otherwise use the direct path.
	var p provider.Provider
	cleanup := func() {}
	if c, st, ok := tryAgent(ctx); ok {
		if st != "unlocked" {
			if !allowPrompt {
				return nil, errors.New("vault is locked — run `bwenv unlock`")
			}
			if _, err := unlockInteractive(ctx, c); err != nil {
				return nil, err
			}
		}
		p = c
	} else {
		p, cleanup, err = openProvider(ctx, cfg, allowPrompt)
		if err != nil {
			return nil, err
		}
	}
	defer cleanup()

	env, err := resolver.Resolve(ctx, p, entries)
	if err != nil {
		return nil, redactError(env, err)
	}
	return env, nil
}

// redactError replaces already resolved secret values in the error message.
func redactError(env resolver.EnvMap, err error) error {
	values := make([]string, 0, len(env))
	for _, v := range env {
		values = append(values, v)
	}
	return errors.New(format.NewRedactor(values).Redact(err.Error()))
}

// runRoot runs the command tree and maps errors to exit codes.
func runRoot(root *cobra.Command) int {
	err := root.Execute()
	if err == nil {
		return 0
	}
	var ec exitCodeError
	if errors.As(err, &ec) {
		return int(ec)
	}
	_, _ = fmt.Fprintln(root.ErrOrStderr(), "bwenv:", err)
	return 1
}
