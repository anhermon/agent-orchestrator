package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const prMergeTestURL = "https://github.com/acme/widgets/pull/42"
const prMergeTestHeadSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestPRMergePostsToDaemon(t *testing.T) {
	cfg := setConfigEnv(t)
	srv, capture := reviewServer(t, http.StatusOK, `{"ok":true,"prNumber":42,"method":"squash"}`)
	writeRunFileFor(t, cfg, srv)

	out, errOut, err := executeCLI(t, aliveDeps(), "pr", "merge", "#42", "--url", "  "+prMergeTestURL+"  ", "--expected-head-sha", "  "+prMergeTestHeadSHA+"  ")
	if err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	if capture.method != http.MethodPost || capture.path != "/api/v1/prs/42/merge" {
		t.Fatalf("request = %s %s", capture.method, capture.path)
	}
	var request struct {
		PRURL           string `json:"prUrl"`
		ExpectedHeadSHA string `json:"expectedHeadSha"`
	}
	if err := json.Unmarshal([]byte(capture.body), &request); err != nil {
		t.Fatalf("decode merge request: %v", err)
	}
	if request.PRURL != prMergeTestURL || request.ExpectedHeadSHA != prMergeTestHeadSHA {
		t.Fatalf("merge request = %#v, want the supplied PR URL and reviewed head SHA", request)
	}
	if !strings.Contains(out, "merged PR #42 using squash") {
		t.Fatalf("stdout = %q", out)
	}
}

func TestPRMergeOmitsMissingMethodFromOutput(t *testing.T) {
	cfg := setConfigEnv(t)
	srv, _ := reviewServer(t, http.StatusOK, `{"ok":true,"prNumber":42}`)
	writeRunFileFor(t, cfg, srv)

	out, errOut, err := executeCLI(t, aliveDeps(), "pr", "merge", "42", "--url", prMergeTestURL, "--expected-head-sha", prMergeTestHeadSHA)
	if err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	if out != "merged PR #42\n" {
		t.Fatalf("stdout = %q, want %q", out, "merged PR #42\n")
	}
}

func TestPRMergeReportsMergeQueue(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"with position":    {`{"ok":true,"prNumber":42,"method":"squash","state":"open","queue":{"state":"queued","position":3}}`, "added PR #42 to the merge queue at position 3\n"},
		"without position": {`{"ok":true,"prNumber":42,"method":"squash","state":"open","queue":{"state":"queued","position":0}}`, "added PR #42 to the merge queue\n"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := setConfigEnv(t)
			srv, _ := reviewServer(t, http.StatusOK, tc.body)
			writeRunFileFor(t, cfg, srv)

			out, errOut, err := executeCLI(t, aliveDeps(), "pr", "merge", "42", "--url", prMergeTestURL, "--expected-head-sha", prMergeTestHeadSHA)
			if err != nil {
				t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
			}
			if out != tc.want {
				t.Fatalf("stdout = %q, want %q", out, tc.want)
			}
		})
	}
}

func TestPRMergeRejectsInvalidNumber(t *testing.T) {
	setConfigEnv(t)

	for _, number := range []string{"0", "-1", "abc", "#"} {
		t.Run(number, func(t *testing.T) {
			_, _, err := executeCLI(t, aliveDeps(), "pr", "merge", number)
			if got := ExitCode(err); got != 2 {
				t.Fatalf("exit code = %d, want 2; err=%v", got, err)
			}
		})
	}
}

func TestPRMergeRequiresExactlyOneArgument(t *testing.T) {
	setConfigEnv(t)

	for _, args := range [][]string{
		{"pr", "merge"},
		{"pr", "merge", "42", "43"},
	} {
		_, _, err := executeCLI(t, aliveDeps(), args...)
		if got := ExitCode(err); got != 2 {
			t.Fatalf("args = %v, exit code = %d, want 2; err=%v", args, got, err)
		}
	}
}

