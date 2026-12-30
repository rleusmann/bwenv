package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	// Act as a fake `bw serve` when started as a subprocess.
	if os.Getenv("BWENV_FAKE_BW") == "1" {
		runFakeBwServeProcess()
		return
	}
	os.Exit(m.Run())
}

// runFakeBwServeProcess emulates `bw serve --hostname H --port P` in the test binary.
func runFakeBwServeProcess() {
	var host, port string
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--hostname":
			i++
			host = args[i]
		case "--port":
			i++
			port = args[i]
		}
	}
	if host == "" || port == "" {
		fmt.Fprintln(os.Stderr, "fake bw: --hostname/--port missing")
		os.Exit(2)
	}
	// Simulate a readiness delay.
	time.Sleep(150 * time.Millisecond)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"template": map[string]any{"status": "locked"},
			},
		})
	})
	srv := &http.Server{Addr: host + ":" + port, Handler: mux, ReadHeaderTimeout: time.Second}
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, "fake bw:", err)
		os.Exit(1)
	}
}

func TestStartServeLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	s, err := StartServe(ctx, ServeOptions{
		BwPath: os.Args[0],
		Env:    append(os.Environ(), "BWENV_FAKE_BW=1"),
	})
	if err != nil {
		t.Fatalf("StartServe: %v", err)
	}
	defer func() { _ = s.Close() }()

	st, err := s.Client().Status(ctx)
	if err != nil {
		t.Fatalf("Status against started serve: %v", err)
	}
	if st != StatusLocked {
		t.Fatalf("Status = %q, want %q", st, StatusLocked)
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	// After Close, the server must no longer be reachable.
	if err := s.Client().HealthCheck(ctx); err == nil {
		t.Fatal("HealthCheck after Close: expected error, server is still running")
	}
}

func TestStartServeFailsWhenProcessDies(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := StartServe(ctx, ServeOptions{
		BwPath: "/usr/bin/false",
		Env:    os.Environ(),
	})
	if err == nil {
		t.Fatal("StartServe with a process that dies immediately: expected error, got nil")
	}
}
