package ports

import (
	"context"
	"errors"
)

// ErrSCMUnauthorized reports that the provider rejected the stored credentials
// (HTTP 401), as opposed to ErrSCMForbidden where they are valid but lack access.
var ErrSCMUnauthorized = errors.New("scm: unauthorized")

// SCMMessageError carries the provider's own explanation next to the sentinel
// that classifies the failure, so a caller can show both.
type SCMMessageError struct {
	Kind    error
	Message string
}

// Error formats the sentinel followed by the provider message.
func (e *SCMMessageError) Error() string {
	if e.Message == "" {
		return e.Kind.Error()
	}
	return e.Kind.Error() + ": " + e.Message
}

// Unwrap exposes the sentinel to errors.Is.
func (e *SCMMessageError) Unwrap() error { return e.Kind }

// SCMPRCreateRequest opens a pull request from Head into Base. An empty Base
// means the repository's default branch.
type SCMPRCreateRequest struct {
	Repo  SCMRepo
	Head  string
	Base  string
	Title string
	Body  string
}

// SCMPRCreateResult identifies the pull request the provider created.
type SCMPRCreateResult struct {
	Number int
	URL    string
}

// SCMPRCreator opens pull requests through an SCM provider. ParseRepository
// says whether the provider owns a git remote URL, so a caller can pick the
// provider from a repository's origin.
type SCMPRCreator interface {
	ParseRepository(remote string) (SCMRepo, bool)
	CreatePullRequest(ctx context.Context, request SCMPRCreateRequest) (SCMPRCreateResult, error)
}
