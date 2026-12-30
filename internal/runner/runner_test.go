package runner

import (
	"bytes"
	"context"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestRunInjectsEnv(t *testing.T) {
	var out bytes.Buffer
	code, err := Run(context.Background(), []string{"sh", "-c", `printf '%s' "$BWENV_TEST_VAR"`}, Options{
		Env:    map[string]string{"BWENV_TEST_VAR": "topsecret-123"},
		Stdout: &out,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if out.String() != "topsecret-123" {
		t.Errorf("output = %q, want topsecret-123", out.String())
	}
}

func TestRunInheritsParentEnv(t *testing.T) {
	t.Setenv("BWENV_PARENT_VAR", "from-parent")
	var out bytes.Buffer
	code, err := Run(context.Background(), []string{"sh", "-c", `printf '%s' "$BWENV_PARENT_VAR"`}, Options{
		Stdout: &out,
	})
	if err != nil || code != 0 {
		t.Fatalf("Run: code=%d err=%v", code, err)
	}
	if out.String() != "from-parent" {
		t.Errorf("output = %q, want from-parent (inherited env is missing)", out.String())
	}
}

func TestRunInjectedEnvOverridesParent(t *testing.T) {
	t.Setenv("BWENV_TEST_VAR", "old")
	var out bytes.Buffer
	_, err := Run(context.Background(), []string{"sh", "-c", `printf '%s' "$BWENV_TEST_VAR"`}, Options{
		Env:    map[string]string{"BWENV_TEST_VAR": "new"},
		Stdout: &out,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.String() != "new" {
		t.Errorf("output = %q, want new (injection must override the parent env)", out.String())
	}
}

func TestRunExitCodePassthrough(t *testing.T) {
	code, err := Run(context.Background(), []string{"sh", "-c", "exit 3"}, Options{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if code != 3 {
		t.Errorf("exit code = %d, want 3", code)
	}
}

func TestRunCommandNotFound(t *testing.T) {
	_, err := Run(context.Background(), []string{"/does/not/exist"}, Options{})
	if err == nil {
		t.Fatal("expected error for a nonexistent command")
	}
}

func TestRunForwardsSignals(t *testing.T) {
	sigCh := make(chan os.Signal, 1)
	done := make(chan struct{})
	var code int
	var err error

	go func() {
		defer close(done)
		code, err = Run(context.Background(),
			[]string{"sh", "-c", `trap 'exit 42' TERM; while :; do sleep 0.05; done`},
			Options{Signals: sigCh})
	}()

	// Give the child time to install the trap.
	time.Sleep(300 * time.Millisecond)
	sigCh <- syscall.SIGTERM

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runner did not forward SIGTERM (timeout)")
	}
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if code != 42 {
		t.Errorf("exit code = %d, want 42 (trap in the child)", code)
	}
}