func TestPRMergeRequiresURLAndReviewedHead(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "both missing"},
		{name: "head missing", args: []string{"--url", prMergeTestURL}},
		{name: "URL missing", args: []string{"--expected-head-sha", prMergeTestHeadSHA}},
		{name: "blank URL", args: []string{"--url", " \t", "--expected-head-sha", prMergeTestHeadSHA}},
		{name: "blank head", args: []string{"--url", prMergeTestURL, "--expected-head-sha", " \t"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := setConfigEnv(t)
			var mergeRequests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/prs/42/merge" {
					mergeRequests.Add(1)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"ok":true,"prNumber":42}`))
			}))
			t.Cleanup(srv.Close)
			writeRunFileFor(t, cfg, srv)
			args := append([]string{"pr", "merge", "42"}, tc.args...)
			out, _, err := executeCLI(t, aliveDeps(), args...)
			if got := ExitCode(err); got != 2 {
				t.Fatalf("exit code = %d, want 2; err=%v", got, err)
			}
			if mergeRequests.Load() != 0 || strings.Contains(out, "merged PR") {
				t.Fatalf("invalid invocation reached merge or reported success: merge requests=%d stdout=%q", mergeRequests.Load(), out)
			}
		})
	}
}

func TestPRMergeHelpExplainsRequiredFlags(t *testing.T) {
	setConfigEnv(t)
	out, errOut, err := executeCLI(t, aliveDeps(), "pr", "merge", "--help")
	if err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	for _, want := range []string{"--url", "--expected-head-sha"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help = %q, want %q", out, want)
		}
	}
}

func TestPRMergeSurfacesDaemonError(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		message string
		code    string
	}{
		{name: "not mergeable", status: http.StatusConflict, message: "PR is not mergeable", code: "PR_NOT_MERGEABLE"},
		{name: "changed head", status: http.StatusConflict, message: "PR head changed; refresh before merging", code: "PR_HEAD_CHANGED"},
		{name: "preconditions", status: http.StatusUnprocessableEntity, message: "PR merge preconditions are not met", code: "PR_PRECONDITIONS_UNMET"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := setConfigEnv(t)
			body, err := json.Marshal(map[string]string{"message": tc.message, "code": tc.code, "requestId": "req-1"})
			if err != nil {
				t.Fatal(err)
			}
			srv, capture := reviewServer(t, tc.status, string(body))
			writeRunFileFor(t, cfg, srv)
			out, _, err := executeCLI(t, aliveDeps(), "pr", "merge", "42", "--url", prMergeTestURL, "--expected-head-sha", prMergeTestHeadSHA)
			if got := ExitCode(err); got != 1 {
				t.Fatalf("exit code = %d, want 1; err=%v", got, err)
			}
			for _, want := range []string{tc.message, tc.code, "req-1"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("err = %q, want %q", err, want)
				}
			}
			if capture.method != http.MethodPost || capture.path != "/api/v1/prs/42/merge" || strings.Contains(out, "merged PR") {
				t.Fatalf("failed merge request = %s; stdout=%q", capture.method, out)
			}
		})
	}
}

func TestPRResolveCommentsPostsIDs(t *testing.T) {
	cfg := setConfigEnv(t)
	srv, capture := reviewServer(t, http.StatusOK, `{"ok":true,"resolved":2}`)
	writeRunFileFor(t, cfg, srv)

	out, errOut, err := executeCLI(t, aliveDeps(), "pr", "resolve-comments", "42", "thread-1", "thread-2")
	if err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	if capture.method != http.MethodPost || capture.path != "/api/v1/prs/42/resolve-comments" {
		t.Fatalf("request = %s %s", capture.method, capture.path)
	}
	var req resolveCommentsRequest
	if err := json.Unmarshal([]byte(capture.body), &req); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(req.CommentIDs) != 2 || req.CommentIDs[0] != "thread-1" || req.CommentIDs[1] != "thread-2" {
		t.Fatalf("comment ids = %v", req.CommentIDs)
	}
	if !strings.Contains(out, "resolved 2 review thread(s) on PR #42") {
		t.Fatalf("stdout = %q", out)
	}
}

func TestPRResolveCommentsAllowsNoIDs(t *testing.T) {
	cfg := setConfigEnv(t)
	srv, capture := reviewServer(t, http.StatusOK, `{"ok":true,"resolved":3}`)
	writeRunFileFor(t, cfg, srv)

	if _, errOut, err := executeCLI(t, aliveDeps(), "pr", "resolve-comments", "42"); err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	if strings.TrimSpace(capture.body) != "{}" {
		t.Fatalf("body = %q, want {}", capture.body)
	}
}

func TestPRResolveCommentsRequiresPRNumber(t *testing.T) {
	setConfigEnv(t)

	_, _, err := executeCLI(t, aliveDeps(), "pr", "resolve-comments")
	if got := ExitCode(err); got != 2 {
		t.Fatalf("exit code = %d, want 2; err=%v", got, err)
	}
}

func fakeGit(remote, branch string) func(context.Context, string, string, ...string) ([]byte, error) {
	return func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		if name != "git" {
			return nil, errors.New("unexpected command " + name)
		}
		switch strings.Join(args, " ") {
		case "remote get-url origin":
			return []byte(remote + "\n"), nil
		case "rev-parse --abbrev-ref HEAD":
			return []byte(branch + "\n"), nil
		case "ls-remote --exit-code origin refs/heads/" + branch, "ls-remote --exit-code origin refs/heads/topic":
			return []byte("abc\trefs/heads/" + branch + "\n"), nil
		}
		return nil, errors.New("unexpected git args")
	}
}

func TestPRCreatePostsOriginAndBranchAndPrintsURL(t *testing.T) {
	cfg := setReviewEnv(t)
	srv, capture := reviewServer(t, http.StatusCreated, `{"prNumber":7,"url":"https://bitbucket.org/acme/widgets/pull-requests/7"}`)
	writeRunFileFor(t, cfg, srv)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("git@bitbucket.org:acme/widgets.git", "feature/x")

	out, errOut, err := executeCLI(t, deps, "pr", "create", "--title", " Add x ", "--body", "why", "--base", "develop")
	if err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	if capture.method != http.MethodPost || capture.path != "/api/v1/prs" {
		t.Fatalf("request = %s %s", capture.method, capture.path)
	}
	var got createPRRequest
	if err := json.Unmarshal([]byte(capture.body), &got); err != nil {
		t.Fatal(err)
	}
	want := createPRRequest{RepoURL: "git@bitbucket.org:acme/widgets.git", Head: "feature/x", Title: "Add x", Body: "why", Base: "develop"}
	if got != want {
		t.Fatalf("request body = %#v, want %#v", got, want)
	}
	if out != "https://bitbucket.org/acme/widgets/pull-requests/7\n" {
		t.Fatalf("stdout = %q", out)
	}
}

func TestPRCreatePrintsJSONUnderJSONFlag(t *testing.T) {
	cfg := setReviewEnv(t)
	srv, _ := reviewServer(t, http.StatusCreated, `{"prNumber":7,"url":"https://bitbucket.org/acme/widgets/pull-requests/7"}`)
	writeRunFileFor(t, cfg, srv)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("git@bitbucket.org:acme/widgets.git", "feature/x")

	out, errOut, err := executeCLI(t, deps, "pr", "create", "--title", "Add x", "--json")
	if err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	var got createPRResponse
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("stdout is not JSON: %q: %v", out, err)
	}
	want := createPRResponse{PRNumber: 7, URL: "https://bitbucket.org/acme/widgets/pull-requests/7"}
	if got != want {
		t.Fatalf("json = %#v, want %#v", got, want)
	}
}

// git applies url.<base>.insteadOf, so `git remote get-url origin` can return
// the ssh.bitbucket.org form even when the clone was made from git@bitbucket.org.
func TestPRCreatePostsRewrittenBitbucketSSHOrigin(t *testing.T) {
	for _, remote := range []string{
		"ssh://git@ssh.bitbucket.org/acme/widgets.git",
		"ssh://git@altssh.bitbucket.org:443/acme/widgets.git",
	} {
		cfg := setReviewEnv(t)
		srv, capture := reviewServer(t, http.StatusCreated, `{"prNumber":7,"url":"https://bitbucket.org/acme/widgets/pull-requests/7"}`)
		writeRunFileFor(t, cfg, srv)
		deps := aliveDeps()
		deps.CommandOutputInDir = fakeGit(remote, "feature/x")

		out, errOut, err := executeCLI(t, deps, "pr", "create", "--title", "t")
		if err != nil {
			t.Fatalf("%s: unexpected error: %v\nstderr=%s", remote, err, errOut)
		}
		var got createPRRequest
		if err := json.Unmarshal([]byte(capture.body), &got); err != nil {
			t.Fatal(err)
		}
		if got.RepoURL != remote {
			t.Fatalf("repoUrl = %q, want %q", got.RepoURL, remote)
		}
		if out != "https://bitbucket.org/acme/widgets/pull-requests/7\n" {
			t.Fatalf("stdout = %q", out)
		}
	}
}

func TestPRCreateExplicitHeadSkipsBranchLookup(t *testing.T) {
	cfg := setReviewEnv(t)
	srv, capture := reviewServer(t, http.StatusCreated, `{"prNumber":7,"url":"https://bitbucket.org/a/b/pull-requests/7"}`)
	writeRunFileFor(t, cfg, srv)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("https://bitbucket.org/a/b.git", "ignored")

	if _, errOut, err := executeCLI(t, deps, "pr", "create", "--title", "t", "--head", "topic"); err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	if !strings.Contains(capture.body, `"head":"topic"`) {
		t.Fatalf("body = %s", capture.body)
	}
}

func TestPRCreateRequiresTitle(t *testing.T) {
	setReviewEnv(t)
	_, _, err := executeCLI(t, aliveDeps(), "pr", "create")
	var usage usageError
	if !errors.As(err, &usage) {
		t.Fatalf("err = %v, want usageError", err)
	}
}

func TestPRCreateDetachedHeadNeedsHeadFlag(t *testing.T) {
	setReviewEnv(t)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("https://bitbucket.org/a/b.git", "HEAD")
	_, _, err := executeCLI(t, deps, "pr", "create", "--title", "t")
	var usage usageError
	if !errors.As(err, &usage) {
		t.Fatalf("err = %v, want usageError", err)
	}
}

func TestPRCreateSurfacesDaemonErrorMessage(t *testing.T) {
	cfg := setReviewEnv(t)
	srv, _ := reviewServer(t, http.StatusForbidden, `{"error":"forbidden","code":"SCM_FORBIDDEN","message":"The SCM provider denied access: no scope"}`)
	writeRunFileFor(t, cfg, srv)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("https://bitbucket.org/a/b.git", "topic")
	_, _, err := executeCLI(t, deps, "pr", "create", "--title", "t")
	if err == nil || !strings.Contains(err.Error(), "no scope") {
		t.Fatalf("err = %v, want the daemon message", err)
	}
}

func TestPRCreateUnpushedBranchFailsBeforePost(t *testing.T) {
	cfg := setReviewEnv(t)
	srv, capture := reviewServer(t, http.StatusCreated, `{}`)
	writeRunFileFor(t, cfg, srv)
	deps := aliveDeps()
	git := fakeGit("https://bitbucket.org/a/b.git", "topic")
	deps.CommandOutputInDir = func(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ls-remote" {
			return nil, errors.New("exit status 2")
		}
		return git(ctx, dir, name, args...)
	}
	_, _, err := executeCLI(t, deps, "pr", "create", "--title", "t")
	if err == nil || !strings.Contains(err.Error(), "to origin first") {
		t.Fatalf("err = %v, want the branch-not-on-origin message", err)
	}
	if capture.path == "/api/v1/prs" {
		t.Fatalf("create was posted to the daemon: %s %s", capture.method, capture.path)
	}
}

func TestPRCreateNoOrigin(t *testing.T) {
	cfg := setReviewEnv(t)
	srv, capture := reviewServer(t, http.StatusCreated, `{}`)
	writeRunFileFor(t, cfg, srv)
	var calls []string
	deps := aliveDeps()
	deps.CommandOutputInDir = func(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return []byte("error: No such remote 'origin'\n"), errors.New("exit status 2")
	}
	_, _, err := executeCLI(t, deps, "pr", "create", "--title", "t")
	if err == nil || !strings.Contains(err.Error(), "No such remote 'origin'") {
		t.Fatalf("err = %v, want git's output", err)
	}
	if capture.path == "/api/v1/prs" {
		t.Fatalf("create was posted to the daemon: %s %s", capture.method, capture.path)
	}
	// Only the read-only origin lookup may run: nothing creates a remote.
	if len(calls) != 1 || calls[0] != "git remote get-url origin" {
		t.Fatalf("git calls = %q, want only the origin lookup", calls)
	}
}

func TestPRCreateNonBitbucketOriginSurfacesDaemon501(t *testing.T) {
	cfg := setReviewEnv(t)
	srv, _ := reviewServer(t, http.StatusNotImplemented, `{"error":"not_implemented","code":"SCM_UNSUPPORTED","message":"ao pr create does not open pull requests on GitHub: use gh pr create"}`)
	writeRunFileFor(t, cfg, srv)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("git@github.com:acme/widgets.git", "topic")
	_, _, err := executeCLI(t, deps, "pr", "create", "--title", "t")
	if err == nil || !strings.Contains(err.Error(), "use gh pr create") {
		t.Fatalf("err = %v, want the daemon advice", err)
	}
}

// claimCapture records every request of a create-then-claim run.
type claimCapture struct {
	mu   sync.Mutex
	reqs []string
	body map[string]string
}

func (c *claimCapture) paths() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, r := range c.reqs {
		// The CLI reports each invocation to the daemon's telemetry endpoint.
		if !strings.HasPrefix(r, "POST /internal/telemetry/") {
			out = append(out, r)
		}
	}
	return out
}

func claimServer(t *testing.T, cfg testConfig, claimStatus int, claimBody string) *claimCapture {
	t.Helper()
	cap := &claimCapture{body: map[string]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		key := r.Method + " " + r.URL.Path
		cap.mu.Lock()
		cap.reqs = append(cap.reqs, key)
		cap.body[key] = string(raw)
		cap.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch key {
		case "POST /api/v1/prs":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"prNumber":7,"url":"https://bitbucket.org/acme/widgets/pull-requests/7"}`)
		case "POST /api/v1/sessions/demo-1/pr/claim":
			w.WriteHeader(claimStatus)
			_, _ = io.WriteString(w, claimBody)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	writeRunFileFor(t, cfg, srv)
	return cap
}

