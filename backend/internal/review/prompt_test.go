package review

import (
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

func TestReviewTextsIncludesMultiPRQueue(t *testing.T) {
	spec := launchSpec()
	spec.RunID = "run-2"
	spec.PRURL = "https://github.com/o/r/pull/2"
	spec.TargetSHA = "sha2"
	spec.ReviewIndex = 1
	spec.ReviewQueue = []ports.ReviewTask{
		{RunID: "run-1", PRURL: "https://github.com/o/r/pull/1", TargetSHA: "sha1"},
		{RunID: "run-2", PRURL: "https://github.com/o/r/pull/2", TargetSHA: "sha2"},
	}

	prompt, _ := reviewTexts(spec)
	for _, want := range []string{
		"AO created 2 review tasks",
		"Review every queued PR and record a result for each one",
		"Complete every review task in the queue autonomously",
		"Do not ask the user whether to continue to the next PR",
		"* 1. https://github.com/o/r/pull/1 (head commit sha1, run run-1)",
		"* 2. https://github.com/o/r/pull/2 (head commit sha2, run run-2)",
		"Do these steps in order for each PR",
		"skip it without retrying and continue with the next queued PR",
		"gh api --method POST repos/{owner}/{repo}/pulls/{number}/reviews --input - --jq '.id' <<'AO_REVIEW_EOF'\n{",
		"ao review submit --session mer-1 --run <run-id> --verdict <approved|changes_requested> --review-id <id-from-step-1> --body - <<'AO_REVIEW_EOF'\n<your full review markdown>\nAO_REVIEW_EOF\n",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

// The worker hears about a review only through the reviewer's inline GitHub
// comments, each forwarded as a required change. Required findings must be
// inline, and optional suggestions must not be.
func TestReviewPromptRequiresInlineCommentsForRequiredChanges(t *testing.T) {
	prompt, system := reviewTexts(LaunchSpec{WorkerID: "mer-1", PRURL: "https://github.com/o/r/pull/1", TargetSHA: "sha1", RunID: "run-1"})
	if !strings.Contains(prompt, "implementation pull request(s) owned by worker session mer-1") || !strings.Contains(system, "implementation PRs owned by a worker") {
		t.Fatalf("native review prompts must identify their owned implementation scope:\n%s\n%s", prompt, system)
	}
	for _, want := range []string{
		"The worker receives only your inline comments, never the summary",
		"Put every finding that requires a change in \"comments\" as its own inline comment",
		"including design-level findings",
		"Leave optional or nice-to-have suggestions out of \"comments\"",
		"Omit \"comments\" only when nothing needs to change.",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("review prompt missing %q:\n%s", want, prompt)
		}
	}
	if !strings.Contains(system, "Every finding that requires a change must be its own inline comment") {
		t.Fatalf("reviewer system prompt must require inline findings:\n%s", system)
	}
	if strings.Contains(prompt, "omit the field for a review with no inline comments") {
		t.Fatalf("review prompt still makes inline comments optional:\n%s", prompt)
	}
}

// Review text reaches the submit commands through a quoted heredoc, so the
// reviewer never shell-escapes it. Read-only sandboxes that cannot create a
// here-document temp file fall back to the printf pipe, and a failing submit
// is retried at most twice instead of looping.
func TestReviewPromptSubmitsThroughHeredocWithBoundedFallback(t *testing.T) {
	prompt, _ := reviewTexts(launchSpec())
	for _, want := range []string{
		"Do not shell-escape anything inside it",
		"Put the closing AO_REVIEW_EOF alone on its own line with no indentation",
		"never write a line that is exactly AO_REVIEW_EOF inside the review text",
		"cannot create a temp file for the here document",
		"`printf '%s' '<the same text>' | <the same command without the heredoc>`",
		"replace every single quote in the text with '\\''",
		"If step 1 produced no review id, leave out `--review-id <id-from-step-1>` entirely",
		"Do not retry a failing submit command more than twice",
		"If step 2 still fails, stop and report the command's error output",
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("review prompt missing %q:\n%s", want, prompt)
		}
	}
	for _, stale := range []string{"do not use a heredoc", "Keep the JSON on one line", "--reviews -"} {
		if strings.Contains(prompt, stale) {
			t.Fatalf("review prompt still contains %q:\n%s", stale, prompt)
		}
	}
}

func TestSingleLineSubmitExamples(t *testing.T) {
	for _, harness := range []domain.ReviewerHarness{domain.ReviewerAider, domain.ReviewerKimchi, domain.ReviewerOpenCodeV2, domain.ReviewerCodex, domain.ReviewerKiro} {
		post, record, _ := reviewSubmitExamples(LaunchSpec{Harness: harness, WorkerID: "worker-1"})
		wantPost := "gh api"
		switch harness {
		case domain.ReviewerOpenCodeV2:
			wantPost = "ao review post-github"
		case domain.ReviewerCodex:
			wantPost = "ao review post-github --session worker-1"
		}
		if strings.HasPrefix(wantPost, "ao ") && !strings.HasSuffix(post, " | "+wantPost) ||
			wantPost == "gh api" && !strings.Contains(post, " | gh api ") {
			t.Errorf("%s unexpected GitHub posting command: %q", harness, post)
		}
		for _, cmd := range []string{post, record} {
			if strings.Contains(cmd, "<<") || strings.Contains(cmd, "\n") || !strings.HasPrefix(cmd, "printf '%s'") {
				t.Errorf("%s expected single-line pipeline, got %q", harness, cmd)
			}
			if strings.Contains(cmd, " | base64 --decode | ") != (harness == domain.ReviewerKiro || harness == domain.ReviewerOpenCodeV2) {
				t.Errorf("%s unexpected encoding in %q", harness, cmd)
			}
		}
	}
}

func TestCodexReviewChecksRunBeforePosting(t *testing.T) {
	prompt, _ := reviewTexts(LaunchSpec{Harness: domain.ReviewerCodex, WorkerID: "worker-1", RunID: "run-1"})
	for _, want := range []string{
		`"runId":"<run-id>"`,
		" | ao review post-github --session worker-1",
		"Use only ao review post-github for step 1, never gh api directly",
		"the run is not active, skip that task without posting or recording",
		"check review run before posting",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("Codex review prompt missing %q", want)
		}
	}
	if strings.Contains(prompt, " | gh api --method POST") {
		t.Fatal("Codex review prompt bypasses the run check")
	}
}

