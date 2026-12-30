package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// ServeOptions configures the `bw serve` process to start.
type ServeOptions struct {
	BwPath string        // path to the bw binary; default "bw"
	Env    []string      // process env (e.g. with BW_SESSION); nil = inherited
	Ready  time.Duration // max. wait for readiness; default 15s
}

// Serve is a running `bw serve` process managed by bwenv.
type Serve struct {
	cmd     *exec.Cmd
	client  *Client
	done    chan struct{} // closed as soon as the process has exited
	waitErr error         // result of cmd.Wait; read only after done
}

// StartServe starts `bw serve` on 127.0.0.1 with an ephemeral port and waits
// until the API responds. Close terminates the process.
func StartServe(ctx context.Context, opts ServeOptions) (*Serve, error) {
	if opts.BwPath == "" {
		opts.BwPath = "bw"
	}
	if opts.Ready == 0 {
		opts.Ready = 15 * time.Second
	}

	port, err := freePort()
	if err != nil {
		return nil, fmt.Errorf("no free port: %w", err)
	}

	// No CommandContext: Close handles teardown (SIGTERM instead of SIGKILL).
	// BwPath is deliberately configurable (user's own bw installation, tests).
	cmd := exec.Command(opts.BwPath, "serve", "--hostname", "127.0.0.1", "--port", strconv.Itoa(port)) //nolint:gosec // G204: path comes from local config, not external input

	cmd.Env = opts.Env
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start bw serve: %w", err)
	}

	s := &Serve{
		cmd:    cmd,
		client: NewClient("http://127.0.0.1:" + strconv.Itoa(port)),
		done:   make(chan struct{}),
	}
	go func() {
		s.waitErr = cmd.Wait()
		close(s.done)
	}()

	if err := s.waitReady(ctx, opts.Ready); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

// Client returns the HTTP client for this serve process.
func (s *Serve) Client() *Client { return s.client }

// Close terminates the process (SIGTERM, SIGKILL after 3s) and waits for exit.
func (s *Serve) Close() error {
	if s.cmd.Process == nil {
		return nil
	}
	select {
	case <-s.done:
		return nil // already exited
	default:
	}
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		return nil // process already gone
	}
	select {
	case <-s.done:
		return nil
	case <-time.After(3 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.done
		return nil
	}
}

func (s *Serve) waitReady(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		select {
		case <-s.done:
			return fmt.Errorf("bw serve exited unexpectedly: %v", s.waitErr)
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		err := s.client.HealthCheck(probeCtx)
		cancel()
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("bw serve did not become ready in time")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// freePort briefly reserves an ephemeral TCP port and releases it.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port, nil
}
