package review

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

const inlinePRURL = "https://bitbucket.org/acme/widgets/pull-requests/7"

type fakeCommenter struct {
	topLevel []ports.SCMCommentRequest
	inline   []ports.SCMReviewCommentRequest
	// failInlineAt fails the inline post with this zero-based index.
	failInlineAt int
	failErr      error
}

func (f *fakeCommenter) PostComment(_ context.Context, request ports.SCMCommentRequest) (ports.SCMCommentResult, error) {
	f.topLevel = append(f.topLevel, request)
	return ports.SCMCommentResult{ID: "top"}, nil
}

func (f *fakeCommenter) PostReviewComment(_ context.Context, request ports.SCMReviewCommentRequest) (ports.SCMCommentResult, error) {
	index := len(f.inline)
	f.inline = append(f.inline, request)
	if f.failErr != nil && index == f.failInlineAt {
		return ports.SCMCommentResult{}, f.failErr
	}
	return ports.SCMCommentResult{ID: "inline"}, nil
}

// summaryOnlyCommenter implements the top-level commenter but not inline.
type summaryOnlyCommenter struct{ fakeCommenter }

func inlineStore(status domain.ReviewRunStatus) *fakeStore {
	return &fakeStore{
		ok:  true,
		run: domain.ReviewRun{ID: "run-1", SessionID: "mer-1", PRURL: inlinePRURL, Status: status},
		prs: []domain.PullRequest{{URL: inlinePRURL, Number: 7, Provider: "bitbucket", Repo: "acme/widgets"}},
	}
}

func inlineFindings() []ReviewInlineComment {
	return []ReviewInlineComment{
		{Path: "a.go", Line: 3, Body: "one"},
		{Path: "b.go", Line: 9, Side: "LEFT", Body: "two"},
		{Path: "c.go", Line: 1, Body: "three"},
	}
}

func TestPostReviewCommentsPostsSummaryAndFindingsThenRefreshes(t *testing.T) {
	st := inlineStore(domain.ReviewRunRunning)
	commenter := &fakeCommenter{}
	refresher := &recordingReviewRefresher{}
	svc := New(nil, st, WithReviewCommenter(commenter, commenter), WithThreadRefresher(refresher))

	posted, err := svc.PostReviewComments(context.Background(), "mer-1", "run-1", "summary", inlineFindings())
	if err != nil {
		t.Fatal(err)
	}
	if posted != 4 {
		t.Fatalf("posted = %d, want 4 (summary + 3 findings)", posted)
	}
	if len(commenter.topLevel) != 1 || commenter.topLevel[0].Body != "summary" || commenter.topLevel[0].ThreadID != "" {
		t.Fatalf("summary = %#v", commenter.topLevel)
	}
	if len(commenter.inline) != 3 || commenter.inline[1].Side != "LEFT" || commenter.inline[1].Path != "b.go" || commenter.inline[1].Line != 9 {
		t.Fatalf("inline = %#v", commenter.inline)
	}
	ref := commenter.inline[0].PR
	if ref.Number != 7 || ref.Repo.Provider != "bitbucket" || ref.Repo.Owner != "acme" || ref.Repo.Name != "widgets" {
		t.Fatalf("pr ref = %#v", ref)
	}
	if len(refresher.prURLs) != 1 || refresher.prURLs[0] != inlinePRURL {
		t.Fatalf("refreshes = %#v", refresher.prURLs)
	}
}

func TestPostReviewCommentsTakesPRFromRunOnly(t *testing.T) {
	st := inlineStore(domain.ReviewRunLaunching)
	// A second PR of the worker must never be reachable: the run names one PR.
	st.prs = append(st.prs, domain.PullRequest{URL: "https://bitbucket.org/acme/other/pull-requests/99", Number: 99, Provider: "bitbucket", Repo: "acme/other"})
	commenter := &fakeCommenter{}
	svc := New(nil, st, WithReviewCommenter(commenter, commenter))

	if _, err := svc.PostReviewComments(context.Background(), "mer-1", "run-1", "", inlineFindings()[:1]); err != nil {
		t.Fatal(err)
	}
	if got := commenter.inline[0].PR; got.Number != 7 || got.Repo.Name != "widgets" {
		t.Fatalf("posted to %#v, want the run's PR", got)
	}
}

