package domain

import (
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// RepositoryIdentity identifies a provider repository, including its entire namespace.
// Git transport remotes never implicitly authorize additional repositories.
type RepositoryIdentity struct {
	Provider string
	// Host includes an explicit port, matching the SCM provider authority.
	Host      string
	Namespace string
	Name      string
}

// RepositoryProvider follows the SCM dispatcher: recognized GitHub hosts use
// GitHub; other hosts use GitLab, including self-managed installations.
func RepositoryProvider(host string) string {
	if hostname, _, err := net.SplitHostPort(host); err == nil {
		host = hostname
	}
	if IsBitbucketCloudHost(host) {
		return "bitbucket"
	}
	host = strings.ToLower(host)
	if host == "github.com" || host == "www.github.com" || host == "api.github.com" || strings.HasSuffix(host, ".github.com") || strings.HasSuffix(host, ".ghe.io") {
		return "github"
	}
	return "gitlab"
}

// ParseRepositoryIdentity accepts repository URLs and Git SSH remotes, never PR URLs.
//
// It is deliberately stricter than the Bitbucket SCM adapter's ParseRepository:
// a query or fragment, and an scp-style remote without the "git@" user, are
// rejected here (the adapter tolerates and strips them). The identity authorizes
// repositories, so an ambiguous remote must not match one.
func ParseRepositoryIdentity(raw string) (RepositoryIdentity, error) {
	invalid := errors.New("expected a repository URL with host and full namespace/repository")
	if raw == "" || strings.TrimSpace(raw) != raw {
		return RepositoryIdentity{}, invalid
	}
	if strings.HasPrefix(raw, "git@") {
		host, path, ok := strings.Cut(strings.TrimPrefix(raw, "git@"), ":")
		if !ok {
			return RepositoryIdentity{}, invalid
		}
		raw = "ssh://git@" + host + "/" + path
	}
	u, err := url.Parse(raw)
	if err != nil {
		return RepositoryIdentity{}, invalid
	}
	if (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "ssh") || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.ContainsAny(u.Path, `\`) {
		return RepositoryIdentity{}, invalid
	}
	if strings.HasSuffix(u.Host, ":") {
		return RepositoryIdentity{}, invalid
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return RepositoryIdentity{}, invalid
		}
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/"), "/")
	if len(parts) < 2 {
		return RepositoryIdentity{}, invalid
	}
	parts[len(parts)-1] = strings.TrimSuffix(parts[len(parts)-1], ".git")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || part == "-" || strings.ContainsAny(part, " \t\r\n?#%") {
			return RepositoryIdentity{}, invalid
		}
	}
	provider := RepositoryProvider(u.Hostname())
	host := strings.ToLower(u.Host)
	if provider == "bitbucket" {
		// Bitbucket Cloud serves only the scheme's default port (altssh: 443),
		// which is dropped, and ssh.bitbucket.org and altssh.bitbucket.org are
		// aliases of bitbucket.org, so the host matches PR URLs and the SCM adapter.
		if !BitbucketCloudPortAllowed(u.Scheme, u.Hostname(), u.Port()) {
			return RepositoryIdentity{}, invalid
		}
		host = BitbucketCloudHost
	}
	if (provider == "github" || provider == "bitbucket") && len(parts) != 2 {
		return RepositoryIdentity{}, invalid
	}
	namespace, name := strings.Join(parts[:len(parts)-1], "/"), parts[len(parts)-1]
	if provider == "bitbucket" {
		// Bitbucket workspace and repository slugs are case-insensitive and the
		// adapter and PR URL parser lowercase them; match so aliases agree.
		namespace, name = strings.ToLower(namespace), strings.ToLower(name)
	}
	return RepositoryIdentity{Provider: provider, Host: host, Namespace: namespace, Name: name}, nil
}

// RepositoryKey names a repository the same way however its remote is
// written, as AO Cloud's repoKey does: https, http or SSH (also git@host:path),
// with or without a trailing / or .git, the host lower-cased without a port
// or a leading "www.", GitHub's SSH-over-HTTPS host ssh.github.com as
// github.com, then /namespace/name; the whole key lower-cased on GitHub,
// whose names ignore case. It is "" when raw is not a repository URL.
func RepositoryKey(raw string) string {
	id, err := ParseRepositoryIdentity(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	key := repositoryKeyHost(id.Host) + "/" + id.Namespace + "/" + id.Name
	if id.Provider == "github" {
		key = strings.ToLower(key)
	}
	return key
}

// repositoryKeyHost is a remote's host as every way of writing it names it.
func repositoryKeyHost(host string) string {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if host == "ssh.github.com" {
		host = "github.com"
	}
	return host
}

// ValidateCanonicalRepository keeps an explicitly selected upstream on the
// checkout's provider and host. Empty canonical identity preserves origin-only claims.
func (c ProjectConfig) ValidateCanonicalRepository(origin string) error {
	if c.CanonicalRepoURL == "" {
		return nil
	}
	upstream, err := ParseRepositoryIdentity(c.CanonicalRepoURL)
	canonicalURL, urlErr := url.Parse(c.CanonicalRepoURL)
	if err != nil || urlErr != nil || canonicalURL.Scheme != "https" || canonicalURL.User != nil {
		return errors.Errorf("canonicalRepoURL: use an HTTPS repository URL without credentials, query, or fragment")
	}
	checkout, err := ParseRepositoryIdentity(origin)
	if err != nil {
		return errors.Errorf("canonicalRepoURL: project must have a valid checkout origin repository")
	}
	if upstream.Provider != checkout.Provider || upstream.Host != checkout.Host {
		return errors.Errorf("canonicalRepoURL: upstream must use the checkout origin's provider and host (%s)", checkout.Host)
	}
	return nil
}
