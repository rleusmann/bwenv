// Package agent implements the bwenv agent (ssh-agent style): a
// long-lived process keeps the unlocked vault session in RAM and
// answers resolve requests over a Unix socket (0600).
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rleusmann/bwenv/internal/provider"
)

// OpenBackend opens the secret backend with the master password
// (in production: start bw serve and unlock it).
type OpenBackend func(ctx context.Context, password string) (provider.Provider, func(), error)

// request is a client request to the agent.
type request struct {
	Op       string               `json:"op"` // unlock|resolve|fetch_folder|status|lock|stop
	Password string               `json:"password,omitempty"`
	Refs     []provider.SecretRef `json:"refs,omitempty"`
	Folder   string               `json:"folder,omitempty"`
}

// response is the agent's reply.
type response struct {
	OK      bool              `json:"ok"`
	Error   string            `json:"error,omitempty"`
	Status  string            `json:"status,omitempty"`
	Secrets map[string]string `json:"secrets,omitempty"`
}

// Server holds the unlocked session and serves socket clients.
type Server struct {
	open OpenBackend
	ttl  time.Duration

	mu       sync.Mutex
	backend  provider.Provider
	cleanup  func()
	lastUse  time.Time
	listener net.Listener
	stopped  chan struct{}
	stopOnce sync.Once
}

// NewServer creates an agent server. ttl 0 = no auto-lock.
func NewServer(open OpenBackend, ttl time.Duration) *Server {
	return &Server{open: open, ttl: ttl, stopped: make(chan struct{})}
}

// Serve handles connections until Shutdown. Takes ownership of the listener.
func (s *Server) Serve(l net.Listener) error {
	s.mu.Lock()
	s.listener = l
	s.mu.Unlock()

	if s.ttl > 0 {
		go s.ttlLoop()
	}

	for {
		conn, err := l.Accept()
		if err != nil {
			select {
			case <-s.stopped:
				return nil
			default:
				return err
			}
		}
		go s.handleConn(conn)
	}
}

// Shutdown locks the vault and ends the accept loop.
func (s *Server) Shutdown() error {
	s.stopOnce.Do(func() {
		close(s.stopped)
		s.mu.Lock()
		s.lockLocked()
		l := s.listener
		s.mu.Unlock()
		if l != nil {
			_ = l.Close()
		}
	})
	return nil
}

// Done is closed as soon as the agent has stopped.
func (s *Server) Done() <-chan struct{} { return s.stopped }

func (s *Server) ttlLoop() {
	interval := s.ttl / 4
	if interval < 10*time.Millisecond {
		interval = 10 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopped:
			return
		case <-ticker.C:
			s.mu.Lock()
			if s.backend != nil && time.Since(s.lastUse) > s.ttl {
				s.lockLocked()
			}
			s.mu.Unlock()
		}
	}
}

// lockLocked locks the vault; s.mu must be held.
func (s *Server) lockLocked() {
	if s.cleanup != nil {
		s.cleanup()
	}
	s.backend = nil
	s.cleanup = nil
}

func (s *Server) handleConn(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	var req request
	if err := json.NewDecoder(conn).Decode(&req); err != nil {
		return
	}
	resp := s.handle(&req)
	_ = json.NewEncoder(conn).Encode(resp)
}

func (s *Server) handle(req *request) response {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	switch req.Op {
	case "status":
		s.mu.Lock()
		defer s.mu.Unlock()
		st := "locked"
		if s.backend != nil {
			st = "unlocked"
		}
		return response{OK: true, Status: st}

	case "unlock":
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.backend != nil {
			return response{OK: true, Status: "unlocked"}
		}
		backend, cleanup, err := s.open(ctx, req.Password)
		if err != nil {
			return response{OK: false, Error: err.Error()}
		}
		s.backend, s.cleanup, s.lastUse = backend, cleanup, time.Now()
		return response{OK: true, Status: "unlocked"}

	case "lock":
		s.mu.Lock()
		defer s.mu.Unlock()
		s.lockLocked()
		return response{OK: true, Status: "locked"}

	case "stop":
		go func() { _ = s.Shutdown() }()
		return response{OK: true}

	case "sync":
		backend, err := s.touch()
		if err != nil {
			return response{OK: false, Error: err.Error()}
		}
		syncer, ok := backend.(interface{ Sync(context.Context) error })
		if !ok {
			return response{OK: false, Error: "backend does not support sync"}
		}
		if err := syncer.Sync(ctx); err != nil {
			return response{OK: false, Error: err.Error()}
		}
		return response{OK: true}

	case "resolve", "fetch_folder":
		backend, err := s.touch()
		if err != nil {
			return response{OK: false, Error: err.Error()}
		}
		var secrets map[string]provider.Secret
		if req.Op == "resolve" {
			secrets, err = backend.Fetch(ctx, req.Refs)
		} else {
			ff, ok := backend.(interface {
				FetchFolder(context.Context, string) (map[string]provider.Secret, error)
			})
			if !ok {
				return response{OK: false, Error: "backend does not support folder resolution"}
			}
			secrets, err = ff.FetchFolder(ctx, req.Folder)
		}
		if err != nil {
			return response{OK: false, Error: err.Error()}
		}
		out := make(map[string]string, len(secrets))
		for k, v := range secrets {
			out[k] = v.Value
		}
		return response{OK: true, Secrets: out}

	default:
		return response{OK: false, Error: fmt.Sprintf("unknown op %q", req.Op)}
	}
}

// touch returns the backend and updates the idle timestamp.
func (s *Server) touch() (provider.Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.backend == nil {
		return nil, errors.New("vault is locked — run `bwenv unlock`")
	}
	s.lastUse = time.Now()
	return s.backend, nil
}

// Listen creates the Unix socket with a 0700 directory and 0600 socket,
// replacing stale socket files.
func Listen(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// If an old agent left the socket behind, check whether it is alive.
	if _, err := os.Stat(path); err == nil {
		conn, err := net.DialTimeout("unix", path, 500*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("agent is already running (%s)", path)
		}
		_ = os.Remove(path)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

// SocketPath returns the agent socket path: the BWENV_AGENT_SOCKET override,
// else $XDG_RUNTIME_DIR/bwenv/agent.sock, else ~/.bwenv/agent.sock.
func SocketPath() (string, error) {
	if p := os.Getenv("BWENV_AGENT_SOCKET"); p != "" {
		return p, nil
	}
	if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
		return filepath.Join(xdg, "bwenv", "agent.sock"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".bwenv", "agent.sock"), nil
}
