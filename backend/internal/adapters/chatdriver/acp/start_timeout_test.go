package acp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

func TestNormalizeACPHandshakeErrorNamesTheStageAndTimeout(t *testing.T) {
	agentDeadline := &acpsdk.RequestError{
		Code: -32603, Message: "Internal error",
		Data: map[string]any{"error": "context deadline exceeded"},
	}
	tests := []struct {
		name        string
		err         error
		wantTimeout bool
	}{
		{"local deadline", context.DeadlineExceeded, true},
		{"wrapped local deadline", fmt.Errorf("rpc: %w", context.DeadlineExceeded), true},
		{"agent reports deadline", agentDeadline, true},
		{"wrapped agent deadline", fmt.Errorf("relay: %w", agentDeadline), true},
		{"other internal error", &acpsdk.RequestError{Code: -32603, Message: "Internal error", Data: map[string]any{"error": "boom"}}, false},
		{"plain error", errors.New("boom"), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := normalizeACPHandshakeError("session/new", time.Minute, tc.err)
			if got := errors.Is(err, ports.ErrChatStartTimeout); got != tc.wantTimeout {
				t.Fatalf("errors.Is(ErrChatStartTimeout) = %v, want %v (err = %v)", got, tc.wantTimeout, err)
			}
			if !tc.wantTimeout {
				return
			}
			var timeout *ports.ChatStartTimeoutError
			if !errors.As(err, &timeout) || timeout.Stage != "session/new" || timeout.Timeout != time.Minute {
				t.Fatalf("errors.As = %+v, want stage session/new and 1m0s", timeout)
			}
			if want := "ACP session/new timed out after 1m0s waiting for the agent to start"; !strings.Contains(err.Error(), want) {
				t.Fatalf("message = %q, want it to contain %q", err.Error(), want)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("the underlying cause must stay reachable: %v", err)
			}
		})
	}
}

func TestHandshakeTimeoutFromEnv(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		want     time.Duration
		wantWarn bool
	}{
		{"unset keeps the default", "", defaultHandshakeTimeout, false},
		{"go duration", "2m", 2 * time.Minute, false},
		{"whole seconds", "90", 90 * time.Second, false},
		{"padded", " 30s ", 30 * time.Second, false},
		{"zero falls back", "0", defaultHandshakeTimeout, true},
		{"negative falls back", "-5s", defaultHandshakeTimeout, true},
		{"garbage falls back", "soon", defaultHandshakeTimeout, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logs strings.Builder
			log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			getenv := func(key string) string {
				if key != HandshakeTimeoutEnv {
					t.Fatalf("read unexpected variable %q", key)
				}
				return tc.value
			}
			if got := handshakeTimeoutFromEnv(getenv, log); got != tc.want {
				t.Fatalf("timeout = %v, want %v", got, tc.want)
			}
			if warned := strings.Contains(logs.String(), "level=WARN"); warned != tc.wantWarn {
				t.Fatalf("warned = %v, want %v (logs: %s)", warned, tc.wantWarn, logs.String())
			}
		})
	}
}

func TestStartReportsASessionNewTimeout(t *testing.T) {
	agent := &fakeAgent{newSessionHold: make(chan struct{})}
	t.Cleanup(func() { close(agent.newSessionHold) })
	driver := New(Config{
		Harness:      domain.HarnessPi,
		Capabilities: ports.ChatCapabilities{ports.ChatCapabilityStreaming: true},
		Probe:        func(context.Context) error { return nil },
		Launch:       func(context.Context, LaunchConfig) (Launch, error) { return Launch{Command: "fake"}, nil },
	}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	driver.handshakeTimeout = 100 * time.Millisecond
	driver.useTestProcess(fakeSpawn(agent))

	_, err := driver.Start(context.Background(), ports.ChatStartConfig{WorkspacePath: t.TempDir()})
	var timeout *ports.ChatStartTimeoutError
	if !errors.Is(err, ports.ErrChatStartTimeout) || !errors.As(err, &timeout) {
		t.Fatalf("err = %v, want a start timeout", err)
	}
	if timeout.Stage != "session/new" || timeout.Timeout != 100*time.Millisecond {
		t.Fatalf("timeout = %+v, want stage session/new after 100ms", timeout)
	}
}
