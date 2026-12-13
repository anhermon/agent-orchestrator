package lifecycle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/scm/bitbucket"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// TestBitbucketInlineReviewCommentReachesWorker follows an inline comment the
// native reviewer posted through the PR author's own account: the root
// comment must be injected into the worker, and the author's reply in that
// thread must not be, as for GitHub.
func TestBitbucketInlineReviewCommentReachesWorker(t *testing.T) {
	fixture, err := os.ReadFile("testdata/bitbucket_review_comments.json")
	if err != nil {
		t.Fatal(err)
	}
	const repoAPI = "/2.0/repositories/acme/widgets/pullrequests/7"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case repoAPI + "/comments":
			_, _ = w.Write(fixture)
		case repoAPI:
			_, _ = w.Write([]byte(`{"id":7,"state":"OPEN","participants":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	provider, err := bitbucket.NewProvider(bitbucket.ProviderOptions{
		Credentials: bitbucket.StaticCredentialSource{Username: "acme-dev", Token: "test-token"},
		APIBase:     srv.URL + "/2.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := ports.SCMPRRef{
		Repo:   ports.SCMRepo{Provider: "bitbucket", Owner: "acme", Name: "widgets", Repo: "acme/widgets"},
		Number: 7,
		URL:    "https://bitbucket.org/acme/widgets/pull-requests/7",
	}
	review, err := provider.FetchReviewThreads(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}

	// Persist the way the SCM observer does: one row per comment, carrying the
	// thread's file and line.
	var stored []domain.PullRequestComment
	for _, th := range review.Threads {
		for _, c := range th.Comments {
			stored = append(stored, domain.PullRequestComment{
				ThreadID: th.ID, ID: c.ID, Author: c.Author, File: th.Path, Line: th.Line,
				Body: c.Body, URL: c.URL, Resolved: th.Resolved, IsBot: c.IsBot, AutoInjectReview: true,
			})
		}
	}
	if len(stored) != 2 {
		t.Fatalf("stored comments = %d, want root and reply", len(stored))
	}

	m, st, msg := newManager()
	st.sessions["mer-1"] = working("mer-1")
	st.prs["mer-1"] = []domain.PullRequest{{URL: ref.URL, Number: 7, Author: "acme-dev"}}
	st.comments[ref.URL] = stored
	if err := m.ApplyPRObservation(ctx, "mer-1", ports.PRObservation{Fetched: true, URL: ref.URL, Review: domain.ReviewChangesRequest}); err != nil {
		t.Fatal(err)
	}
	if len(msg.msgs) != 1 {
		t.Fatalf("messages = %v, want one review nudge", msg.msgs)
	}
	got := msg.msgs[0]
	if !strings.Contains(got, "Guard against a nil widget here.") || !strings.Contains(got, "src/widget.go") || !strings.Contains(got, "42") {
		t.Fatalf("nudge does not carry the inline root comment with its path and line: %q", got)
	}
	if strings.Contains(got, "Fixed in the latest commit.") {
		t.Fatalf("nudge carries the PR author's own reply: %q", got)
	}
}
