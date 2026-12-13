package review

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

func TestTriggerLaunchFailureCarriesReasonAndCause(t *testing.T) {
	cause := &ports.ChatStartTimeoutError{Stage: "session/new", Timeout: time.Minute, Err: errors.New("deadline")}
	store := &fakeStore{}
	launcher := &fakeLauncher{interfaceMode: domain.ReviewerInterfaceChat, spawnErr: cause}
	eng := newEngineForTest(store, fakeSessions{rec: liveWorker(), ok: true}, prAt("sha1"), fakeProjects{}, launcher)

	_, err := trigger(context.Background(), eng, "mer-1", domain.ReviewerCodex, domain.AgentConfig{})
	if !errors.Is(err, ports.ErrChatStartTimeout) {
		t.Fatalf("err = %v, want it to keep matching ErrChatStartTimeout", err)
	}
	var launchErr *LaunchError
	if !errors.As(err, &launchErr) || launchErr.Reason != domain.ReviewFailureLaunchFailed {
		t.Fatalf("errors.As(*LaunchError) = %+v, want reason launch_failed", launchErr)
	}
	var timeout *ports.ChatStartTimeoutError
	if !errors.As(err, &timeout) || timeout.Stage != "session/new" {
		t.Fatalf("the typed cause must stay reachable, got %v", err)
	}
	if !strings.Contains(err.Error(), "launch_failed") || !strings.Contains(err.Error(), "session/new timed out") {
		t.Fatalf("message = %q, want the reason and the cause", err)
	}
}

type captureHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, r)
	return nil
}
func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

func (r *captureHandler) attrs(msg string, level slog.Level) map[string]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		if rec.Message != msg || rec.Level != level {
			continue
		}
		out := map[string]string{}
		rec.Attrs(func(a slog.Attr) bool { out[a.Key] = a.Value.String(); return true })
		return out
	}
	return nil
}

// A sweep can settle a queued run while Spawn is still waiting, so the
// trigger's own transition then moves nothing. The cause must still be logged.
func TestFailRunsLogsTheCauseWhenAnotherWriterAlreadyEndedTheRun(t *testing.T) {
	handler := &captureHandler{}
	previous := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(previous) })

	run := domain.ReviewRun{ID: "run-1", SessionID: "mer-1", Status: domain.ReviewRunFailed}
	store := &fakeStore{runs: []domain.ReviewRun{run}}
	eng := newEngineForTest(store, fakeSessions{}, fakePRs{}, fakeProjects{}, &fakeLauncher{})
	cause := &ports.ChatStartTimeoutError{Stage: "session/new", Timeout: time.Minute, Err: errors.New("deadline")}

	if err := eng.failRuns(context.Background(), []domain.ReviewRun{{ID: "run-1", SessionID: "mer-1", Status: domain.ReviewRunQueued}}, domain.ReviewFailureLaunchFailed, cause); err != nil {
		t.Fatalf("failRuns: %v", err)
	}
	attrs := handler.attrs("review run failed", slog.LevelWarn)
	if attrs == nil {
		t.Fatal("no WARN \"review run failed\" was logged")
	}
	if attrs["run"] != "run-1" || attrs["stage"] != "session/new" || !strings.Contains(attrs["err"], "timed out") {
		t.Fatalf("attrs = %v, want run, stage and cause", attrs)
	}
}

func TestTriggerLaunchFailureLogsTheCauseAtWarn(t *testing.T) {
	handler := &captureHandler{}
	previous := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(previous) })

	launcher := &fakeLauncher{interfaceMode: domain.ReviewerInterfaceChat, spawnErr: errors.New("agent exploded")}
	eng := newEngineForTest(&fakeStore{}, fakeSessions{rec: liveWorker(), ok: true}, prAt("sha1"), fakeProjects{}, launcher)
	if _, err := trigger(context.Background(), eng, "mer-1", domain.ReviewerCodex, domain.AgentConfig{}); err == nil {
		t.Fatal("want a launch failure")
	}
	attrs := handler.attrs("review run failed", slog.LevelWarn)
	if attrs == nil || !strings.Contains(attrs["err"], "agent exploded") || attrs["failure_reason"] != "launch_failed" {
		t.Fatalf("attrs = %v, want the cause and launch_failed at WARN", attrs)
	}
}
