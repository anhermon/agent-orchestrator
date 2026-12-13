package review

import (
	"context"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// ReviewInlineComment is one finding a reviewer anchors to a line of a file.
// Side is "RIGHT" (the new file, the default when empty) or "LEFT" (the old
// file, for a deleted line).
type ReviewInlineComment struct {
	Path string
	Line int
	Side string
	Body string
}

// PostReviewComments posts a reviewer's inline findings, then the optional
// summary as a top-level comment, on the PR of an active review run, and
// returns how many comments were posted. The PR comes from the run, never from
// the caller, so a reviewer cannot target another repository or pull request.
// Findings are posted one at a time; the first failure stops the batch and the
// error says how many were already posted. Findings go first so a provider
// that cannot anchor comments fails before anything is posted. Posted comments
// are not stored locally: the observer reads them back from the provider after
// the refresh requested here, which keeps one copy of each for the worker.
func (s *Service) PostReviewComments(ctx context.Context, workerID domain.SessionID, runID, summaryBody string, comments []ReviewInlineComment) (int, error) {
	if workerID == "" {
		return 0, errors.Errorf("%w: worker session id is required", ErrInvalid)
	}
	if runID == "" {
		return 0, errors.Errorf("%w: review run id is required", ErrInvalid)
	}
	summaryBody = strings.TrimSpace(summaryBody)
	if summaryBody == "" && len(comments) == 0 {
		return 0, errors.Errorf("%w: a summary or at least one inline comment is required", ErrInvalid)
	}
	for i, c := range comments {
		if err := validateInlineComment(c); err != nil {
			return 0, errors.Errorf("%w: comment %d: %w", ErrInvalid, i+1, err)
		}
	}
	if s.store == nil {
		return 0, errors.New("review service store is not configured")
	}
	run, ok, err := s.store.GetReviewRun(ctx, runID)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, errors.Errorf("%w: review run %q", ErrNotFound, runID)
	}
	if run.SessionID != workerID {
		return 0, errors.Errorf("%w: review run %q does not belong to worker %q", ErrInvalid, runID, workerID)
	}
	if run.Status != domain.ReviewRunLaunching && run.Status != domain.ReviewRunRunning {
		return 0, errors.Errorf("%w: review run %q is not running", ErrInvalid, runID)
	}
	if s.commenter == nil || (len(comments) > 0 && s.inlineCommenter == nil) {
		return 0, ErrInlineCommentsUnsupported
	}
	prs, err := s.store.ListPRsBySession(ctx, workerID)
	if err != nil {
		return 0, err
	}
	var pr domain.PullRequest
	found := false
	for _, candidate := range prs {
		if candidate.URL == run.PRURL {
			pr, found = candidate, true
			break
		}
	}
	if !found {
		return 0, errors.Errorf("%w: pull request of review run %q is not tracked for worker %q", ErrNotFound, runID, workerID)
	}
	ref, err := reviewRequestRef(pr)
	if err != nil {
		return 0, errors.Errorf("%w: %w", ErrInvalid, err)
	}

	total := len(comments)
	if summaryBody != "" {
		total++
	}
	posted := 0
	postErr := func(what string, err error) error {
		err = mapInlinePostError(err)
		if posted == 0 {
			return errors.Errorf("post %s: %w", what, err)
		}
		return errors.Errorf("post %s after %d of %d comments were already posted: %w", what, posted, total, err)
	}
	var failure error
	for _, c := range comments {
		if _, err := s.inlineCommenter.PostReviewComment(ctx, ports.SCMReviewCommentRequest{
			PR: ref, Body: c.Body, Path: c.Path, Line: c.Line, Side: c.Side,
		}); err != nil {
			failure = postErr(c.Path+":"+strconv.Itoa(c.Line), err)
			break
		}
		posted++
	}
	if failure == nil && summaryBody != "" {
		if _, err := s.commenter.PostComment(ctx, ports.SCMCommentRequest{PR: ref, Body: summaryBody}); err != nil {
			failure = postErr("summary", err)
		} else {
			posted++
		}
	}
	if posted > 0 && s.reviewRefresher != nil {
		s.reviewRefresher.RequestReviewRefresh(run.PRURL)
	}
	if failure != nil {
		return posted, failure
	}
	return posted, nil
}

func validateInlineComment(c ReviewInlineComment) error {
	if strings.TrimSpace(c.Body) == "" {
		return errors.New("body is required")
	}
	if strings.TrimSpace(c.Path) == "" {
		return errors.New("path is required")
	}
	if c.Line <= 0 {
		return errors.New("line must be greater than zero")
	}
	switch strings.ToUpper(strings.TrimSpace(c.Side)) {
	case "", "RIGHT", "LEFT":
		return nil
	default:
		return errors.Errorf("side must be RIGHT or LEFT, got %q", c.Side)
	}
}

// mapInlinePostError maps provider sentinels to the review service's.
func mapInlinePostError(err error) error {
	switch {
	case errors.Is(err, ports.ErrSCMUnsupported):
		return errors.Errorf("%w: %w", ErrInlineCommentsUnsupported, err)
	case errors.Is(err, ports.ErrSCMNotFound):
		return errors.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, ports.ErrSCMRejected), errors.Is(err, ports.ErrSCMForbidden):
		return errors.Errorf("%w: %w", ErrInvalid, err)
	default:
		return err
	}
}
