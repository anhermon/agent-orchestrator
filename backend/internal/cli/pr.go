package cli

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// mergePRRequest mirrors the daemon merge action request.
type mergePRRequest struct {
	PRURL           string `json:"prUrl"`
	ExpectedHeadSHA string `json:"expectedHeadSha"`
}

type mergePRResponse struct {
	OK       bool   `json:"ok"`
	PRNumber int    `json:"prNumber"`
	Method   string `json:"method"`
	// Queue is set when the base branch requires a merge queue: the daemon
	// added the PR to the queue instead of merging it.
	Queue *mergePRQueueEntry `json:"queue,omitempty"`
}

type mergePRQueueEntry struct {
	State    string `json:"state"`
	Position int    `json:"position"`
}

type resolveCommentsRequest struct {
	CommentIDs []string `json:"commentIds,omitempty"`
}

type resolveCommentsResponse struct {
	OK       bool `json:"ok"`
	Resolved int  `json:"resolved"`
}

func newPRCommand(ctx *commandContext) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pr",
		Short: "Manage pull requests",
	}
	cmd.AddCommand(newPRCreateCommand(ctx))
	cmd.AddCommand(newPRMergeCommand(ctx))
	cmd.AddCommand(newPRResolveCommentsCommand(ctx))
	return cmd
}

func newPRMergeCommand(ctx *commandContext) *cobra.Command {
	var prURL, expectedHeadSHA string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "merge <pr-number>",
		Short: "Merge a pull request",
		Long: "Merge a tracked pull request at the exact head you reviewed. Both --url and " +
			"--expected-head-sha are required; the daemon rechecks merge readiness and rejects a changed head. " +
			"Where the base branch requires a merge queue, the pull request is added to the queue instead.",
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			prNumber, err := normalizePRNumber(args[0])
			if err != nil {
				return err
			}
			req := mergePRRequest{
				PRURL:           strings.TrimSpace(prURL),
				ExpectedHeadSHA: strings.TrimSpace(expectedHeadSHA),
			}
			if req.PRURL == "" || req.ExpectedHeadSHA == "" {
				return usageError{errors.New("usage: --url and --expected-head-sha are required")}
			}
			var res mergePRResponse
			if err := ctx.postJSON(cmd.Context(), "prs/"+url.PathEscape(prNumber)+"/merge", req, &res); err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			if res.Queue != nil {
				if res.Queue.Position > 0 {
					_, err = fmt.Fprintf(cmd.OutOrStdout(), "added PR #%d to the merge queue at position %d\n", res.PRNumber, res.Queue.Position)
					return err
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "added PR #%d to the merge queue\n", res.PRNumber)
				return err
			}
			if method := strings.TrimSpace(res.Method); method != "" {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "merged PR #%d using %s\n", res.PRNumber, method)
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "merged PR #%d\n", res.PRNumber)
			return err
		},
	}
	cmd.Flags().StringVar(&prURL, "url", "", "Full URL of the tracked pull request (required)")
	cmd.Flags().StringVar(&expectedHeadSHA, "expected-head-sha", "", "Head commit SHA reviewed and approved for merge (required)")
	ctx.bindJSON(cmd, &asJSON)
	return cmd
}

func newPRResolveCommentsCommand(ctx *commandContext) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "resolve-comments <pr-number> [comment-id...]",
		Short: "Resolve review threads on a pull request (by comment or thread id)",
		Args:  usageArgs(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			prNumber, err := normalizePRNumber(args[0])
			if err != nil {
				return err
			}
			commentIDs := make([]string, 0, len(args)-1)
			for _, id := range args[1:] {
				id = strings.TrimSpace(id)
				if id == "" {
					return usageError{errors.New("comment id must not be blank")}
				}
				commentIDs = append(commentIDs, id)
			}
			var res resolveCommentsResponse
			if err := ctx.postJSON(
				cmd.Context(),
				"prs/"+url.PathEscape(prNumber)+"/resolve-comments",
				resolveCommentsRequest{CommentIDs: commentIDs},
				&res,
			); err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "resolved %d review thread(s) on PR #%s\n", res.Resolved, prNumber)
			return err
		},
	}
	ctx.bindJSON(cmd, &asJSON)
	return cmd
}

func normalizePRNumber(raw string) (string, error) {
	raw = strings.TrimPrefix(strings.TrimSpace(raw), "#")
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return "", usageError{errors.New("PR number must be a positive integer")}
	}
	return strconv.Itoa(n), nil
}

// createPRRequest mirrors the daemon create-PR request.
type createPRRequest struct {
	RepoURL string `json:"repoUrl"`
	Head    string `json:"head"`
	Title   string `json:"title"`
	Body    string `json:"body,omitempty"`
	Base    string `json:"base,omitempty"`
}

