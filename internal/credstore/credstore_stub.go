//go:build !darwin || !cgo

package credstore

// stubStore is the implementation for platforms without Touch ID.
type stubStore struct{}

// New returns the platform-specific store.
func New() Store { return stubStore{} }

func (stubStore) Available() bool                 { return false }
func (stubStore) Enrolled() bool                  { return false }
func (stubStore) Enroll(string) error             { return ErrUnavailable }
func (stubStore) Retrieve(string) (string, error) { return "", ErrUnavailable }
func (stubStore) Erase() error                    { return ErrUnavailable }
