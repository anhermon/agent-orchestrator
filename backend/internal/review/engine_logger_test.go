package review

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// failedLaunchWithLoggers drives a launch failure on an engine that holds an
// injected logger while a different logger is the process default, and returns
// both captures.
func failedLaunchWithLoggers(t *testing.T) (injected, fallback *captureHandler) {
	t.Helper()
	injected, fallback = &captureHandler{}, &captureHandler{}
	previous := slog.Default()
	slog.SetDefault(slog.New(fallback))
	t.Cleanup(func() { slog.SetDefault(previous) })

	ids := 0
	eng := New(Deps{
		Store:    &fakeStore{},
		Sessions: fakeSessions{rec: liveWorker(), ok: true},
		PRs:      prAt("sha1"),
		Projects: fakeProjects{},
		Launcher: &fakeLauncher{interfaceMode: domain.ReviewerInterfaceChat, spawnErr: errors.New("agent exploded")},
		Clock:    func() time.Time { return time.Unix(0, 0).UTC() },
		NewID:    func() string { ids++; return "id-" + string(rune('0'+ids)) },
		Logger:   slog.New(injected),
	})
	if _, err := trigger(context.Background(), eng, "mer-1", domain.ReviewerCodex, domain.AgentConfig{}); err == nil {
		t.Fatal("want a launch failure")
	}
	return injected, fallback
}

func TestEngineLogsRunFailureToItsInjectedLogger(t *testing.T) {
	injected, fallback := failedLaunchWithLoggers(t)

	attrs := injected.attrs("review run failed", slog.LevelWarn)
	if attrs == nil || !strings.Contains(attrs["err"], "agent exploded") || attrs["failure_reason"] != "launch_failed" {
		t.Fatalf("injected logger attrs = %v, want the cause and launch_failed at WARN", attrs)
	}
	if got := fallback.attrs("review run failed", slog.LevelWarn); got != nil {
		t.Fatalf("default logger also received the record: %v", got)
	}
}

func TestEngineLogsRunEndedToItsInjectedLogger(t *testing.T) {
	injected, fallback := failedLaunchWithLoggers(t)

	attrs := injected.attrs("review run ended", slog.LevelInfo)
	if attrs == nil || attrs["status"] != string(domain.ReviewRunFailed) || attrs["failure_reason"] != "launch_failed" {
		t.Fatalf("injected logger attrs = %v, want a failed run ended at INFO", attrs)
	}
	if got := fallback.attrs("review run ended", slog.LevelInfo); got != nil {
		t.Fatalf("default logger also received the record: %v", got)
	}
}
