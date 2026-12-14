package session

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

func TestClaimPRBitbucket(t *testing.T) {
	const bbPR = "https://bitbucket.org/acmecorp/demo-repo/pull-requests/12"
	for _, tc := range []struct {
		name, origin, ref string
		wantErr           error
	}{
		{"ssh origin, pr url", "git@bitbucket.org:acmecorp/demo-repo.git", bbPR, nil},
		{"https origin, pr url", "https://bitbucket.org/acmecorp/demo-repo", bbPR + "/diff", nil},
		{"https origin, bare number", "https://bitbucket.org/acmecorp/demo-repo", "12", nil},
		{"github origin rejects bitbucket pr", "https://github.com/acmecorp/demo-repo.git", bbPR, ErrProjectMismatch},
		{"bitbucket origin rejects github pr", "git@bitbucket.org:acmecorp/demo-repo.git", "https://github.com/acmecorp/demo-repo/pull/12", ErrProjectMismatch},
		{"other bitbucket repo", "git@bitbucket.org:acmecorp/other.git", bbPR, ErrProjectMismatch},
		{"mixed-case pr url", "git@bitbucket.org:acmecorp/demo-repo.git", "https://bitbucket.org/AcmeCorp/Demo-Repo/pull-requests/12", nil},
		{"ssh origin with default port", "ssh://git@bitbucket.org:22/acmecorp/demo-repo.git", bbPR, nil},
		{"https origin with default port", "https://bitbucket.org:443/acmecorp/demo-repo", bbPR, nil},
		{"ssh origin with bitbucket server port", "ssh://git@bitbucket.org:7999/acmecorp/demo-repo.git", bbPR, ErrInvalidPRRef},
		{"https origin with other port", "https://bitbucket.org:8443/acmecorp/demo-repo", bbPR, ErrInvalidPRRef},
		{"bad number", "git@bitbucket.org:acmecorp/demo-repo.git", "https://bitbucket.org/acmecorp/demo-repo/pull-requests/abc", ErrInvalidPRRef},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newFakeStore()
			st.sessions["demo-1"] = domain.SessionRecord{ID: "demo-1", ProjectID: "demo", Kind: domain.KindWorker, Metadata: domain.SessionMetadata{WorkspacePath: "/ws"}}
			st.projects["demo"] = domain.ProjectRecord{ID: "demo", RepoOriginURL: tc.origin}
			scm := &claimTargetSCM{}
			svc := NewWithDeps(Deps{Store: st, SCM: scm, PRClaimer: &fakePRClaimer{}})
			_, err := svc.ClaimPR(context.Background(), "demo-1", tc.ref, ClaimPROptions{})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil {
				if len(scm.refs) != 1 {
					t.Fatalf("refs = %+v", scm.refs)
				}
				r := scm.refs[0]
				if r.Repo.Provider != "bitbucket" || r.Repo.Host != "bitbucket.org" || r.Repo.Repo != "acmecorp/demo-repo" || r.Number != 12 || r.URL != "https://bitbucket.org/acmecorp/demo-repo/pull-requests/12" {
					t.Fatalf("ref = %+v", r)
				}
			}
		})
	}
}

func TestScmRepoForClaimBitbucket(t *testing.T) {
	repo, err := scmRepoForClaim("https://bitbucket.org/acmecorp/demo-repo/pull-requests/12")
	if err != nil {
		t.Fatal(err)
	}
	want := ports.SCMRepo{Provider: "bitbucket", Host: "bitbucket.org", Owner: "acmecorp", Name: "demo-repo", Repo: "acmecorp/demo-repo"}
	if repo != want {
		t.Fatalf("repo = %+v, want %+v", repo, want)
	}
}

func TestScmRepoForClaimBitbucketLowercases(t *testing.T) {
	repo, err := scmRepoForClaim("https://bitbucket.org/AcmeCorp/Demo-Repo/pull-requests/12")
	if err != nil {
		t.Fatal(err)
	}
	if repo.Owner != "acmecorp" || repo.Name != "demo-repo" || repo.Repo != "acmecorp/demo-repo" {
		t.Fatalf("repo = %+v", repo)
	}
}

func TestSummarizePRKeepsBitbucketProvider(t *testing.T) {
	got := summarizePR(domain.PullRequest{Provider: "bitbucket", URL: "https://bitbucket.org/acmecorp/demo-repo/pull-requests/12", Number: 12}, nil, nil, nil, nil, true)
	if got.Provider != "bitbucket" {
		t.Fatalf("provider = %q", got.Provider)
	}
}

