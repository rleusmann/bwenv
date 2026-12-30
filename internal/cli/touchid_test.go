package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rleusmann/bwenv/internal/credstore"
)

// mockStore is a credstore.Store for tests.
type mockStore struct {
	available bool
	secret    string // "" = not enrolled
	enrollErr error
	retErr    error

	enrolledWith string // what Enroll received
	retrieved    bool
	erased       bool
}

func (m *mockStore) Available() bool { return m.available }
func (m *mockStore) Enrolled() bool  { return m.secret != "" }

func (m *mockStore) Enroll(secret string) error {
	if m.enrollErr != nil {
		return m.enrollErr
	}
	m.enrolledWith = secret
	m.secret = secret
	return nil
}

func (m *mockStore) Retrieve(reason string) (string, error) {
	m.retrieved = true
	if m.retErr != nil {
		return "", m.retErr
	}
	if m.secret == "" {
		return "", credstore.ErrNotEnrolled
	}
	return m.secret, nil
}

func (m *mockStore) Erase() error {
	m.erased = true
	m.secret = ""
	return nil
}

func withMockStore(t *testing.T, m *mockStore) {
	t.Helper()
	orig := newCredStore
	newCredStore = func() credstore.Store { return m }
	t.Cleanup(func() { newCredStore = orig })
}

// readPassword must never be called on the Touch ID path.
func forbidPasswordPrompt(t *testing.T) {
	t.Helper()
	orig := readPassword
	readPassword = func(string) (string, error) {
		t.Error("readPassword was called although Touch ID should have been used")
		return "", errors.New("no prompt allowed")
	}
	t.Cleanup(func() { readPassword = orig })
}

func TestEnrollTouchIDVerifiesAndStoresPassword(t *testing.T) {
	inProjectDir(t, testYAML)
	ag := startCLITestAgent(t)
	withPassword(t, "correct horse")
	m := &mockStore{available: true}
	withMockStore(t, m)

	_, stderr, code := execute("unlock", "--enroll-touchid")
	if code != 0 {
		t.Fatalf("enroll: exit=%d stderr=%q", code, stderr)
	}
	if m.enrolledWith != "correct horse" {
		t.Errorf("Enroll received %q, want the verified master password", m.enrolledWith)
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("agent not unlocked after enrollment: %q", st)
	}
}

func TestEnrollTouchIDWrongPasswordNotStored(t *testing.T) {
	inProjectDir(t, testYAML)
	startCLITestAgent(t)
	withPassword(t, "wrong")
	m := &mockStore{available: true}
	withMockStore(t, m)

	_, _, code := execute("unlock", "--enroll-touchid")
	if code == 0 {
		t.Fatal("enrollment with a wrong password must fail")
	}
	if m.enrolledWith != "" {
		t.Error("a wrong password must not end up in the keychain")
	}
}

func TestEnrollTouchIDUnavailablePlatform(t *testing.T) {
	inProjectDir(t, testYAML)
	startCLITestAgent(t)
	m := &mockStore{available: false}
	withMockStore(t, m)

	_, stderr, code := execute("unlock", "--enroll-touchid")
	if code == 0 {
		t.Fatal("enrollment without Touch ID support must fail")
	}
	if !strings.Contains(stderr, "Touch ID") {
		t.Errorf("error message does not mention Touch ID: %q", stderr)
	}
}

func TestUnlockUsesTouchIDWhenEnrolled(t *testing.T) {
	inProjectDir(t, testYAML)
	ag := startCLITestAgent(t)
	forbidPasswordPrompt(t)
	m := &mockStore{available: true, secret: "correct horse"}
	withMockStore(t, m)

	_, stderr, code := execute("unlock")
	if code != 0 {
		t.Fatalf("unlock: exit=%d stderr=%q", code, stderr)
	}
	if !m.retrieved {
		t.Error("Retrieve (Touch ID) was not used")
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("agent status = %q, want unlocked", st)
	}
}

