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

// mockStore ist ein credstore.Store für Tests.
type mockStore struct {
	available bool
	secret    string // "" = nicht enrolled
	enrollErr error
	retErr    error

	enrolledWith string // was Enroll bekam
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

// readPassword darf im Touch-ID-Pfad nie aufgerufen werden.
func forbidPasswordPrompt(t *testing.T) {
	t.Helper()
	orig := readPassword
	readPassword = func(string) (string, error) {
		t.Error("readPassword wurde aufgerufen, obwohl Touch ID greifen muss")
		return "", errors.New("kein Prompt erlaubt")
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
		t.Errorf("Enroll bekam %q, want das verifizierte Master-Passwort", m.enrolledWith)
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("Agent nach Enrollment nicht entsperrt: %q", st)
	}
}

func TestEnrollTouchIDWrongPasswordNotStored(t *testing.T) {
	inProjectDir(t, testYAML)
	startCLITestAgent(t)
	withPassword(t, "falsch")
	m := &mockStore{available: true}
	withMockStore(t, m)

	_, _, code := execute("unlock", "--enroll-touchid")
	if code == 0 {
		t.Fatal("Enrollment mit falschem Passwort muss fehlschlagen")
	}
	if m.enrolledWith != "" {
		t.Error("falsches Passwort darf nicht in der Keychain landen")
	}
}

func TestEnrollTouchIDUnavailablePlatform(t *testing.T) {
	inProjectDir(t, testYAML)
	startCLITestAgent(t)
	m := &mockStore{available: false}
	withMockStore(t, m)

	_, stderr, code := execute("unlock", "--enroll-touchid")
	if code == 0 {
		t.Fatal("Enrollment ohne Touch-ID-Support muss fehlschlagen")
	}
	if !strings.Contains(stderr, "Touch ID") {
		t.Errorf("Fehlermeldung ohne Touch-ID-Hinweis: %q", stderr)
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
		t.Error("Retrieve (Touch ID) wurde nicht verwendet")
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("Agent-Status = %q, want unlocked", st)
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
		t.Errorf("Fallback-Prompt hat nicht entsperrt: %q", st)
	}
}

func TestUnlockIgnoresStoreWhenNotEnrolled(t *testing.T) {
	inProjectDir(t, testYAML)
	ag := startCLITestAgent(t)
	withPassword(t, "correct horse")
	m := &mockStore{available: true} // nicht enrolled
	withMockStore(t, m)

	_, _, code := execute("unlock")
	if code != 0 {
		t.Fatal("unlock ohne Enrollment muss per Prompt funktionieren")
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("Agent-Status = %q", st)
	}
}

// Nicht nur `unlock`: auch implizites Entsperren (run, show, export) muss
// Touch ID nutzen.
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
		t.Error("Retrieve (Touch ID) wurde nicht verwendet")
	}
	st, _ := ag.Status(context.Background())
	if st != "unlocked" {
		t.Errorf("Agent-Status = %q, want unlocked", st)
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
		t.Error("Touch ID wurde vor dem Prompt nicht versucht")
	}
}

// Silent-Pfad (Shell-Start) darf nie einen Touch-ID-Dialog auslösen.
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
		t.Error("gesperrter Vault ohne Prompt-Erlaubnis: Fehler erwartet")
	}
	if m.retrieved {
		t.Error("Touch ID wurde trotz allowPrompt=false ausgelöst")
	}
}

// runFakeBw emuliert einen gesperrten `bw serve --hostname H --port P`.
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

// Ohne laufenden Agent geht der Weg direkt über `bw serve` — auch dort
// muss Touch ID vor dem Passwort-Prompt kommen.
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
		t.Error("Retrieve (Touch ID) wurde nicht verwendet")
	}
}
