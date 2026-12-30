package cli

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/rleusmann/bwenv/internal/config"
	"github.com/rleusmann/bwenv/internal/provider"
	"github.com/rleusmann/bwenv/internal/trust"
)

// unlockTestAgent starts an unlocked test agent.
func unlockTestAgent(t *testing.T) {
	t.Helper()
	ag := startCLITestAgent(t)
	if err := ag.Unlock(context.Background(), "correct horse"); err != nil {
		t.Fatal(err)
	}
}

func TestHookLoadsInAllowedDir(t *testing.T) {
	inProjectDir(t, testYAML)
	unlockTestAgent(t)

	out, _, code := execute("export", "--hook")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{"export BAR='user1'", "export FOO='topsecret'", "export BWENV_HOOK_DIR=", "export BWENV_HOOK_VARS='BAR FOO'"} {
		if !strings.Contains(out, want) {
			t.Errorf("hook output lacks %q:\n%s", want, out)
		}
	}
}

func TestHookNoopWhenSameDir(t *testing.T) {
	inProjectDir(t, testYAML)
	unlockTestAgent(t)
	failingOpenProvider(t)

	cwd, _ := os.Getwd()
	t.Setenv("BWENV_HOOK_DIR", cwd)
	t.Setenv("BWENV_HOOK_VARS", "BAR FOO")

	out, _, code := execute("export", "--hook")
	if code != 0 || out != "" {
		t.Fatalf("expected no-op, got exit=%d out=%q", code, out)
	}
}

func TestHookUnloadsOnLeave(t *testing.T) {
	dir := t.TempDir() // no bwenv.yaml
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", dir+"/.xdg")
	t.Setenv("BWENV_AGENT_SOCKET", dir+"/no-agent.sock")
	t.Setenv("BWENV_HOOK_DIR", "/vorheriges/projekt")
	t.Setenv("BWENV_HOOK_VARS", "BAR FOO")

	out, _, code := execute("export", "--hook")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "unset BAR FOO BWENV_HOOK_DIR BWENV_HOOK_VARS") {
		t.Errorf("unload is missing:\n%s", out)
	}
	if strings.Contains(out, "export ") {
		t.Errorf("expected no export:\n%s", out)
	}
}

func TestHookIgnoresUntrustedDir(t *testing.T) {
	inProjectDir(t, testYAML)
	unlockTestAgent(t)
	cwd, _ := os.Getwd()
	if err := trust.Deny(cwd); err != nil {
		t.Fatal(err)
	}

	out, _, code := execute("export", "--hook")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if strings.Contains(out, "export FOO") {
		t.Errorf("a directory that is not allowed must not load anything:\n%s", out)
	}
}

func TestHookFailsafeWhenAgentLocked(t *testing.T) {
	inProjectDir(t, testYAML)
	startCLITestAgent(t) // locked
	failingOpenProvider(t)

	out, _, code := execute("export", "--hook")
	if code != 0 || strings.Contains(out, "export FOO") {
		t.Fatalf("failsafe violated: exit=%d out=%q", code, out)
	}
}

func TestExportRefusesUntrustedDirLoud(t *testing.T) {
	inProjectDir(t, testYAML)
	unlockTestAgent(t)
	cwd, _ := os.Getwd()
	if err := trust.Deny(cwd); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := execute("export")
	if code == 0 {
		t.Fatal("export in a directory that is not allowed must fail loudly")
	}
	if !strings.Contains(stderr, "bwenv allow") {
		t.Errorf("error message does not mention `bwenv allow`: %q", stderr)
	}
}

func TestAllowAndDenyCommands(t *testing.T) {
	inProjectDir(t, testYAML)
	cwd, _ := os.Getwd()
	if err := trust.Deny(cwd); err != nil {
		t.Fatal(err)
	}

	_, _, code := execute("allow")
	if code != 0 {
		t.Fatalf("allow: exit=%d", code)
	}
	ok, _ := trust.IsAllowed(cwd)
	if !ok {
		t.Fatal("directory not allowed after `bwenv allow`")
	}

	_, _, code = execute("deny")
	if code != 0 {
		t.Fatalf("deny: exit=%d", code)
	}
	ok, _ = trust.IsAllowed(cwd)
	if ok {
		t.Fatal("directory still allowed after `bwenv deny`")
	}
}