func TestPRHeadRefspecBitbucket(t *testing.T) {
	const prefix = "refs/ao/pr/12"
	for _, tc := range []struct {
		name string
		pr   domain.PullRequest
		want string
	}{
		{"github", domain.PullRequest{Provider: "github", Number: 12}, "+refs/pull/12/head:refs/ao/pr/12/head"},
		{"gitlab", domain.PullRequest{Provider: "gitlab", Number: 12}, "+refs/merge-requests/12/head:refs/ao/pr/12/head"},
		{"bitbucket uses source branch", domain.PullRequest{Provider: "bitbucket", Number: 12, SourceBranch: "feature/x"}, "+refs/heads/feature/x:refs/ao/pr/12/head"},
		{"bitbucket without source branch", domain.PullRequest{Provider: "bitbucket", Number: 12}, ""},
	} {
		if got := prHeadRefspec(tc.pr, prefix); got != tc.want {
			t.Fatalf("%s: refspec = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPullRequestAliasKeyBitbucketAltHost(t *testing.T) {
	const want = "bitbucket|bitbucket.org|acmecorp|demo-repo|12"
	for _, u := range []string{
		"https://bitbucket.org/AcmeCorp/Demo-Repo/pull-requests/12",
		"https://ssh.bitbucket.org/AcmeCorp/Demo-Repo/pull-requests/12",
	} {
		if got := pullRequestAliasKey(u, 12, "", "", ""); got != want {
			t.Fatalf("%s: key = %q, want %q", u, got, want)
		}
	}
}

func TestPRURLFromPartsBitbucketAltHost(t *testing.T) {
	for _, host := range []string{"bitbucket.org", "ssh.bitbucket.org", "altssh.bitbucket.org"} {
		if got, want := prURLFromParts(host, "ws", "slug", 3), "https://bitbucket.org/ws/slug/pull-requests/3"; got != want {
			t.Fatalf("%s: url = %q, want %q", host, got, want)
		}
	}
	if got, want := prURLFromParts("git.example.com", "g", "r", 3), "https://git.example.com/g/r/-/merge_requests/3"; got != want {
		t.Fatalf("gitlab url = %q, want %q", got, want)
	}
}

func TestPullRequestAliasKeyBitbucket(t *testing.T) {
	const u = "https://bitbucket.org/AcmeCorp/Demo-Repo/pull-requests/12"
	if got, want := pullRequestAliasKey(u, 12, "", "", ""), "bitbucket|bitbucket.org|acmecorp|demo-repo|12"; got != want {
		t.Fatalf("key = %q, want %q", got, want)
	}
	if got := pullRequestAliasKey(u, 13, "", "", ""); got != "" {
		t.Fatalf("mismatched number key = %q", got)
	}
}

// A failed provider fetch reports why it failed, so the caller can tell a
// rejected credential from an outage.
func TestClaimPRKeepsTheProviderErrorWhenTheFetchFails(t *testing.T) {
	st := newFakeStore()
	st.sessions["demo-1"] = domain.SessionRecord{ID: "demo-1", ProjectID: "demo", Kind: domain.KindWorker, Metadata: domain.SessionMetadata{WorkspacePath: "/ws"}}
	st.projects["demo"] = domain.ProjectRecord{ID: "demo", RepoOriginURL: "git@bitbucket.org:acme/widgets.git"}
	scm := fakeSCM{obs: ports.SCMObservation{
		Fetched: false,
		PR:      ports.SCMPRObservation{Number: 7, URL: "https://bitbucket.org/acme/widgets/pull-requests/7"},
		Error:   errors.New("403 forbidden"),
	}}
	svc := NewWithDeps(Deps{Store: st, SCM: scm, PRClaimer: &fakePRClaimer{}})

	_, err := svc.ClaimPR(context.Background(), "demo-1", "https://bitbucket.org/acme/widgets/pull-requests/7", ClaimPROptions{})
	if !errors.Is(err, ErrSCMUnavailable) {
		t.Fatalf("error = %v, want ErrSCMUnavailable", err)
	}
	if !strings.Contains(err.Error(), "403 forbidden") {
		t.Fatalf("error = %q, want the provider's cause", err)
	}
}