func TestUnlockFallsBackToPromptWhenTouchIDFails(t *testing.T) {
	inProjectDir(t, testYAML)
	ag := startCLITestAgent(t)
	withPassword(t, "correct horse")
	m := &mockStore{available: true, secret: "x", retErr: errors.New("Touch ID abgebrochen")}
	withMockStore(t, m)

	_, stderr, code := execute("unlock")
	if code != 0 {
		t.Fatalf("unlock: exit=%d stderr=%q", code, stderr)
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("fallback prompt did not unlock: %q", st)
	}
}

func TestUnlockIgnoresStoreWhenNotEnrolled(t *testing.T) {
	inProjectDir(t, testYAML)
	ag := startCLITestAgent(t)
	withPassword(t, "correct horse")
	m := &mockStore{available: true} // not enrolled
	withMockStore(t, m)

	_, _, code := execute("unlock")
	if code != 0 {
		t.Fatal("unlock without enrollment must work via prompt")
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("agent status = %q", st)
	}
}

// Not just `unlock`: implicit unlocking (run, show, export) must use
// Touch ID as well.
func TestRunUsesTouchIDWhenAgentLocked(t *testing.T) {
	inProjectDir(t, testYAML)
	ag := startCLITestAgent(t)
	failingOpenProvider(t)
	forbidPasswordPrompt(t)
	m := &mockStore{available: true, secret: "correct horse"}
	withMockStore(t, m)

	_, stderr, code := execute("run", "--", "true")
	if code != 0 {
		t.Fatalf("run: exit=%d stderr=%q", code, stderr)
	}
	if !m.retrieved {
		t.Error("Retrieve (Touch ID) was not used")
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("agent status = %q, want unlocked", st)
	}
}

func TestRunFallsBackToPromptWhenTouchIDFails(t *testing.T) {
	inProjectDir(t, testYAML)
	startCLITestAgent(t)
	failingOpenProvider(t)
	withPassword(t, "correct horse")
	m := &mockStore{available: true, secret: "x", retErr: errors.New("Touch ID abgebrochen")}
	withMockStore(t, m)

	_, stderr, code := execute("run", "--", "true")
	if code != 0 {
		t.Fatalf("run: exit=%d stderr=%q", code, stderr)
	}
	if !m.retrieved {
		t.Error("Touch ID was not tried before the prompt")
	}
}

// The silent path (shell startup) must never trigger a Touch ID dialog.
func TestSilentExportNeverTriggersTouchID(t *testing.T) {
	inProjectDir(t, testYAML)
	startCLITestAgent(t)
	failingOpenProvider(t)
	forbidPasswordPrompt(t)
	m := &mockStore{available: true, secret: "correct horse"}
	withMockStore(t, m)

	if _, _, code := execute("export", "--global", "--silent"); code != 0 {
		t.Fatalf("export --silent: exit=%d", code)
	}
	if _, err := resolveProject(context.Background(), false); err == nil {
		t.Error("locked vault without prompt permission: expected error")
	}
	if m.retrieved {
		t.Error("Touch ID was triggered despite allowPrompt=false")
	}
}

// runFakeBw emulates a locked `bw serve --hostname H --port P`.
func runFakeBw() {
	var host, port string
	for i, a := range os.Args[:len(os.Args)-1] {
		switch a {
		case "--hostname":
			host = os.Args[i+1]
		case "--port":
			port = os.Args[i+1]
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data":    map[string]any{"template": map[string]any{"status": "locked"}},
		})
	})
	mux.HandleFunc("POST /unlock", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Password string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{"success": body.Password == "correct horse"})
	})
	srv := &http.Server{Addr: host + ":" + port, Handler: mux, ReadHeaderTimeout: time.Second}
	_ = srv.ListenAndServe()
}

// Without a running agent, bwenv talks to `bw serve` directly — there,
// too, Touch ID must come before the password prompt.
func TestOpenProviderWithoutAgentUsesTouchID(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(exe, filepath.Join(bin, "bw")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("BWENV_FAKE_BW", "1")
	forbidPasswordPrompt(t)
	m := &mockStore{available: true, secret: "correct horse"}
	withMockStore(t, m)

	_, cleanup, err := openProvider(context.Background(), nil, true)
	if err != nil {
		t.Fatalf("openProvider: %v", err)
	}
	cleanup()
	if !m.retrieved {
		t.Error("Retrieve (Touch ID) was not used")
	}
}
