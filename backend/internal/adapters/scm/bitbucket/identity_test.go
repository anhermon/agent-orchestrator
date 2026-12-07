package bitbucket

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

func TestAuthenticatedIdentityMapsHumanUser(t *testing.T) {
	f, p := newFake(t, map[string]route{"/2.0/user": ok(`{"type":"user","nickname":" alice ","display_name":"Alice H","account_id":"acc-1","uuid":"{u-1}"}`)})
	got, err := p.AuthenticatedIdentity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != (ports.SCMIdentity{Login: "alice", Human: true}) {
		t.Fatalf("identity = %+v", got)
	}
	if !got.Authored("Alice") || got.Authored("ann") {
		t.Fatalf("Authored must match the PR author login case-insensitively: %+v", got)
	}
	req := f.request("/2.0/user")
	if req == nil || req.Method != http.MethodGet {
		t.Fatalf("request = %v", req)
	}
	if u, tok, ok := req.BasicAuth(); !ok || u != testUser || tok != testToken {
		t.Fatalf("basic auth = %q %v", u, ok)
	}
}

func TestAuthenticatedIdentityIsCached(t *testing.T) {
	var hits atomic.Int32
	p := newTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write([]byte(`{"type":"user","nickname":"alice"}`))
	}))
	for range 3 {
		if _, err := p.AuthenticatedIdentity(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("GET /user hit %d times, want 1", hits.Load())
	}
}

func TestAuthenticatedIdentityFallsBackToDisplayName(t *testing.T) {
	_, p := newFake(t, map[string]route{"/2.0/user": ok(`{"type":"user","display_name":"Alice H"}`)})
	got, err := p.AuthenticatedIdentity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got != (ports.SCMIdentity{Login: "Alice H", Human: true}) {
		t.Fatalf("identity = %+v", got)
	}
}

func TestAuthenticatedIdentityAppUserIsNotHuman(t *testing.T) {
	_, p := newFake(t, map[string]route{"/2.0/user": ok(`{"type":"app_user","nickname":"ci-bot"}`)})
	got, err := p.AuthenticatedIdentity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Human || got.Authored("ci-bot") {
		t.Fatalf("app user must not be human: %+v", got)
	}
}

func TestAuthenticatedIdentityEmptyUserIsNotHuman(t *testing.T) {
	_, p := newFake(t, map[string]route{"/2.0/user": ok(`{"type":"user"}`)})
	got, err := p.AuthenticatedIdentity(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.Human || got.Login != "" {
		t.Fatalf("identity = %+v", got)
	}
}

func TestAuthenticatedIdentityErrors(t *testing.T) {
	tests := []struct {
		name  string
		route route
		want  error
	}{
		{"401 is the no-usable-token path", route{status: http.StatusUnauthorized, body: `{"error":{"message":"bad"}}`}, ErrAuthFailed},
		{"403 is a missing scope", route{status: http.StatusForbidden, body: `{"error":{"message":"scope"}}`}, ports.ErrSCMForbidden},
		{"malformed body", ok(`not json`), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, p := newFake(t, map[string]route{"/2.0/user": tt.route})
			got, err := p.AuthenticatedIdentity(context.Background())
			if err == nil {
				t.Fatalf("expected error, got %+v", got)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if got != (ports.SCMIdentity{}) {
				t.Fatalf("identity on error = %+v", got)
			}
		})
	}
}

func TestAuthenticatedIdentityNoCredentials(t *testing.T) {
	p, err := NewProvider(ProviderOptions{Credentials: StaticCredentialSource{}, APIBase: "http://127.0.0.1:1/2.0"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.AuthenticatedIdentity(context.Background()); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err = %v, want ErrNoCredentials", err)
	}
}

func TestAuthenticatedIdentityRetriesAfterFailure(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	p := newTestProvider(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"type":"user","nickname":"alice"}`))
	}))
	if _, err := p.AuthenticatedIdentity(context.Background()); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("err = %v", err)
	}
	fail.Store(false)
	got, err := p.AuthenticatedIdentity(context.Background())
	if err != nil || got.Login != "alice" {
		t.Fatalf("after recovery: %+v %v", got, err)
	}
}
