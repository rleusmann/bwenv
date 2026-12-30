package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/rleusmann/bwenv/internal/agent"
	"github.com/rleusmann/bwenv/internal/credstore"
	"github.com/rleusmann/bwenv/internal/provider"
)

// tryAgent returns a client and status if an agent answers on the socket.
func tryAgent(ctx context.Context) (*agent.Client, string, bool) {
	path, err := agent.SocketPath()
	if err != nil {
		return nil, "", false
	}
	c := agent.NewAgentClient(path)
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	st, err := c.Status(probe)
	if err != nil {
		return nil, "", false
	}
	return c, st, true
}

// openBwBackend opens the real backend for the agent: start bw serve
// and unlock it with the master password.
func openBwBackend(ctx context.Context, password string) (provider.Provider, func(), error) {
	s, err := provider.StartServe(ctx, provider.ServeOptions{})
	if err != nil {
		return nil, nil, err
	}
	c := s.Client()
	st, err := c.Status(ctx)
	if err != nil {
		_ = s.Close()
		return nil, nil, err
	}
	switch st {
	case provider.StatusUnlocked:
	case provider.StatusLocked:
		if err := c.Unlock(ctx, password); err != nil {
			_ = s.Close()
			return nil, nil, err
		}
	default:
		_ = s.Close()
		return nil, nil, errors.New("not logged in — run `bw login` first (and `bw config server <url>` if self-hosted)")
	}
	return c, func() { _ = s.Close() }, nil
}

// spawnAgent starts `bwenv agent run` as a detached background process.
func spawnAgent() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "agent", "run") //nolint:gosec // G204: exe is os.Executable(), not external input
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// awaitAgent waits until the agent answers on the socket.
func awaitAgent(ctx context.Context, timeout time.Duration) (*agent.Client, string, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if c, st, ok := tryAgent(ctx); ok {
			return c, st, true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil, "", false
}

func newAgentRunCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run the agent in the foreground (started by `bwenv unlock`)",
		RunE: func(cmd *cobra.Command, args []string) error {
			ttl, _ := cmd.Flags().GetDuration("ttl")

			// No core dumps once secrets can be in memory.
			_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: 0, Max: 0})

			path, err := agent.SocketPath()
			if err != nil {
				return err
			}
			l, err := agent.Listen(path)
			if err != nil {
				return err
			}
			srv := agent.NewServer(openBwBackend, ttl)

			sigCh := make(chan os.Signal, 1)
			signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
			go func() {
				select {
				case <-sigCh:
					_ = srv.Shutdown()
				case <-srv.Done():
				}
			}()

			err = srv.Serve(l)
			_ = os.Remove(path)
			return err
		},
	}
	cmd.Flags().Duration("ttl", 15*time.Minute, "idle TTL until auto-lock (0 = off)")
	return cmd
}

func newAgentStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the agent status",
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, st, ok := tryAgent(cmd.Context()); ok {
				cmd.Println(st)
			} else {
				cmd.Println("no agent")
			}
			return nil
		},
	}
}

func newAgentStopCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "Stop the agent",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, ok := tryAgent(cmd.Context())
			if !ok {
				cmd.Println("no agent")
				return nil
			}
			return c.StopAgent(cmd.Context())
		},
	}
}

// newCredStore returns the Touch ID credential store; replaceable in tests.
var newCredStore = credstore.New

func newUnlockCmdImpl() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unlock",
		Short: "Unlock the session (master password prompt or Touch ID)",
		RunE: func(cmd *cobra.Command, args []string) error {
			enroll, _ := cmd.Flags().GetBool("enroll-touchid")
			ctx := cmd.Context()

			c, st, ok := tryAgent(ctx)
			if !ok {
				if err := spawnAgent(); err != nil {
					return fmt.Errorf("start agent: %w", err)
				}
				c, st, ok = awaitAgent(ctx, 5*time.Second)
				if !ok {
					return errors.New("agent was started but does not respond")
				}
			}

			if enroll {
				store := newCredStore()
				if !store.Available() {
					return errors.New("this platform does not support Touch ID")
				}
				pw, err := readPassword("Master password: ")
				if err != nil {
					return err
				}
				// Verify before enrolling: lock, then unlock afresh with the
				// password entered, so a wrong password never ends up in the
				// keychain.
				if err := c.Lock(ctx); err != nil {
					return err
				}
				if err := c.Unlock(ctx, pw); err != nil {
					return fmt.Errorf("password verification failed: %w", err)
				}
				if err := store.Enroll(pw); err != nil {
					return err
				}
				cmd.Println("Touch ID unlock set up — `bwenv unlock` will use Touch ID from now on")
				return nil
			}

			if st == "unlocked" {
				cmd.Println("already unlocked")
				return nil
			}

			viaTouchID, err := unlockInteractive(ctx, c)
			if err != nil {
				return err
			}
			if viaTouchID {
				cmd.Println("unlocked (Touch ID)")
				return nil
			}
			cmd.Println("unlocked")
			return nil
		},
	}
	cmd.Flags().Bool("enroll-touchid", false, "set up Touch ID unlock (macOS)")
	return cmd
}

func newLockCmdImpl() *cobra.Command {
	return &cobra.Command{
		Use:   "lock",
		Short: "Lock the session immediately",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, _, ok := tryAgent(cmd.Context())
			if !ok {
				cmd.Println("no agent — nothing to lock")
				return nil
			}
			return c.Lock(cmd.Context())
		},
	}
}
