package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rleusmann/bwenv/internal/config"
	"github.com/rleusmann/bwenv/internal/format"
	"github.com/rleusmann/bwenv/internal/trust"
)

// Status variables the hook uses to carry load state between calls.
const (
	hookDirVar    = "BWENV_HOOK_DIR"
	hookVarsVar   = "BWENV_HOOK_VARS"
	hookGlobalVar = "BWENV_HOOK_GLOBAL"
)

// currentTrustedConfigDir returns the directory of the nearest
// bwenv.yaml if the allowlist permits it — otherwise "".
func currentTrustedConfigDir() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	cfgPath, err := config.Find(cwd)
	if err != nil {
		return ""
	}
	dir := filepath.Dir(cfgPath)
	ok, err := trust.IsAllowed(dir)
	if err != nil || !ok {
		if os.Getenv("BWENV_QUIET") == "" {
			fmt.Fprintf(os.Stderr, "bwenv: %s is not allowed — run `bwenv allow` to allow it\n", dir)
		}
		return ""
	}
	return dir
}

// hookOutput computes the eval-able script for the precmd hook:
// global: secrets once per shell (as soon as an unlocked agent exists),
// project secrets when entering/leaving allowed directories.
// Fresh loads go exclusively through the agent — the hook never starts
// bw serve itself (too slow for every prompt). Errors never cause a
// failing exit (failsafe), at most less output.
func hookOutput(ctx context.Context) string {
	prevDir := os.Getenv(hookDirVar)
	prevVars := strings.Fields(os.Getenv(hookVarsVar))
	globalDone := os.Getenv(hookGlobalVar) != ""

	newDir := currentTrustedConfigDir()
	if newDir == prevDir && globalDone {
		return "" // Nothing to do — no socket access, no vault access.
	}

	agentReady := false
	if _, st, ok := tryAgent(ctx); ok && st == "unlocked" {
		agentReady = true
	}

	var b strings.Builder

	// Global secrets once per shell; while there is no unlocked agent, the
	// flag stays unset and the next prompt tries again.
	if !globalDone && agentReady {
		if env, err := resolveGlobal(ctx, false); err == nil {
			if exports, err := format.ShellExports(env); err == nil {
				b.WriteString(exports)
				b.WriteString(exportStatement(hookGlobalVar, "1"))
			}
		}
	}

	// Project part (direnv-style load/unload).
	if newDir != prevDir {
		if prevDir != "" {
			names := append(append([]string{}, prevVars...), hookDirVar, hookVarsVar)
			b.WriteString("unset " + strings.Join(names, " ") + "\n")
		}
		if newDir != "" && agentReady {
			if env, err := resolveProject(ctx, false); err == nil {
				if exports, err := format.ShellExports(env); err == nil {
					names := make([]string, 0, len(env))
					for name := range env {
						names = append(names, name)
					}
					sort.Strings(names)
					b.WriteString(exports)
					b.WriteString(exportStatement(hookDirVar, newDir))
					b.WriteString(exportStatement(hookVarsVar, strings.Join(names, " ")))
				}
			}
		}
	}
	return b.String()
}

// exportStatement renders a single export statement.
func exportStatement(name, value string) string {
	out, err := format.ShellExports(map[string]string{name: value})
	if err != nil {
		return ""
	}
	return out
}

// zshHookSnippet is the output of `bwenv hook zsh` (for .zshrc).
// precmd instead of chpwd: this way global: and project secrets also
// reach already open shells at the next prompt, once `bwenv unlock`
// has run.
const zshHookSnippet = `# bwenv hook for zsh — in .zshrc: eval "$(bwenv hook zsh)"
_bwenv_hook() {
  eval "$(command bwenv export --hook --timeout=1s)"
}
typeset -ag precmd_functions
if (( ! ${precmd_functions[(I)_bwenv_hook]} )); then
  precmd_functions+=(_bwenv_hook)
fi
_bwenv_hook
`
