package cli

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestCoreDumpsDisabledForSecretCommands(t *testing.T) {
	inProjectDir(t, testYAML)
	withFakeProvider(t, &fakeProv{values: map[string]string{
		"app/password": "topsecret",
		"app/username": "user1",
	}}, nil)

	// The macOS default is already 0 — raise it so the test proves
	// that bwenv itself lowers the limit.
	if err := syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: 1 << 20, Max: 1 << 20}); err != nil {
		t.Skipf("Setrlimit not possible: %v", err)
	}

	_, _, code := execute("show")
	if code != 0 {
		t.Fatalf("show: exit=%d", code)
	}

	var lim syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_CORE, &lim); err != nil {
		t.Fatal(err)
	}
	if lim.Cur != 0 {
		t.Errorf("RLIMIT_CORE.Cur = %d, want 0 (no core dumps with secrets in memory)", lim.Cur)
	}
}

func TestConfigServerCallsBw(t *testing.T) {
	// Put a fake bw on the PATH that logs its arguments.
	dir := t.TempDir()
	logFile := filepath.Join(dir, "args.log")
	script := "#!/bin/sh\necho \"$@\" > " + logFile + "\n"
	if err := os.WriteFile(filepath.Join(dir, "bw"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	_, stderr, code := execute("config", "server", "https://vault.example.com")
	if code != 0 {
		t.Fatalf("config server: exit=%d stderr=%q", code, stderr)
	}
	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("bw was not called: %v", err)
	}
	if strings.TrimSpace(string(logged)) != "config server https://vault.example.com" {
		t.Errorf("bw call = %q", logged)
	}
}
