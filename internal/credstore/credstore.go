// Package credstore stores the opt-in Touch ID unlock credential
// (the master password) in the macOS keychain, gated by a biometric
// check (plan §5.2).
//
// Deviation from the plan (documented): Secure-Enclave-gated keychain
// items (kSecUseDataProtectionKeychain + SecAccessControl) require a
// binary signed with entitlements. For an unsigned CLI, the darwin
// implementation instead uses a LocalAuthentication gate (in-process
// Touch ID check) before accessing an item in the login keychain.
// Signed builds can upgrade to SEP gating later.
package credstore

import "errors"

// ErrNotEnrolled: no credential has been stored yet.
var ErrNotEnrolled = errors.New("no Touch ID credential stored — run `bwenv unlock --enroll-touchid`")

// ErrUnavailable: platform without Touch ID support (e.g. Linux, CGO off).
var ErrUnavailable = errors.New("this platform does not support Touch ID")

// Store manages the unlock credential.
type Store interface {
	// Available reports whether Touch ID can be used on this platform.
	Available() bool
	// Enrolled reports whether a credential is stored.
	Enrolled() bool
	// Enroll stores the credential (triggers a biometric check).
	Enroll(secret string) error
	// Retrieve returns the credential after a successful biometric
	// check; reason is shown in the Touch ID dialog.
	Retrieve(reason string) (string, error)
	// Erase removes the credential.
	Erase() error
}
