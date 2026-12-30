package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"

	"github.com/rleusmann/bwenv/internal/provider"
)

// Client speaks the agent protocol over the Unix socket.
// It implements provider.Provider and folder resolution, so the
// resolver can use it in place of the direct backend.
type Client struct {
	path string
}

var _ provider.Provider = (*Client)(nil)

// NewAgentClient creates a client for the socket at path.
func NewAgentClient(path string) *Client {
	return &Client{path: path}
}

func (c *Client) roundTrip(ctx context.Context, req *request) (*response, error) {
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "unix", c.path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(60 * time.Second))
	}

	// The master password deliberately travels to the agent over the 0600
	// Unix socket (plan §3.3) — never via CLI args, env, or the network.
	if err := json.NewEncoder(conn).Encode(req); err != nil { //nolint:gosec // G117: see comment above
		return nil, err
	}
	var resp response
	if err := json.NewDecoder(conn).Decode(&resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, errors.New(resp.Error)
	}
	return &resp, nil
}

// Available reports whether an agent answers at path.
func (c *Client) Available(ctx context.Context) bool {
	_, err := c.roundTrip(ctx, &request{Op: "status"})
	return err == nil
}

// Status returns locked|unlocked.
func (c *Client) Status(ctx context.Context) (string, error) {
	resp, err := c.roundTrip(ctx, &request{Op: "status"})
	if err != nil {
		return "", err
	}
	return resp.Status, nil
}

// Unlock unlocks the agent with the master password.
func (c *Client) Unlock(ctx context.Context, password string) error {
	_, err := c.roundTrip(ctx, &request{Op: "unlock", Password: password})
	return err
}

// Lock locks the agent immediately.
func (c *Client) Lock(ctx context.Context) error {
	_, err := c.roundTrip(ctx, &request{Op: "lock"})
	return err
}

// Sync makes the agent fetch the vault state from the server.
func (c *Client) Sync(ctx context.Context) error {
	_, err := c.roundTrip(ctx, &request{Op: "sync"})
	return err
}

// StopAgent terminates the agent process.
func (c *Client) StopAgent(ctx context.Context) error {
	_, err := c.roundTrip(ctx, &request{Op: "stop"})
	return err
}

// Fetch implements provider.Provider via the agent.
func (c *Client) Fetch(ctx context.Context, refs []provider.SecretRef) (map[string]provider.Secret, error) {
	resp, err := c.roundTrip(ctx, &request{Op: "resolve", Refs: refs})
	if err != nil {
		return nil, err
	}
	return toSecrets(resp.Secrets), nil
}

// FetchFolder implements bulk resolution via the agent.
func (c *Client) FetchFolder(ctx context.Context, folder string) (map[string]provider.Secret, error) {
	resp, err := c.roundTrip(ctx, &request{Op: "fetch_folder", Folder: folder})
	if err != nil {
		return nil, err
	}
	return toSecrets(resp.Secrets), nil
}

// HealthCheck implements provider.Provider.
func (c *Client) HealthCheck(ctx context.Context) error {
	_, err := c.roundTrip(ctx, &request{Op: "status"})
	return err
}

func toSecrets(m map[string]string) map[string]provider.Secret {
	out := make(map[string]provider.Secret, len(m))
	for k, v := range m {
		out[k] = provider.Secret{Value: v}
	}
	return out
}
