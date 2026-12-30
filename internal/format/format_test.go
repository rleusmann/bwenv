package format

import (
	"strings"
	"testing"
)

func TestShellExportsSortedAndQuoted(t *testing.T) {
	got, err := ShellExports(map[string]string{
		"B_VAR": "simple",
		"A_VAR": "with 'quote' and $dollar",
	})
	if err != nil {
		t.Fatalf("ShellExports: %v", err)
	}
	want := "export A_VAR='with '\\''quote'\\'' and $dollar'\n" +
		"export B_VAR='simple'\n"
	if got != want {
		t.Errorf("ShellExports =\n%q\nwant\n%q", got, want)
	}
}

func TestShellExportsNewlineInValue(t *testing.T) {
	got, err := ShellExports(map[string]string{"PEM": "line1\nline2"})
	if err != nil {
		t.Fatalf("ShellExports: %v", err)
	}
	want := "export PEM='line1\nline2'\n"
	if got != want {
		t.Errorf("ShellExports = %q, want %q", got, want)
	}
}

func TestShellExportsRejectsInvalidName(t *testing.T) {
	_, err := ShellExports(map[string]string{"BAD-NAME": "x"})
	if err == nil {
		t.Fatal("expected error for invalid variable name")
	}
	_, err = ShellExports(map[string]string{"1LEAD": "x"})
	if err == nil {
		t.Fatal("expected error for variable name with a leading digit")
	}
}

func TestUnsets(t *testing.T) {
	got := Unsets(map[string]string{"B": "x", "A": "y"})
	want := "unset A B\n"
	if got != want {
		t.Errorf("Unsets = %q, want %q", got, want)
	}
}

func TestMaskedShowsNamesNotValues(t *testing.T) {
	got := Masked(map[string]string{ //nolint:gosec // G101: test fixture, not a real credential
		"DATABASE_URL": "postgres://user:pass@host/db",
		"API_KEY":      "xyz",
	})
	if strings.Contains(got, "pass") || strings.Contains(got, "xyz") {
		t.Fatalf("Masked contains plaintext:\n%s", got)
	}
	if !strings.Contains(got, "DATABASE_URL") || !strings.Contains(got, "API_KEY") {
		t.Errorf("Masked does not contain names:\n%s", got)
	}
	// Sorting: API_KEY before DATABASE_URL
	if strings.Index(got, "API_KEY") > strings.Index(got, "DATABASE_URL") {
		t.Errorf("Masked is not sorted:\n%s", got)
	}
}

func TestRedactorReplacesAllValues(t *testing.T) {
	r := NewRedactor([]string{"s3cret", "sk_live_abc"})
	in := "error: login with s3cret failed (key sk_live_abc)"
	got := r.Redact(in)
	if strings.Contains(got, "s3cret") || strings.Contains(got, "sk_live_abc") {
		t.Fatalf("Redact let plaintext through: %q", got)
	}
	if !strings.Contains(got, "***") {
		t.Errorf("Redact without placeholder: %q", got)
	}
}

func TestRedactorIgnoresShortValues(t *testing.T) {
	// Do not redact values that are too short (< 4 chars) — otherwise "1" shreds any text.
	r := NewRedactor([]string{"1", "ab", ""})
	in := "port 1 and ab and empty"
	if got := r.Redact(in); got != in {
		t.Errorf("Redact changed text with short values: %q", got)
	}
}