type createPRResponse struct {
	PRNumber int    `json:"prNumber"`
	URL      string `json:"url"`
}

// claimCreatedPR links a freshly opened PR to the calling AO session (read from
// AO_SESSION_ID, as the other session commands do) through the daemon's claim
// endpoint, so the link does not wait for the SCM observer's automatic
// discovery. Outside a session it does nothing. The PR already exists by now,
// so a failed claim is reported on stderr and never fails the command: a retry
// would open a second PR, and discovery can still link this one later.
func (c *commandContext) claimCreatedPR(cmd *cobra.Command, prURL string) {
	raw := strings.TrimSpace(os.Getenv("AO_SESSION_ID"))
	if raw == "" || strings.TrimSpace(prURL) == "" {
		return
	}
	stderr := cmd.ErrOrStderr()
	sessionID, err := normalizeSessionID(raw)
	if err != nil {
		fmt.Fprintf(stderr, "warning: PR opened but not claimed for the session: %v\n", err)
		return
	}
	var res claimPRResponse
	req := claimPRRequest{PR: prURL, AllowTakeover: true}
	if err := c.postJSON(cmd.Context(), "sessions/"+url.PathEscape(sessionID)+"/pr/claim", req, &res); err != nil {
		fmt.Fprintf(stderr, "warning: PR opened but claiming it for session %s failed (run `ao session claim-pr %s` to retry): %v\n", sessionID, prURL, err)
		return
	}
	fmt.Fprintf(stderr, "claimed PR for session %s\n", sessionID)
}

func newPRCreateCommand(ctx *commandContext) *cobra.Command {
	var title, body, base, head string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "create --title <title> [--body <text>] [--base <branch>] [--head <branch>]",
		Short: "Open a pull request on a Bitbucket Cloud repository",
		Long: "Open a pull request from an already pushed branch and print its URL. Inside an AO session (AO_SESSION_ID set) the PR is also claimed for that session right away. The provider is picked from " +
			"the origin remote of the current directory; only Bitbucket Cloud (bitbucket.org, also its ssh.bitbucket.org and altssh.bitbucket.org aliases) is handled here, " +
			"so keep using `gh pr create` on GitHub. --head defaults to the checked-out branch and --base to " +
			"the repository's default branch.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := createPRRequest{
				Title: strings.TrimSpace(title),
				Body:  body,
				Base:  strings.TrimSpace(base),
				Head:  strings.TrimSpace(head),
			}
			if req.Title == "" {
				return usageError{errors.New("usage: --title is required")}
			}
			remote, err := ctx.deps.CommandOutputInDir(cmd.Context(), "", "git", "remote", "get-url", "origin")
			if err != nil {
				return fmt.Errorf("read the origin remote (this repository needs an origin on bitbucket.org): %w: %s", err, strings.TrimSpace(string(remote)))
			}
			req.RepoURL = strings.TrimSpace(string(remote))
			if req.Head == "" {
				branch, err := ctx.deps.CommandOutputInDir(cmd.Context(), "", "git", "rev-parse", "--abbrev-ref", "HEAD")
				if err != nil {
					return fmt.Errorf("read the current branch: %w", err)
				}
				req.Head = strings.TrimSpace(string(branch))
				if req.Head == "" || req.Head == "HEAD" {
					return usageError{errors.New("usage: detached HEAD; pass --head <branch>")}
				}
			}
			// ls-remote --exit-code exits 2 with no output when the ref is absent;
			// any output with a failure is a real git error (auth, network).
			if out, err := ctx.deps.CommandOutputInDir(cmd.Context(), "", "git", "ls-remote", "--exit-code", "origin", "refs/heads/"+req.Head); err != nil {
				if detail := strings.TrimSpace(string(out)); detail != "" {
					return fmt.Errorf("check that %s is on origin: %w: %s", req.Head, err, detail)
				}
				return fmt.Errorf("branch %q is not on origin: push the branch to origin first", req.Head)
			}
			var res createPRResponse
			if err := ctx.postJSON(cmd.Context(), "prs", req, &res); err != nil {
				return err
			}
			if asJSON {
				if err := writeJSON(cmd.OutOrStdout(), res); err != nil {
					return err
				}
			} else if _, err := fmt.Fprintln(cmd.OutOrStdout(), res.URL); err != nil {
				return err
			}
			ctx.claimCreatedPR(cmd, res.URL)
			return nil
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "Pull request title (required)")
	cmd.Flags().StringVar(&body, "body", "", "Pull request description")
	cmd.Flags().StringVar(&base, "base", "", "Destination branch (default: the repository's default branch)")
	cmd.Flags().StringVar(&head, "head", "", "Source branch, already pushed (default: the checked-out branch)")
	ctx.bindJSON(cmd, &asJSON)
	return cmd
}
