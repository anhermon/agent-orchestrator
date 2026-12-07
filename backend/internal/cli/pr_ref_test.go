package cli

import (
	"context"
	"strings"
	"testing"
)

func TestCLIParsePRURL(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantHost  string
		wantOwner string
		wantRepo  string
		wantNum   int
		wantErr   bool
	}{
		{"github", "https://github.com/owner/repo/pull/42", "github.com", "owner", "repo", 42, false},
		{"gitlab", "https://gitlab.com/castai/ctxd/-/merge_requests/9", "gitlab.com", "castai", "ctxd", 9, false},
		{"gitlab nested namespace", "https://gitlab.com/group/subgroup/repo/-/merge_requests/5", "gitlab.com", "group/subgroup", "repo", 5, false},
		{"gitlab deep nested namespace", "https://gitlab.com/group/sub1/sub2/repo/-/merge_requests/3", "gitlab.com", "group/sub1/sub2", "repo", 3, false},
		{"not https", "http://github.com/owner/repo/pull/1", "", "", "", 0, true},
		{"bad number", "https://github.com/owner/repo/pull/abc", "", "", "", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, owner, repo, num, err := cliParsePRURL(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if host != tc.wantHost {
				t.Errorf("host = %q, want %q", host, tc.wantHost)
			}
			if owner != tc.wantOwner {
				t.Errorf("owner = %q, want %q", owner, tc.wantOwner)
			}
			if repo != tc.wantRepo {
				t.Errorf("repo = %q, want %q", repo, tc.wantRepo)
			}
			if num != tc.wantNum {
				t.Errorf("num = %d, want %d", num, tc.wantNum)
			}
		})
	}
}

func TestCLIRepoFromURL(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantHost  string
		wantOwner string
		wantRepo  string
		wantErr   bool
	}{
		{"github https", "https://github.com/owner/repo.git", "github.com", "owner", "repo", false},
		{"github https no suffix", "https://github.com/owner/repo", "github.com", "owner", "repo", false},
		{"gitlab https", "https://gitlab.com/castai/ctxd.git", "gitlab.com", "castai", "ctxd", false},
		{"gitlab nested namespace", "https://gitlab.com/group/subgroup/repo.git", "gitlab.com", "group/subgroup", "repo", false},
		{"gitlab deep nested namespace", "https://gitlab.com/group/sub1/sub2/repo.git", "gitlab.com", "group/sub1/sub2", "repo", false},
		{"gitlab self-managed nested", "https://gitlab.mycompany.com/eng/team/repo.git", "gitlab.mycompany.com", "eng/team", "repo", false},
		{"ssh remote", "git@gitlab.com:group/subgroup/repo.git", "gitlab.com", "group/subgroup", "repo", false},
		{"ssh single group", "git@github.com:owner/repo.git", "github.com", "owner", "repo", false},
		{"empty", "", "", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, owner, repo, err := cliRepoFromURL(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if host != tc.wantHost {
				t.Errorf("host = %q, want %q", host, tc.wantHost)
			}
			if owner != tc.wantOwner {
				t.Errorf("owner = %q, want %q", owner, tc.wantOwner)
			}
			if repo != tc.wantRepo {
				t.Errorf("repo = %q, want %q", repo, tc.wantRepo)
			}
		})
	}
}

// TestNumericClaimNestedNamespace verifies that a numeric claim against a
// project whose repo origin URL uses a nested GitLab namespace constructs the
// correct merge-request path and round-trips through cliParsePRURL. This is the
// regression scenario from reviewer Item 10: before the fix, cliRepoFromURL
// truncated the namespace to the first component, so a numeric claim built
// /group/subgroup/-/merge_requests/N and failed same-repository validation.
func TestNumericClaimNestedNamespace(t *testing.T) {
	const repoOrigin = "https://gitlab.com/group/subgroup/repo.git"
	host, owner, repo, err := cliRepoFromURL(repoOrigin)
	if err != nil {
		t.Fatalf("cliRepoFromURL: %v", err)
	}
	const num = 7
	mrURL := cliPRURLFromParts(host, owner, repo, num)
	const wantURL = "https://gitlab.com/group/subgroup/repo/-/merge_requests/7"
	if mrURL != wantURL {
		t.Fatalf("mrURL = %q, want %q", mrURL, wantURL)
	}
	// Round-trip: the constructed MR URL must parse back to the same
	// host/owner/repo/number so same-repository validation passes.
	pHost, pOwner, pRepo, pNum, err := cliParsePRURL(mrURL)
	if err != nil {
		t.Fatalf("cliParsePRURL(%q): %v", mrURL, err)
	}
	if pHost != host || pOwner != owner || pRepo != repo || pNum != num {
		t.Errorf("round-trip mismatch: got host=%q owner=%q repo=%q num=%d, want host=%q owner=%q repo=%q num=%d",
			pHost, pOwner, pRepo, pNum, host, owner, repo, num)
	}
}

