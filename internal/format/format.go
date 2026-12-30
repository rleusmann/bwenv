// Package format produces shell output (export/unset) and masked
// listings, and redacts secret values from error messages.
package format

import (
	"fmt"
	"sort"
	"strings"
)

// ShellExports renders deterministically sorted, POSIX-quoted export
// statements (valid for sh and zsh).
func ShellExports(env map[string]string) (string, error) {
	names := sortedNames(env)
	var b strings.Builder
	for _, name := range names {
		if !validName(name) {
			return "", fmt.Errorf("invalid variable name: %q", name)
		}
		b.WriteString("export ")
		b.WriteString(name)
		b.WriteString("=")
		b.WriteString(singleQuote(env[name]))
		b.WriteString("\n")
	}
	return b.String(), nil
}

// Unsets renders one unset statement for all variables (for the
// direnv-style unload when leaving a directory).
func Unsets(env map[string]string) string {
	names := sortedNames(env)
	if len(names) == 0 {
		return ""
	}
	return "unset " + strings.Join(names, " ") + "\n"
}

// Masked renders variable names with masked values.
func Masked(env map[string]string) string {
	names := sortedNames(env)
	var b strings.Builder
	for _, name := range names {
		b.WriteString(name)
		b.WriteString("=***\n")
	}
	return b.String()
}

// singleQuote quotes s for POSIX shells: '…' with '\” for embedded quotes.
func singleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func validName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		isAlpha := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_'
		isDigit := r >= '0' && r <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

func sortedNames(env map[string]string) []string {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Redactor replaces known secret values in text with ***.
type Redactor struct {
	values []string
}

// minRedactLen: shorter values are not redacted, because they would
// shred arbitrary text (e.g. a single-digit port number).
const minRedactLen = 4

// NewRedactor builds a Redactor for the given secret values.
func NewRedactor(values []string) *Redactor {
	kept := make([]string, 0, len(values))
	for _, v := range values {
		if len(v) >= minRedactLen {
			kept = append(kept, v)
		}
	}
	// Longer values first, so substrings are replaced cleanly.
	sort.Slice(kept, func(i, j int) bool { return len(kept[i]) > len(kept[j]) })
	return &Redactor{values: kept}
}

// Redact replaces all known values in s with ***.
func (r *Redactor) Redact(s string) string {
	for _, v := range r.values {
		s = strings.ReplaceAll(s, v, "***")
	}
	return s
}