func TestPRCreateInSessionClaimsCreatedPR(t *testing.T) {
	cfg := setReviewEnv(t)
	t.Setenv("AO_SESSION_ID", "demo-1")
	cap := claimServer(t, cfg, http.StatusOK, `{"ok":true,"sessionId":"demo-1","prs":[{"url":"https://bitbucket.org/acme/widgets/pull-requests/7","number":7}]}`)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("git@bitbucket.org:acme/widgets.git", "feature/x")

	out, errOut, err := executeCLI(t, deps, "pr", "create", "--title", "t")
	if err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	if out != "https://bitbucket.org/acme/widgets/pull-requests/7\n" {
		t.Fatalf("stdout = %q, want only the URL", out)
	}
	want := []string{"POST /api/v1/prs", "POST /api/v1/sessions/demo-1/pr/claim"}
	if got := cap.paths(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("requests = %v, want %v", got, want)
	}
	var claim claimPRRequest
	if err := json.Unmarshal([]byte(cap.body["POST /api/v1/sessions/demo-1/pr/claim"]), &claim); err != nil {
		t.Fatal(err)
	}
	if claim.PR != "https://bitbucket.org/acme/widgets/pull-requests/7" {
		t.Fatalf("claim PR = %q", claim.PR)
	}
	if !strings.Contains(errOut, "claimed PR for session demo-1") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestPRCreateOutsideSessionDoesNotClaim(t *testing.T) {
	cfg := setReviewEnv(t)
	cap := claimServer(t, cfg, http.StatusOK, `{}`)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("git@bitbucket.org:acme/widgets.git", "feature/x")

	out, errOut, err := executeCLI(t, deps, "pr", "create", "--title", "t")
	if err != nil {
		t.Fatalf("unexpected error: %v\nstderr=%s", err, errOut)
	}
	if out != "https://bitbucket.org/acme/widgets/pull-requests/7\n" || errOut != "" {
		t.Fatalf("stdout = %q stderr = %q", out, errOut)
	}
	if got := cap.paths(); len(got) != 1 || got[0] != "POST /api/v1/prs" {
		t.Fatalf("requests = %v, want only the create", got)
	}
}

// The PR exists once the daemon created it: a failed claim must not fail the
// command (a retry would open a second PR) but must say how to link it.
func TestPRCreateClaimFailureWarnsAndKeepsURL(t *testing.T) {
	cfg := setReviewEnv(t)
	t.Setenv("AO_SESSION_ID", "demo-1")
	claimServer(t, cfg, http.StatusConflict, `{"error":"conflict","code":"PR_CLAIMED_BY_ACTIVE_SESSION","message":"PR is already claimed"}`)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("git@bitbucket.org:acme/widgets.git", "feature/x")

	out, errOut, err := executeCLI(t, deps, "pr", "create", "--title", "t")
	if err != nil {
		t.Fatalf("claim failure must not fail the command: %v", err)
	}
	if out != "https://bitbucket.org/acme/widgets/pull-requests/7\n" {
		t.Fatalf("stdout = %q", out)
	}
	if !strings.Contains(errOut, "warning: PR opened but claiming it for session demo-1 failed") || !strings.Contains(errOut, "ao session claim-pr https://bitbucket.org/acme/widgets/pull-requests/7") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestPRCreateInSessionCreateFailureDoesNotClaim(t *testing.T) {
	cfg := setReviewEnv(t)
	t.Setenv("AO_SESSION_ID", "demo-1")
	srv, capture := reviewServer(t, http.StatusForbidden, `{"error":"forbidden","code":"SCM_FORBIDDEN","message":"no scope"}`)
	writeRunFileFor(t, cfg, srv)
	deps := aliveDeps()
	deps.CommandOutputInDir = fakeGit("git@bitbucket.org:acme/widgets.git", "feature/x")
	if _, _, err := executeCLI(t, deps, "pr", "create", "--title", "t"); err == nil {
		t.Fatal("expected the create error")
	}
	if capture.path != "/api/v1/prs" {
		t.Fatalf("last request = %s, want only the create", capture.path)
	}
}