const bitbucketPRURL = "https://bitbucket.org/acme/widgets/pull-requests/7"

func bitbucketLaunchSpec(harness domain.ReviewerHarness) LaunchSpec {
	spec := launchSpec()
	spec.Harness = harness
	spec.PRURL = bitbucketPRURL
	spec.ReviewQueue = []ports.ReviewTask{{RunID: "run-1", PRURL: bitbucketPRURL, TargetSHA: "sha1"}}
	return spec
}

// GitHub's review API cannot reach Bitbucket, so a Bitbucket task must post its
// inline findings through the daemon route and never mention gh or GitHub ids.
func TestBitbucketReviewPromptPostsThroughDaemonForEveryHarness(t *testing.T) {
	const record = "ao review submit --session mer-1 --run <run-id> --verdict <approved|changes_requested> --body -"
	const post = "ao review post-comments --session mer-1 --run <run-id>"
	for _, tc := range []struct {
		harness domain.ReviewerHarness
		want    []string
	}{
		{domain.ReviewerClaudeCode, []string{post + " <<'AO_REVIEW_EOF'\n{", record + " <<'AO_REVIEW_EOF'\n<your full review markdown>\nAO_REVIEW_EOF", "printf '%s' '<the same text>'"}},
		{domain.ReviewerKiro, []string{"base64 --decode | " + post, "base64 --decode | " + record}},
		{domain.ReviewerOpenCodeV2, []string{"base64 --decode | " + post, "base64 --decode | " + record}},
		{domain.ReviewerCodex, []string{" | " + post, " | " + record}},
		{domain.ReviewerAider, []string{" | " + post, " | " + record}},
	} {
		t.Run(string(tc.harness), func(t *testing.T) {
			prompt, system := reviewTexts(bitbucketLaunchSpec(tc.harness))
			for _, want := range append(tc.want,
				"* 1. "+bitbucketPRURL+" (head commit sha1, run run-1)",
				"appear in the pull request diff",
				"never the summary",
			) {
				if !strings.Contains(prompt, want) {
					t.Errorf("prompt missing %q:\n%s", want, prompt)
				}
			}
			for _, bad := range []string{"gh api", "GitHub review ID", "commit_id", "--review-id", "review id"} {
				if strings.Contains(prompt, bad) {
					t.Errorf("Bitbucket prompt contains %q:\n%s", bad, prompt)
				}
			}
			if strings.Contains(system, "gh api") {
				t.Errorf("system prompt mentions gh api:\n%s", system)
			}
		})
	}
}

// A queue may mix providers: each task gets the text for its own provider and
// the GitHub text is unchanged.
func TestMixedProviderQueueGivesEachTaskItsOwnText(t *testing.T) {
	const githubURL = "https://github.com/o/r/pull/1"
	spec := launchSpec()
	spec.ReviewQueue = []ports.ReviewTask{
		{RunID: "run-1", PRURL: githubURL, TargetSHA: "sha1"},
		{RunID: "run-2", PRURL: bitbucketPRURL, TargetSHA: "sha2"},
	}
	prompt, _ := reviewTexts(spec)
	githubOnly := launchSpec()
	githubOnly.ReviewQueue = []ports.ReviewTask{{RunID: "run-1", PRURL: githubURL, TargetSHA: "sha1"}, {RunID: "run-3", PRURL: "https://github.com/o/r/pull/3", TargetSHA: "sha3"}}
	githubPost, githubRecord, _ := reviewSubmitExamples(githubOnly)
	for _, want := range []string{
		githubPost, githubRecord,
		"--review-id <id-from-step-1>",
		"* 1. " + githubURL + " (head commit sha1, run run-1)",
		"* 2. " + bitbucketPRURL + " (head commit sha2, run run-2)",
		"ao review post-comments --session mer-1 --run <run-id> <<'AO_REVIEW_EOF'",
		"run-2",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("mixed prompt missing %q:\n%s", want, prompt)
		}
	}
	idx := strings.Index(prompt, "ao review post-comments")
	if idx < 0 || strings.Contains(prompt[idx:], "gh api") || strings.Contains(prompt[idx:], "--review-id") {
		t.Errorf("Bitbucket section must not carry GitHub instructions:\n%s", prompt)
	}
	if !strings.Contains(prompt[idx:], "do not blindly resend") {
		t.Errorf("Bitbucket section must warn against blindly resending after a connection error:\n%s", prompt[idx:])
	}
	if strings.Contains(prompt[idx:], githubURL) {
		t.Errorf("Bitbucket section must list only Bitbucket tasks:\n%s", prompt[idx:])
	}
}
