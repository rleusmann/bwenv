package cli

import (
	"io"
	"os"
	"testing"
)

// Regression: without SetOut, cobra's cmd.Print falls back to stderr.
// In production (without the tests' SetOut) all output — hook snippet,
// export statements — ended up on stderr, and eval "$(bwenv …)" got
// nothing. Output MUST go to stdout.
func TestCommandOutputGoesToStdout(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	origOut := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = origOut }()

	root := newRootCmd() // must pick up os.Stdout (now the pipe writer)
	root.Print("stdout-marker")

	_ = w.Close()
	os.Stdout = origOut
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "stdout-marker" {
		t.Fatalf("cmd.Print did not write to stdout (read: %q) — cobra fallback to stderr is active", got)
	}
}
