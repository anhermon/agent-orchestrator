package bitbucket

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// AuthenticatedIdentity returns the account the configured API token belongs to
// (GET /2.0/user, which needs the read:user:bitbucket scope). Login is the same
// nickname-first name the PR author mapping uses, so ports.SCMIdentity.Authored
// matches the author of a pull request this account opened. A user of type
// "user" is human; "app_user" (an app/bot account) is not. Successful results
// are cached for the provider's lifetime; failures are not, so a fixed token is
// picked up on the next poll.
func (p *Provider) AuthenticatedIdentity(ctx context.Context) (ports.SCMIdentity, error) {
	p.identityMu.Lock()
	defer p.identityMu.Unlock()
	if p.identityResolved {
		return p.identity, nil
	}
	var user bbUser
	if _, err := p.client.do(ctx, http.MethodGet, "/user", nil, nil, &user); err != nil {
		return ports.SCMIdentity{}, fmt.Errorf("bitbucket scm: resolve authenticated user: %w", err)
	}
	login := strings.TrimSpace(user.login())
	p.identity = ports.SCMIdentity{
		Login: login,
		Human: login != "" && !user.isBot(),
	}
	p.identityResolved = true
	return p.identity, nil
}
