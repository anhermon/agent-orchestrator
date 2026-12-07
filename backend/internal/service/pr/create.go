package pr

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

var (
	// ErrCreateUnauthorized is the provider rejecting the stored credentials.
	ErrCreateUnauthorized = errors.New("pr: provider rejected the credentials")
	// ErrCreateForbidden is the credentials lacking access to open a pull request.
	ErrCreateForbidden = errors.New("pr: provider denied access")
)

// Creator is the controller-facing contract for opening a pull request. It is
// separate from ActionManager, which acts on already-tracked PRs.
type Creator interface {
	Create(ctx context.Context, request CreateRequest) (CreateResult, error)
}

// CreateRequest asks to open a pull request from Head into Base in the
// repository RepoURL (a git remote URL) names. An empty Base means the
// repository's default branch.
type CreateRequest struct {
	RepoURL string
	Head    string
	Base    string
	Title   string
	Body    string
}

// CreateResult identifies the pull request the provider created.
type CreateResult struct {
	Number int
	URL    string
}

// CreateService opens pull requests with the provider that owns the repository.
type CreateService struct {
	creators []ports.SCMPRCreator
}

var _ Creator = (*CreateService)(nil)

// NewCreateService builds a CreateService over the providers that can open
// pull requests; the first one whose ParseRepository accepts the URL is used.
func NewCreateService(creators ...ports.SCMPRCreator) *CreateService {
	return &CreateService{creators: creators}
}

// Create validates the request and opens the pull request.
func (s *CreateService) Create(ctx context.Context, request CreateRequest) (CreateResult, error) {
	repoURL := strings.TrimSpace(request.RepoURL)
	head := strings.TrimSpace(request.Head)
	if repoURL == "" || head == "" || strings.TrimSpace(request.Title) == "" {
		return CreateResult{}, fmt.Errorf("%w: repository URL, head branch and title are required", ErrInvalidPR)
	}
	for _, creator := range s.creators {
		repo, ok := creator.ParseRepository(repoURL)
		if !ok {
			continue
		}
		res, err := creator.CreatePullRequest(ctx, ports.SCMPRCreateRequest{
			Repo:  repo,
			Head:  head,
			Base:  strings.TrimSpace(request.Base),
			Title: request.Title,
			Body:  request.Body,
		})
		if err != nil {
			return CreateResult{}, mapCreateError(err)
		}
		return CreateResult{Number: res.Number, URL: res.URL}, nil
	}
	return CreateResult{}, &CreateUnsupportedError{Message: unsupportedCreateMessage(repoURL)}
}

// CreateUnsupportedError says why no provider can open a pull request for a
// repository, with advice the caller can act on. It matches ErrUnsupported.
type CreateUnsupportedError struct{ Message string }

// Error returns the advice.
func (e *CreateUnsupportedError) Error() string { return e.Message }

// Unwrap lets errors.Is match ErrUnsupported.
func (e *CreateUnsupportedError) Unwrap() error { return ErrUnsupported }

func unsupportedCreateMessage(repoURL string) string {
	identity, err := domain.ParseRepositoryIdentity(repoURL)
	if err != nil {
		return "cannot open pull requests for this repository: the origin remote is not a recognized repository URL"
	}
	switch domain.RepositoryProvider(identity.Host) {
	case "bitbucket":
		return "Bitbucket credentials are not configured for the daemon: set AO_BITBUCKET_USERNAME (the Atlassian account email) and AO_BITBUCKET_API_TOKEN, then restart the daemon"
	case "github":
		return "ao pr create does not open pull requests on GitHub: use gh pr create"
	default:
		return "ao pr create does not open pull requests on this provider: use gh or glab to open the pull request"
	}
}

func mapCreateError(err error) error {
	switch {
	case errors.Is(err, ports.ErrSCMUnauthorized):
		return fmt.Errorf("%w: %w", ErrCreateUnauthorized, err)
	case errors.Is(err, ports.ErrSCMForbidden):
		return fmt.Errorf("%w: %w", ErrCreateForbidden, err)
	case errors.Is(err, ports.ErrSCMNotFound):
		return fmt.Errorf("%w: %w", ErrPRNotFound, err)
	case errors.Is(err, ports.ErrSCMRejected):
		return fmt.Errorf("%w: %w", ErrPRRejected, err)
	default:
		return err
	}
}
