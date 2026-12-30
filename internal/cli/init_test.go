package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rleusmann/bwenv/internal/config"
)

// inEmptyDir changes into an isolated directory without a bwenv.yaml.
func inEmptyDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".xdg"))
	t.Setenv("BWENV_AGENT_SOCKET", filepath.Join(dir, "no-agent.sock"))
	return dir
}

func TestInitCreatesLocalTemplate(t *testing.T) {
	dir := inEmptyDir(t)

	out, _, code := execute("init")
	if code != 0 {
		t.Fatalf("init: exit=%d", code)
	}
	path := filepath.Join(dir, "bwenv.yaml")
	if !strings.Contains(out, "bwenv.yaml") {
		t.Errorf("output lacks path: %q", out)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("bwenv.yaml is missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("permissions = %o, want 600", perm)
	}

	// The template must parse and be inert (no active entries).
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("template does not parse: %v", err)
	}
	if len(cfg.Secrets) != 0 || len(cfg.Global) != 0 {
		t.Errorf("template must not have active entries: %+v", cfg)
	}

	// Placeholder examples are present as comments.
	content, _ := os.ReadFile(path)
	for _, want := range []string{"# ", "item:", "field:", "field-name-as-env"} {
		if !strings.Contains(string(content), want) {
			t.Errorf("template lacks %q:\n%s", want, content)
		}
	}
}

func TestInitRefusesToOverwrite(t *testing.T) {
	dir := inEmptyDir(t)
	path := filepath.Join(dir, "bwenv.yaml")
	if err := os.WriteFile(path, []byte("version: 1\nsecrets: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, stderr, code := execute("init")
	if code == 0 {
		t.Fatal("init over an existing file must fail")
	}
	if !strings.Contains(stderr, "already exists") {
		t.Errorf("unclear error message: %q", stderr)
	}
	content, _ := os.ReadFile(path)
	if string(content) != "version: 1\nsecrets: []\n" {
		t.Error("existing file was modified")
	}
}

func TestInitGlobalCreatesConfig(t *testing.T) {
	inEmptyDir(t)

	out, _, code := execute("init", "--global")
	if code != 0 {
		t.Fatalf("init --global: exit=%d", code)
	}
	path, err := config.GlobalPath()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, path) {
		t.Errorf("output lacks path %q: %q", path, out)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("global config is missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("file permissions = %o, want 600", perm)
	}
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Errorf("directory permissions = %o, want 700", perm)
	}

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("global template does not parse: %v", err)
	}
	if len(cfg.Global) != 0 || len(cfg.Secrets) != 0 {
		t.Errorf("template must not have active entries: %+v", cfg)
	}
	content, _ := os.ReadFile(path)
	if !strings.Contains(string(content), "global") {
		t.Errorf("global template lacks global example:\n%s", content)
	}
}

func TestInitGlobalRefusesToOverwrite(t *testing.T) {
	inEmptyDir(t)
	path, _ := config.GlobalPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("version: 1\nglobal: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, code := execute("init", "--global")
	if code == 0 {
		t.Fatal("init --global over an existing config must fail")
	}
	content, _ := os.ReadFile(path)
	if string(content) != "version: 1\nglobal: []\n" {
		t.Error("existing global config was modified")
	}
}
