package pr

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/scm/bitbucket"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

type fakePRCreator struct {
	host    string
	gotReq  ports.SCMPRCreateRequest
	calls   int
	result  ports.SCMPRCreateResult
	callErr error
}

func (f *fakePRCreator) ParseRepository(remote string) (ports.SCMRepo, bool) {
	if !strings.Contains(remote, f.host) {
		return ports.SCMRepo{}, false
	}
	return ports.SCMRepo{Provider: "fake", Host: f.host, Owner: "acme", Name: "widgets"}, true
}

func (f *fakePRCreator) CreatePullRequest(_ context.Context, req ports.SCMPRCreateRequest) (ports.SCMPRCreateResult, error) {
	f.calls++
	f.gotReq = req
	return f.result, f.callErr
}

func validCreate() CreateRequest {
	return CreateRequest{RepoURL: "git@bitbucket.org:acme/widgets.git", Head: "feature/x", Base: "main", Title: "t", Body: "b"}
}

func TestCreateDispatchesToMatchingProvider(t *testing.T) {
	other := &fakePRCreator{host: "example.com"}
	bb := &fakePRCreator{host: "bitbucket.org", result: ports.SCMPRCreateResult{Number: 9, URL: "https://bitbucket.org/acme/widgets/pull-requests/9"}}
	res, err := NewCreateService(other, bb).Create(context.Background(), validCreate())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if res.Number != 9 || res.URL != bb.result.URL {
		t.Fatalf("result = %+v", res)
	}
	if other.calls != 0 || bb.calls != 1 {
		t.Fatalf("calls other=%d bb=%d, want 0/1", other.calls, bb.calls)
	}
	if got := bb.gotReq; got.Head != "feature/x" || got.Base != "main" || got.Title != "t" || got.Body != "b" || got.Repo.Owner != "acme" {
		t.Fatalf("provider request = %+v", got)
	}
}

// bitbucketParsing routes with the real Bitbucket adapter's ParseRepository and
// records the create call, so the origin forms git can produce are covered.
type bitbucketParsing struct {
	*fakePRCreator
	provider *bitbucket.Provider
}

func (b bitbucketParsing) ParseRepository(remote string) (ports.SCMRepo, bool) {
	return b.provider.ParseRepository(remote)
}

func TestCreateDispatchesRewrittenBitbucketOrigins(t *testing.T) {
	provider, err := bitbucket.NewProvider(bitbucket.ProviderOptions{
		Credentials: bitbucket.StaticCredentialSource{Username: "u", Token: "t"},
		UserAgent:   "ao-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, origin := range []string{
		"git@bitbucket.org:acme/widgets.git",
		"ssh://git@ssh.bitbucket.org/acme/widgets.git",
		"ssh://git@altssh.bitbucket.org:443/acme/widgets.git",
		"https://bitbucket.org/acme/widgets",
	} {
		fake := &fakePRCreator{result: ports.SCMPRCreateResult{Number: 1, URL: "https://bitbucket.org/acme/widgets/pull-requests/1"}}
		req := validCreate()
		req.RepoURL = origin
		if _, err := NewCreateService(bitbucketParsing{fake, provider}).Create(context.Background(), req); err != nil {
			t.Fatalf("%s: %v", origin, err)
		}
		if fake.calls != 1 || fake.gotReq.Repo.Host != "bitbucket.org" || fake.gotReq.Repo.Repo != "acme/widgets" {
			t.Fatalf("%s: calls=%d repo=%+v", origin, fake.calls, fake.gotReq.Repo)
		}
	}
	for _, origin := range []string{"https://gitlab.com/acme/widgets.git", "ssh://git@git.example.com/acme/widgets.git"} {
		fake := &fakePRCreator{}
		req := validCreate()
		req.RepoURL = origin
		_, err := NewCreateService(bitbucketParsing{fake, provider}).Create(context.Background(), req)
		if !errors.Is(err, ErrUnsupported) || fake.calls != 0 {
			t.Fatalf("%s: err=%v calls=%d, want unsupported and no call", origin, err, fake.calls)
		}
	}
}

func TestCreateRejectsInvalidAndUnsupported(t *testing.T) {
	svc := NewCreateService(&fakePRCreator{host: "bitbucket.org"})
	for name, mutate := range map[string]func(*CreateRequest){
		"no repo":  func(r *CreateRequest) { r.RepoURL = " " },
		"no head":  func(r *CreateRequest) { r.Head = "" },
		"no title": func(r *CreateRequest) { r.Title = "  " },
	} {
		req := validCreate()
		mutate(&req)
		if _, err := svc.Create(context.Background(), req); !errors.Is(err, ErrInvalidPR) {
			t.Errorf("%s: err = %v, want ErrInvalidPR", name, err)
		}
	}
	req := validCreate()
	req.RepoURL = "git@github.com:acme/widgets.git"
	if _, err := svc.Create(context.Background(), req); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unknown host: err = %v, want ErrUnsupported", err)
	}
	if _, err := NewCreateService().Create(context.Background(), validCreate()); !errors.Is(err, ErrUnsupported) {
		t.Errorf("no providers: err = %v, want ErrUnsupported", err)
	}
}

func TestCreateMapsProviderErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		provider error
		want     error
	}{
		"unauthorized": {&ports.SCMMessageError{Kind: ports.ErrSCMUnauthorized, Message: "bad token"}, ErrCreateUnauthorized},
		"forbidden":    {&ports.SCMMessageError{Kind: ports.ErrSCMForbidden, Message: "no scope"}, ErrCreateForbidden},
		"rejected":     {&ports.SCMMessageError{Kind: ports.ErrSCMRejected, Message: "no changes"}, ErrPRRejected},
		"not found":    {&ports.SCMMessageError{Kind: ports.ErrSCMNotFound, Message: "no repo"}, ErrPRNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			svc := NewCreateService(&fakePRCreator{host: "bitbucket.org", callErr: tc.provider})
			_, err := svc.Create(context.Background(), validCreate())
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			var msg *ports.SCMMessageError
			if !errors.As(err, &msg) {
				t.Fatalf("provider message lost: %v", err)
			}
		})
	}
	svc := NewCreateService(&fakePRCreator{host: "bitbucket.org", callErr: errors.New("boom")})
	if _, err := svc.Create(context.Background(), validCreate()); err == nil || errors.Is(err, ErrPRRejected) {
		t.Fatalf("plain error should pass through, got %v", err)
	}
}

func TestCreateUnsupportedMessagesAdviseByProvider(t *testing.T) {
	for name, tc := range map[string]struct{ url, want string }{
		"github":                         {"git@github.com:acme/widgets.git", "use gh pr create"},
		"gitlab":                         {"https://gitlab.com/acme/widgets.git", "use gh or glab"},
		"bitbucket no cred":              {"git@bitbucket.org:acme/widgets.git", "AO_BITBUCKET_USERNAME"},
		"not a url":                      {"not-a-remote", "not a recognized repository URL"},
		"bitbucket ssh host (insteadOf)": {"ssh://git@ssh.bitbucket.org/acme/widgets.git", "AO_BITBUCKET_USERNAME"},
		"bitbucket altssh":               {"ssh://git@altssh.bitbucket.org:443/acme/widgets.git", "AO_BITBUCKET_USERNAME"},
		"self-hosted ssh":                {"ssh://git@git.example.com/acme/widgets.git", "use gh or glab"},
	} {
		req := validCreate()
		req.RepoURL = tc.url
		_, err := NewCreateService().Create(context.Background(), req)
		if !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want ErrUnsupported containing %q", name, err, tc.want)
		}
	}
	if _, err := NewCreateService().Create(context.Background(), func() CreateRequest {
		r := validCreate()
		r.RepoURL = "git@bitbucket.org:acme/widgets.git"
		return r
	}()); !strings.Contains(err.Error(), "restart the daemon") {
		t.Errorf("bitbucket message lacks the restart note: %v", err)
	}
}