func TestNumericPRRefOnAnotherMachineNeedsTheURL(t *testing.T) {
	_, err := (&commandContext{host: "h_b"}).resolvePRRef(context.Background(), "12", projectDetails{Path: "/remote/checkout"})
	if err == nil || !strings.Contains(err.Error(), "full PR URL") {
		t.Fatalf("err = %v, want a request for the full PR URL", err)
	}
}

func TestCLIParsePRURLBitbucket(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantOwner string
		wantRepo  string
		wantNum   int
		wantErr   bool
	}{
		{"bitbucket", "https://bitbucket.org/acme/widgets/pull-requests/52", "acme", "widgets", 52, false},
		{"views and case", "https://Bitbucket.org/Acme/Widgets/pull-requests/52/diff", "acme", "widgets", 52, false},
		{"ssh alias host", "https://ssh.bitbucket.org/acme/widgets/pull-requests/9", "acme", "widgets", 9, false},
		{"altssh alias host", "https://altssh.bitbucket.org/acme/widgets/pull-requests/9", "acme", "widgets", 9, false},
		{"not https", "http://bitbucket.org/acme/widgets/pull-requests/52", "", "", 0, true},
		{"github path on bitbucket host", "https://bitbucket.org/acme/widgets/pull/52", "", "", 0, true},
		{"bad number", "https://bitbucket.org/acme/widgets/pull-requests/x", "", "", 0, true},
		{"zero", "https://bitbucket.org/acme/widgets/pull-requests/0", "", "", 0, true},
		{"missing repo", "https://bitbucket.org/acme/pull-requests/1", "", "", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host, owner, repo, num, err := cliParsePRURL(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got host=%q owner=%q repo=%q num=%d", host, owner, repo, num)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if host != "bitbucket.org" || owner != tc.wantOwner || repo != tc.wantRepo || num != tc.wantNum {
				t.Fatalf("got host=%q owner=%q repo=%q num=%d", host, owner, repo, num)
			}
		})
	}
}

func TestResolvePRRefBitbucket(t *testing.T) {
	const want = "https://bitbucket.org/acme/widgets/pull-requests/52"
	c := &commandContext{}
	cases := []struct {
		name    string
		ref     string
		project projectDetails
	}{
		{"url", "https://bitbucket.org/acme/widgets/pull-requests/52", projectDetails{}},
		{"url on ssh alias host", "https://ssh.bitbucket.org/acme/widgets/pull-requests/52", projectDetails{}},
		{"url with a view suffix", "https://bitbucket.org/acme/widgets/pull-requests/52/overview", projectDetails{}},
		{"number, https origin", "52", projectDetails{Repo: "https://bitbucket.org/acme/widgets.git"}},
		{"number, hash form", "#52", projectDetails{Repo: "https://bitbucket.org/acme/widgets"}},
		{"number, scp origin", "52", projectDetails{Repo: "git@bitbucket.org:acme/widgets.git"}},
		{"number, ssh alias origin", "52", projectDetails{Repo: "ssh://git@ssh.bitbucket.org/acme/widgets.git"}},
		{"number, altssh origin with port", "52", projectDetails{Repo: "ssh://git@altssh.bitbucket.org:443/acme/widgets.git"}},
		{"number, scp ssh alias origin", "52", projectDetails{Repo: "git@ssh.bitbucket.org:acme/widgets.git"}},
		{"number prefers the canonical repository", "52", projectDetails{Repo: "https://bitbucket.org/fork/widgets.git", Config: &projectConfig{CanonicalRepoURL: "https://bitbucket.org/acme/widgets"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := c.resolvePRRef(context.Background(), tc.ref, tc.project)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != want {
				t.Fatalf("resolved = %q, want %q", got, want)
			}
		})
	}
}

func TestResolvePRRefBitbucketRejectsMalformed(t *testing.T) {
	c := &commandContext{}
	for _, ref := range []string{
		"https://bitbucket.org/acme/widgets/pull/52",
		"https://bitbucket.org/acme/widgets/pull-requests/abc",
		"http://bitbucket.org/acme/widgets/pull-requests/52",
		"https://evilbitbucket.org/acme/widgets/pull-requests/52",
	} {
		if got, err := c.resolvePRRef(context.Background(), ref, projectDetails{}); err == nil {
			t.Errorf("%q resolved to %q, want an error", ref, got)
		}
	}
}
