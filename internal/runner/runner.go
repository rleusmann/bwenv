// Package runner starts subprocesses with injected environment variables.
//
// Design decision (plan §11): the default is exec.Command with signal
// forwarding instead of syscall.Exec — more portable, and necessary once
// the agent does teardown work after the child exits. A later --exec
// mode (syscall.Exec, no bwenv parent in ps) remains possible.
package runner

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

// Options configures a run.
type Options struct {
	Env    map[string]string // in addition to the inherited environment; overrides it
	Stdin  io.Reader         // default os.Stdin
	Stdout io.Writer         // default os.Stdout
	Stderr io.Writer         // default os.Stderr
	// Signals replaces the signals subscribed via signal.Notify in tests.
	Signals <-chan os.Signal
}

// Run executes argv with the injected env, forwards SIGINT/SIGTERM to the
// child, and returns its exit code.
func Run(ctx context.Context, argv []string, opts Options) (int, error) {
	if len(argv) == 0 {
		return 0, errors.New("no command specified")
	}

	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // G204: argv deliberately comes from the caller (bwenv run -- <cmd>)
	cmd.Env = mergedEnv(opts.Env)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = opts.Stdin, opts.Stdout, opts.Stderr
	if cmd.Stdin == nil {
		cmd.Stdin = os.Stdin
	}
	if cmd.Stdout == nil {
		cmd.Stdout = os.Stdout
	}
	if cmd.Stderr == nil {
		cmd.Stderr = os.Stderr
	}

	if err := cmd.Start(); err != nil {
		return 0, err
	}

	sigCh := opts.Signals
	var stop func()
	if sigCh == nil {
		ch := make(chan os.Signal, 2)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		stop = func() { signal.Stop(ch) }
		sigCh = ch
	}

	done := make(chan struct{})
	go func() {
		for {
			select {
			case sig, ok := <-sigCh:
				if !ok {
					return
				}
				_ = cmd.Process.Signal(sig)
			case <-done:
				return
			}
		}
	}()

	err := cmd.Wait()
	close(done)
	if stop != nil {
		stop()
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	if err != nil {
		return 0, err
	}
	return 0, nil
}

// mergedEnv layers extra over the inherited environment (extra wins).
func mergedEnv(extra map[string]string) []string {
	if len(extra) == 0 {
		return os.Environ()
	}
	env := os.Environ()
	out := make([]string, 0, len(env)+len(extra))
	for _, kv := range env {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		if _, shadowed := extra[key]; !shadowed {
			out = append(out, kv)
		}
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}
