package bitbucket

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/scm/multi"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	scmobserve "github.com/aoagents/agent-orchestrator/backend/internal/observe/scm"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// discoveryStore is the minimum observer store for one session in one project.
type discoveryStore struct {
	mu       sync.Mutex
	sessions []domain.SessionRecord
	projects map[string]domain.ProjectRecord
	written  []domain.PullRequest
}

func (s *discoveryStore) ListAllSessions(context.Context) ([]domain.SessionRecord, error) {
	return s.sessions, nil
}

func (s *discoveryStore) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	p, ok := s.projects[id]
	return p, ok, nil
}

func (s *discoveryStore) UpsertProject(context.Context, domain.ProjectRecord) error { return nil }

func (s *discoveryStore) ListWorkspaceRepos(context.Context, string) ([]domain.WorkspaceRepoRecord, error) {
	return nil, nil
}

func (s *discoveryStore) ListPRsBySession(context.Context, domain.SessionID) ([]domain.PullRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]domain.PullRequest(nil), s.written...), nil
}

func (s *discoveryStore) ListChecks(context.Context, string) ([]domain.PullRequestCheck, error) {
	return nil, nil
}

func (s *discoveryStore) PRDetailsUpdatedAt(context.Context, string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

func (s *discoveryStore) WriteSCMObservation(_ context.Context, pr domain.PullRequest, _ []domain.PullRequestCheck, _ []domain.PullRequestReview, _ []domain.PullRequestReviewThread, _ []domain.PullRequestComment, _ ports.ReviewWriteMode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.written = append(s.written, pr)
	return nil
}

func (s *discoveryStore) FindPR(_ context.Context, want domain.PullRequest) (domain.PullRequest, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, pr := range s.written {
		if pr.URL == want.URL || (want.ProviderID != "" && pr.ProviderID == want.ProviderID) {
			return pr, true, nil
		}
	}
	return domain.PullRequest{}, false, nil
}

func (s *discoveryStore) RecordRepositoryRename(context.Context, domain.RepositoryRename) error {
	return nil
}

type discoveryLifecycle struct{}

func (discoveryLifecycle) ApplySCMObservation(context.Context, domain.SessionID, ports.SCMObservation) error {
	return nil
}

// discoveryRoutes serves PR 7 (author "ann", source branch feature/x) as the only
// PR of acme/repo, plus its detail, diffstat and statuses.
func discoveryRoutes(t *testing.T, user route) map[string]route {
	t.Helper()
	pr := fixture(t, "pr_detail_open_approved.json")
	return map[string]route{
		"/2.0/user":                           user,
		repoPath + "/pullrequests":            ok(`{"values":[` + pr + `]}`),
		repoPath + "/pullrequests/7":          ok(pr),
		repoPath + "/pullrequests/7/diffstat": ok(fixture(t, "diffstat_clean.json")),
		repoPath + "/commit/" + strings.Repeat("a", 40) + "/statuses": ok(fixture(t, "statuses_guard.json")),
	}
}

func pollBitbucketDiscovery(t *testing.T, routes map[string]route, branch string) (*discoveryStore, *fakeBitbucket) {
	t.Helper()
	f, p := newFake(t, routes)
	store := &discoveryStore{
		sessions: []domain.SessionRecord{{ID: "s-1", ProjectID: "proj", Metadata: domain.SessionMetadata{Branch: branch}}},
		projects: map[string]domain.ProjectRecord{"proj": {ID: "proj", RepoOriginURL: "git@bitbucket.org:acme/repo.git"}},
	}
	// The multi provider is what the daemon wires, so this exercises the
	// "provider does not implement AuthenticatedIdentity" path end to end.
	mp := multi.New(multi.NamedProvider{Key: "bitbucket", Provider: p})
	obs := scmobserve.New(mp, store, discoveryLifecycle{}, scmobserve.Config{
		Tick:                   time.Hour,
		Logger:                 slog.New(slog.NewTextHandler(io.Discard, nil)),
		ScopedIdentityResolver: mp,
	})
	if err := obs.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	return store, f
}

func TestDiscoveryLinksOpenPRBySessionSourceBranch(t *testing.T) {
	store, f := pollBitbucketDiscovery(t, discoveryRoutes(t, ok(`{"type":"user","nickname":"ann"}`)), "feature/x")
	if f.request("/2.0/user") == nil {
		t.Fatal("the observer never resolved the authenticated identity")
	}
	if len(store.written) == 0 {
		t.Fatal("open PR on the session's source branch was not linked")
	}
	got := store.written[0]
	if got.SessionID != "s-1" || got.Number != 7 || got.URL != "https://bitbucket.org/acme/repo/pull-requests/7" {
		t.Fatalf("linked PR = %+v", got)
	}
}

func TestDiscoverySkipsOtherBranchAndOtherAuthor(t *testing.T) {
	tests := []struct {
		name   string
		user   route
		branch string
	}{
		{"session on another branch", ok(`{"type":"user","nickname":"ann"}`), "feature/y"},
		{"PR opened by another account", ok(`{"type":"user","nickname":"bob"}`), "feature/x"},
		{"bot account", ok(`{"type":"app_user","nickname":"ann"}`), "feature/x"},
		{"401 disables discovery for the scope", route{status: http.StatusUnauthorized, body: `{}`}, "feature/x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store, _ := pollBitbucketDiscovery(t, discoveryRoutes(t, tt.user), tt.branch)
			if len(store.written) != 0 {
				t.Fatalf("PR must not be linked: %+v", store.written)
			}
		})
	}
}

func TestMultiProviderResolvesBitbucketIdentity(t *testing.T) {
	_, p := newFake(t, map[string]route{"/2.0/user": ok(`{"type":"user","nickname":"ann"}`)})
	mp := multi.New(multi.NamedProvider{Key: "bitbucket", Provider: p})
	got, err := mp.AuthenticatedIdentityForProvider(context.Background(), "bitbucket", "bitbucket.org")
	if err != nil || got.Login != "ann" || !got.Human {
		t.Fatalf("identity = %+v, err = %v", got, err)
	}
	_, p401 := newFake(t, map[string]route{"/2.0/user": {status: http.StatusUnauthorized, body: `{}`}})
	mp = multi.New(multi.NamedProvider{Key: "bitbucket", Provider: p401})
	if _, err := mp.AuthenticatedIdentityForProvider(context.Background(), "bitbucket", "bitbucket.org"); !errors.Is(err, ErrAuthFailed) {
		t.Fatalf("err = %v, want ErrAuthFailed", err)
	}
}