func TestPostReviewCommentsRejectsRuns(t *testing.T) {
	cases := []struct {
		name   string
		store  *fakeStore
		worker domain.SessionID
		runID  string
		want   error
	}{
		{"unknown run", inlineStore(domain.ReviewRunRunning), "mer-1", "nope", ErrNotFound},
		{"wrong worker", inlineStore(domain.ReviewRunRunning), "mer-2", "run-1", ErrInvalid},
		{"completed run", inlineStore(domain.ReviewRunCompleted), "mer-1", "run-1", ErrInvalid},
		{"cancelled run", inlineStore(domain.ReviewRunCancelled), "mer-1", "run-1", ErrInvalid},
		{"missing run id", inlineStore(domain.ReviewRunRunning), "mer-1", "", ErrInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			commenter := &fakeCommenter{}
			svc := New(nil, tc.store, WithReviewCommenter(commenter, commenter))
			_, err := svc.PostReviewComments(context.Background(), tc.worker, tc.runID, "s", inlineFindings())
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if len(commenter.topLevel)+len(commenter.inline) != 0 {
				t.Fatalf("posted despite rejection: %#v %#v", commenter.topLevel, commenter.inline)
			}
		})
	}
}

func TestPostReviewCommentsValidatesInput(t *testing.T) {
	cases := map[string]struct {
		summary  string
		comments []ReviewInlineComment
	}{
		"nothing to post": {},
		"empty body":      {comments: []ReviewInlineComment{{Path: "a.go", Line: 1, Body: " "}}},
		"empty path":      {comments: []ReviewInlineComment{{Line: 1, Body: "x"}}},
		"zero line":       {comments: []ReviewInlineComment{{Path: "a.go", Body: "x"}}},
		"bad side":        {comments: []ReviewInlineComment{{Path: "a.go", Line: 1, Side: "UP", Body: "x"}}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			commenter := &fakeCommenter{}
			svc := New(nil, inlineStore(domain.ReviewRunRunning), WithReviewCommenter(commenter, commenter))
			if _, err := svc.PostReviewComments(context.Background(), "mer-1", "run-1", tc.summary, tc.comments); !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if len(commenter.topLevel)+len(commenter.inline) != 0 {
				t.Fatal("posted despite invalid input")
			}
		})
	}
}

func TestPostReviewCommentsStopsAtFirstFailureAndReportsCount(t *testing.T) {
	commenter := &fakeCommenter{failInlineAt: 1, failErr: errors.New("boom")}
	refresher := &recordingReviewRefresher{}
	svc := New(nil, inlineStore(domain.ReviewRunRunning), WithReviewCommenter(commenter, commenter), WithThreadRefresher(refresher))

	posted, err := svc.PostReviewComments(context.Background(), "mer-1", "run-1", "summary", inlineFindings())
	if err == nil {
		t.Fatal("want error")
	}
	if posted != 1 {
		t.Fatalf("posted = %d, want 1 (first finding)", posted)
	}
	if len(commenter.topLevel) != 0 {
		t.Fatal("summary posted after a failed finding")
	}
	if !strings.Contains(err.Error(), "1 of 4") || !strings.Contains(err.Error(), "b.go:9") {
		t.Fatalf("err = %v, want already-posted count and failing anchor", err)
	}
	if len(commenter.inline) != 2 {
		t.Fatalf("inline posts = %d, want 2 (third never attempted)", len(commenter.inline))
	}
	// What was posted must still reach the worker.
	if len(refresher.prURLs) != 1 {
		t.Fatalf("refreshes = %#v, want one after a partial post", refresher.prURLs)
	}
}

func TestPostReviewCommentsMapsProviderErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"unsupported", ports.ErrSCMUnsupported, ErrInlineCommentsUnsupported},
		{"rejected", ports.ErrSCMRejected, ErrInvalid},
		{"not found", ports.ErrSCMNotFound, ErrNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			commenter := &fakeCommenter{failInlineAt: 0, failErr: tc.err}
			svc := New(nil, inlineStore(domain.ReviewRunRunning), WithReviewCommenter(commenter, commenter))
			if _, err := svc.PostReviewComments(context.Background(), "mer-1", "run-1", "", inlineFindings()[:1]); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestPostReviewCommentsWithoutInlineSupport(t *testing.T) {
	commenter := &summaryOnlyCommenter{}
	svc := New(nil, inlineStore(domain.ReviewRunRunning), WithReviewCommenter(commenter, nil))
	if _, err := svc.PostReviewComments(context.Background(), "mer-1", "run-1", "s", inlineFindings()); !errors.Is(err, ErrInlineCommentsUnsupported) {
		t.Fatalf("err = %v, want ErrInlineCommentsUnsupported", err)
	}
	if len(commenter.topLevel) != 0 {
		t.Fatal("summary posted although findings cannot be")
	}
	unwired := New(nil, inlineStore(domain.ReviewRunRunning))
	if _, err := unwired.PostReviewComments(context.Background(), "mer-1", "run-1", "s", inlineFindings()); !errors.Is(err, ErrInlineCommentsUnsupported) {
		t.Fatalf("unwired err = %v, want ErrInlineCommentsUnsupported", err)
	}
}
