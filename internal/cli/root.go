// Package cli wires up the bwenv command tree.
package cli

import (
	"os"
	"syscall"

	"github.com/spf13/cobra"
)

// Version is set at build time via -ldflags.
var Version = "dev"

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "bwenv",
		Short: "Inject secrets from Vaultwarden/Bitwarden as environment variables",
		Long: `bwenv loads secrets from a (self-hosted) Vaultwarden or Bitwarden vault
and injects them as environment variables into subprocesses or the shell —
without secrets ending up in shell history, process lists, or plaintext files.`,
		Version:       Version,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			// Hardening (plan §7): no core dumps before secrets can
			// enter process memory.
			_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: 0, Max: 0})
		},
	}

	// Without an explicit SetOut, cobra's cmd.Print writes to STDERR —
	// eval "$(bwenv …)" would be empty and output would bypass pipes.
	root.SetOut(os.Stdout)

	root.AddCommand(
		newInitCmd(),
		newRunCmd(),
		newExportCmd(),
		newShowCmd(),
		newUnlockCmd(),
		newLockCmd(),
		newSyncCmd(),
		newAgentCmd(),
		newHookCmd(),
		newAllowCmd(),
		newDenyCmd(),
		newConfigCmd(),
	)
	return root
}

// Execute runs the command tree and returns the process exit code.
func Execute() int {
	return runRoot(newRootCmd())
}
