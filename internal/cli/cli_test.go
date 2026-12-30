package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/rleusmann/bwenv/internal/config"
	"github.com/rleusmann/bwenv/internal/credstore"
	"github.com/rleusmann/bwenv/internal/provider"
	"github.com/rleusmann/bwenv/internal/trust"
)

func TestMain(m *testing.M) {
	// Act as a fake `bw serve` when started as a subprocess.
	if os.Getenv("BWENV_FAKE_BW") == "1" {
		runFakeBw()
		return
	}
	// Tests must never touch the real keychain store (with an enrolled
	// credential that would trigger real Touch ID prompts).
	newCredStore = func() credstore.Store { return &mockStore{} }
	os.Exit(m.Run())
}

type fakeProv struct {
	values map[string]string // "<item>/<field>" → value
}

func (f *fakeProv) Fetch(_ context.Context, refs []provider.SecretRef) (map[string]provider.Secret, error) {
	out := map[string]provider.Secret{}
	for _, ref := range refs {
		item := ref.Item
		if ref.ItemID != "" {
			item = ref.ItemID
		}
		val, ok := f.values[item+"/"+ref.Field]
		if !ok {
			return nil, fmt.Errorf("not found: %s/%s", item, ref.Field)
		}
		out[ref.Env] = provider.Secret{Value: val}
	}
	return out, nil
}

func (f *fakeProv) HealthCheck(context.Context) error { return nil }

func (f *fakeProv) Sync(context.Context) error { return nil }

// withFakeProvider replaces the provider factory for the duration of the test.
func withFakeProvider(t *testing.T, p provider.Provider, err error) {
	t.Helper()
	orig := openProvider
	openProvider = func(context.Context, *config.Config, bool) (provider.Provider, func(), error) {
		if err != nil {
			return nil, nil, err
		}
		return p, func() {}, nil
	}
	t.Cleanup(func() { openProvider = orig })
}

// inProjectDir puts a bwenv.yaml into a temp directory and changes into it.
// The agent socket points to a dead path, so tests never hit a real
// agent of the user.
func inProjectDir(t *testing.T, yaml string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bwenv.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("BWENV_AGENT_SOCKET", filepath.Join(dir, "no-agent.sock"))
	// Isolated trust store; the project directory is allowed by default.
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".xdg"))
	if err := trust.Allow(dir); err != nil {
		t.Fatal(err)
	}
	// No hook state inherited from the test runner's environment.
	t.Setenv("BWENV_HOOK_DIR", "")
	t.Setenv("BWENV_HOOK_VARS", "")
	t.Setenv("BWENV_HOOK_GLOBAL", "")
}

const testYAML = `
version: 1
secrets:
  - env: FOO
    item: "app"
    field: password
  - env: BAR
    item: "app"
    field: username
`

func execute(args ...string) (stdout, stderr string, code int) {
	root := newRootCmd()
	var out, errBuf bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errBuf)
	root.SetArgs(args)
	code = runRoot(root)
	return out.String(), errBuf.String(), code
}

func TestExportPrintsExports(t *testing.T) {
	inProjectDir(t, testYAML)
	withFakeProvider(t, &fakeProv{values: map[string]string{
		"app/password": "topsecret",
		"app/username": "user1",
	}}, nil)

	out, _, code := execute("export")
	if code != 0 {
		t.Fatalf("exit = %d, out=%q", code, out)
	}
	want := "export BAR='user1'\nexport FOO='topsecret'\n"
	if out != want {
		t.Errorf("out = %q, want %q", out, want)
	}
}

func TestExportSilentFailsafeOnProviderError(t *testing.T) {
	inProjectDir(t, testYAML)
	withFakeProvider(t, nil, errors.New("vault offline"))

	out, _, code := execute("export", "--silent")
	if code != 0 {
		t.Fatalf("failsafe violated: exit = %d (must be 0)", code)
	}
	if out != "" {
		t.Errorf("failsafe violated: output %q (must be empty)", out)
	}
}

func TestExportSilentFailsafeWithoutConfig(t *testing.T) {
	t.Chdir(t.TempDir()) // no bwenv.yaml

	out, _, code := execute("export", "--silent")
	if code != 0 || out != "" {
		t.Fatalf("failsafe violated: exit=%d out=%q", code, out)
	}
}

func TestExportLoudErrorWithoutSilent(t *testing.T) {
	inProjectDir(t, testYAML)
	withFakeProvider(t, nil, errors.New("vault offline"))

	_, stderr, code := execute("export")
	if code == 0 {
		t.Fatal("without --silent an error must be reported")
	}
	if stderr == "" {
		t.Error("expected error message on stderr")
	}
}

func TestShowMasksValues(t *testing.T) {
	inProjectDir(t, testYAML)
	withFakeProvider(t, &fakeProv{values: map[string]string{
		"app/password": "topsecret",
		"app/username": "user1",
	}}, nil)

	out, _, code := execute("show")
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if bytes.Contains([]byte(out), []byte("topsecret")) || bytes.Contains([]byte(out), []byte("user1")) {
		t.Fatalf("show contains plaintext: %q", out)
	}
	if !bytes.Contains([]byte(out), []byte("FOO")) || !bytes.Contains([]byte(out), []byte("BAR")) {
		t.Errorf("show does not contain names: %q", out)
	}
}

func TestRunInjectsEnvAndPassesExitCode(t *testing.T) {
	inProjectDir(t, testYAML)
	withFakeProvider(t, &fakeProv{values: map[string]string{
		"app/password": "topsecret",
		"app/username": "user1",
	}}, nil)

	out, _, code := execute("run", "--", "sh", "-c", `printf '%s' "$FOO"`)
	if code != 0 {
		t.Fatalf("exit = %d", code)
	}
	if out != "topsecret" {
		t.Errorf("child saw FOO=%q, want topsecret", out)
	}

	_, _, code = execute("run", "--", "sh", "-c", "exit 5")
	if code != 5 {
		t.Errorf("exit code not passed through: %d, want 5", code)
	}
}

func TestErrorsAreRedacted(t *testing.T) {
	inProjectDir(t, `
version: 1
secrets:
  - env: OK_VAR
    item: "app"
    field: password
  - env: FEHLT
    item: "missing"
    field: password
`)
	withFakeProvider(t, &fakeProv{values: map[string]string{ //nolint:gosec // G101: test fixture, not a real credential
		"app/password": "super-geheimer-wert",
	}}, nil)

	_, stderr, code := execute("show")
	if code == 0 {
		t.Fatal("expected error (item is missing)")
	}
	if bytes.Contains([]byte(stderr), []byte("super-geheimer-wert")) {
		t.Fatalf("stderr contains plaintext secret: %q", stderr)
	}
}