func TestExportGlobalSection(t *testing.T) {
	inProjectDir(t, testYAML) // sets an isolated XDG_CONFIG_HOME
	unlockTestAgent(t)

	// Create a global config with a global: section.
	cfgDir := os.Getenv("XDG_CONFIG_HOME") + "/bwenv"
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	globalYAML := "version: 1\nglobal:\n  - env: GH_TOKEN\n    item: \"app\"\n    field: password\n"
	if err := os.WriteFile(cfgDir+"/config.yaml", []byte(globalYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	out, stderr, code := execute("export", "--global")
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q", code, stderr)
	}
	if !strings.Contains(out, "export GH_TOKEN='topsecret'") {
		t.Errorf("global export is missing: %q", out)
	}
	if strings.Contains(out, "FOO") {
		t.Errorf("--global must not load project secrets: %q", out)
	}
}

func TestExportGlobalSilentWithoutGlobalConfig(t *testing.T) {
	inProjectDir(t, testYAML) // no global config present

	out, _, code := execute("export", "--global", "--silent")
	if code != 0 || out != "" {
		t.Fatalf("failsafe violated: exit=%d out=%q", code, out)
	}
}

func TestHookZshSnippet(t *testing.T) {
	out, _, code := execute("hook", "zsh")
	if code != 0 {
		t.Fatalf("hook zsh: exit=%d", code)
	}
	for _, want := range []string{"_bwenv_hook", "precmd_functions", "export --hook", "--timeout"} {
		if !strings.Contains(out, want) {
			t.Errorf("snippet lacks %q:\n%s", want, out)
		}
	}
}

// writeGlobalConfig creates a global config with one global: entry.
func writeGlobalConfig(t *testing.T) {
	t.Helper()
	cfgDir := os.Getenv("XDG_CONFIG_HOME") + "/bwenv"
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	yaml := "version: 1\nglobal:\n  - env: GH_TOKEN\n    item: \"app\"\n    field: password\n"
	if err := os.WriteFile(cfgDir+"/config.yaml", []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHookLoadsGlobalsOncePerShell(t *testing.T) {
	inProjectDir(t, testYAML)
	unlockTestAgent(t)
	writeGlobalConfig(t)

	out, _, code := execute("export", "--hook")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "export GH_TOKEN='topsecret'") {
		t.Errorf("global export is missing:\n%s", out)
	}
	if !strings.Contains(out, "export BWENV_HOOK_GLOBAL='1'") {
		t.Errorf("global flag is missing:\n%s", out)
	}

	// With the flag set, the global part must not appear again.
	cwd, _ := os.Getwd()
	t.Setenv("BWENV_HOOK_GLOBAL", "1")
	t.Setenv("BWENV_HOOK_DIR", cwd)
	t.Setenv("BWENV_HOOK_VARS", "BAR FOO")
	out, _, code = execute("export", "--hook")
	if code != 0 || out != "" {
		t.Fatalf("fast path violated: exit=%d out=%q", code, out)
	}
}

func TestHookRetriesGlobalsAfterUnlock(t *testing.T) {
	inProjectDir(t, testYAML)
	writeGlobalConfig(t)
	ag := startCLITestAgent(t) // locked

	// Agent locked → no global load, no flag.
	out, _, code := execute("export", "--hook")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if strings.Contains(out, "GH_TOKEN") || strings.Contains(out, "BWENV_HOOK_GLOBAL") {
		t.Fatalf("a locked agent must not load anything:\n%s", out)
	}

	// After unlock, the next prompt loads global AND project.
	if err := ag.Unlock(context.Background(), "correct horse"); err != nil {
		t.Fatal(err)
	}
	out, _, code = execute("export", "--hook")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	for _, want := range []string{"export GH_TOKEN='topsecret'", "export FOO='topsecret'", "export BWENV_HOOK_GLOBAL='1'"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing after unlock %q:\n%s", want, out)
		}
	}
}

func TestHookNeverStartsBwServeItself(t *testing.T) {
	inProjectDir(t, testYAML) // dead socket → no agent

	// The direct path (starting bw serve) must never run in hook mode.
	orig := openProvider
	openProvider = func(context.Context, *config.Config, bool) (provider.Provider, func(), error) {
		panic("hook must not use the direct path (bw serve)")
	}
	t.Cleanup(func() { openProvider = orig })

	out, _, code := execute("export", "--hook")
	if code != 0 || strings.Contains(out, "export FOO") {
		t.Fatalf("hook without an agent must stay empty: exit=%d out=%q", code, out)
	}
}
