package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/rleusmann/bwenv/internal/config"
	"github.com/rleusmann/bwenv/internal/format"
	"github.com/rleusmann/bwenv/internal/resolver"
	"github.com/rleusmann/bwenv/internal/runner"
	"github.com/rleusmann/bwenv/internal/trust"
)

func newRunCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "run -- <cmd> [args...]",
		Short: "Inject secrets and run a command",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := resolveProject(cmd.Context(), true)
			if err != nil {
				return err
			}
			code, err := runner.Run(cmd.Context(), args, runner.Options{
				Env:    env,
				Stdin:  cmd.InOrStdin(),
				Stdout: cmd.OutOrStdout(),
				Stderr: cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}
			if code != 0 {
				return exitCodeError(code)
			}
			return nil
		},
	}
}

func newExportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "export",
		Aliases: []string{"sh"},
		Short:   "Print shell export statements (for eval \"$(bwenv sh)\")",
		RunE: func(cmd *cobra.Command, args []string) error {
			silent, _ := cmd.Flags().GetBool("silent")
			hook, _ := cmd.Flags().GetBool("hook")
			global, _ := cmd.Flags().GetBool("global")
			timeout, _ := cmd.Flags().GetDuration("timeout")
			formatName, _ := cmd.Flags().GetString("format")
			if formatName != "sh" && formatName != "zsh" {
				return fmt.Errorf("unknown format %q (supported: sh, zsh)", formatName)
			}

			ctx := cmd.Context()
			if timeout > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, timeout)
				defer cancel()
			}

			// Hook mode: load/unload diff, failsafe always on.
			if hook {
				cmd.Print(hookOutput(ctx))
				return nil
			}

			// Failsafe (plan §3.4): in silent mode *any* error yields empty
			// output and exit 0 — the shell must never be blocked.
			fail := func(err error) error {
				if silent {
					return nil
				}
				return err
			}

			var env resolver.EnvMap
			var err error
			if global {
				env, err = resolveGlobal(ctx, !silent)
			} else {
				// Trust applies to the auto-load path: export only loads
				// allowed directories (direnv style).
				cwd, cwdErr := os.Getwd()
				if cwdErr != nil {
					return fail(cwdErr)
				}
				if cfgPath, findErr := config.Find(cwd); findErr == nil {
					dir := filepath.Dir(cfgPath)
					if ok, _ := trust.IsAllowed(dir); !ok {
						return fail(fmt.Errorf("%s is not allowed — run `bwenv allow` to allow it", dir))
					}
				}
				env, err = resolveProject(ctx, !silent)
			}
			if err != nil {
				return fail(err)
			}
			out, err := format.ShellExports(env)
			if err != nil {
				return fail(err)
			}
			cmd.Print(out)
			return nil
		},
	}
	cmd.Flags().String("format", "sh", "output format: sh|zsh")
	cmd.Flags().Bool("silent", false, "stay silent on errors (exit 0)")
	cmd.Flags().Bool("hook", false, "hook mode: load/unload diff for the shell integration")
	cmd.Flags().Bool("global", false, "load the global: section of the global config")
	cmd.Flags().Duration("timeout", 0, "hard timeout, e.g. 300ms")
	return cmd
}

func newShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "Show loaded variable names (values masked)",
		RunE: func(cmd *cobra.Command, args []string) error {
			env, err := resolveProject(cmd.Context(), true)
			if err != nil {
				return err
			}
			cmd.Print(format.Masked(env))
			return nil
		},
	}
}

func newUnlockCmd() *cobra.Command {
	return newUnlockCmdImpl()
}

func newLockCmd() *cobra.Command {
	return newLockCmdImpl()
}

func newAgentCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Manage the agent lifecycle",
	}
	cmd.AddCommand(newAgentRunCmd(), newAgentStatusCmd(), newAgentStopCmd())
	return cmd
}

func newHookCmd() *cobra.Command {
	return &cobra.Command{
		Use:       "hook <shell>",
		Short:     "Print the shell integration snippet (e.g. for .zshrc)",
		Args:      cobra.ExactArgs(1),
		ValidArgs: []string{"zsh"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] != "zsh" {
				return fmt.Errorf("shell %q is not supported (currently: zsh)", args[0])
			}
			cmd.Print(zshHookSnippet)
			return nil
		},
	}
}

// trustTargetDir returns the directory argument or the current directory.
func trustTargetDir(args []string) (string, error) {
	if len(args) == 1 {
		return args[0], nil
	}
	return os.Getwd()
}

func newAllowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "allow [dir]",
		Short: "Allow auto-load for a directory",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := trustTargetDir(args)
			if err != nil {
				return err
			}
			if err := trust.Allow(dir); err != nil {
				return err
			}
			cmd.Printf("allowed: %s\n", dir)
			return nil
		},
	}
}

func newDenyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "deny [dir]",
		Short: "Deny auto-load for a directory",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := trustTargetDir(args)
			if err != nil {
				return err
			}
			if err := trust.Deny(dir); err != nil {
				return err
			}
			cmd.Printf("denied: %s\n", dir)
			return nil
		},
	}
}

func newSyncCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "sync",
		Short: "Fetch the vault state from the server (via the running agent)",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, st, ok := tryAgent(cmd.Context())
			if !ok || st != "unlocked" {
				return fmt.Errorf("sync needs an unlocked agent — run `bwenv unlock` first")
			}
			if err := c.Sync(cmd.Context()); err != nil {
				return err
			}
			cmd.Println("synchronisiert")
			return nil
		},
	}
}

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Manage the global bwenv configuration",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "server <url>",
		Short: "Set the Vaultwarden/Bitwarden endpoint (passthrough to `bw config server`)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			bw := exec.CommandContext(cmd.Context(), "bw", "config", "server", args[0]) //nolint:gosec // G204: the URL deliberately comes from the user (CLI arg)
			bw.Stdout = cmd.OutOrStdout()
			bw.Stderr = cmd.ErrOrStderr()
			return bw.Run()
		},
	})
	return cmd
}
