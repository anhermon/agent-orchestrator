package claudecode

import "testing"

func TestReviewerSubmitCommandAllowed(t *testing.T) {
	post := func(body string) string {
		return `printf '%s' '{"event":"COMMENT","body":"` + body + `"}' | ` +
			`gh api --method POST repos/acme/app/pulls/12/reviews --input - --jq '.id'`
	}
	submit := func(session string) string {
		return `printf '%s' 'ok' | ao review submit --session ` + session + ` --run run-1 --verdict approved --body -`
	}
	tests := []struct {
		name    string
		command string
		worker  string
		want    bool
	}{
		{"review POST", post("looks good"), "w-1", true},
		{"apostrophe escaped as '\\''", post(`it'\''s fine`), "w-1", true},
		{"apostrophe escaped as '\"'\"'", post(`it'"'"'s fine`), "w-1", true},
		{"command substitution between quotes", post(`x'"$(id)"'y`), "w-1", false},
		{"unescaped apostrophe", post(`it's fine`), "w-1", false},
		{"chained command", post("ok") + "; touch pwned", "w-1", false},
		{"submit for the worker", submit("w-1"), "w-1", true},
		{"submit for another worker", submit("w-2"), "w-1", false},
		{"submit for a dotted worker id", submit("acme.dev-2"), "acme.dev-2", true},
		{"submit for a dotted prefix of the worker", submit("acme.dev"), "acme.dev-2", false},
		{"submit with a trailing dot", submit("acme."), "acme.", false},
		{"launch without a worker", post("ok"), "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReviewerSubmitCommandAllowed(tt.command, tt.worker); got != tt.want {
				t.Fatalf("ReviewerSubmitCommandAllowed(%q) = %v, want %v", tt.command, got, tt.want)
			}
		})
	}
}

// The exact commands the Bitbucket review prompt emits (heredoc form and the
// printf fallback) must pass the gate, or the reviewer is silently denied.
func TestReviewerSubmitCommandAllowedBitbucketPromptCommands(t *testing.T) {
	const payload = `{"body":"it's fine","comments":[{"path":"a.go","line":3,"side":"RIGHT","body":"[P1] $(x) ` + "`y`" + `"}]}`
	heredoc := func(command, body string) string {
		return command + " <<'AO_REVIEW_EOF'\n" + body + "\nAO_REVIEW_EOF"
	}
	const postCmd = "ao review post-comments --session w-1 --run run-1"
	const submitCmd = "ao review submit --session w-1 --run run-1 --verdict changes_requested --body -"
	tests := []struct {
		name    string
		command string
		want    bool
	}{
		{"post-comments heredoc", heredoc(postCmd, payload), true},
		{"post-comments heredoc, dotted run", heredoc("ao review post-comments --session w-1 --run run.1:a-b", payload), true},
		{"post-comments printf fallback", `printf '%s' '{"body":"it'\''s fine"}' | ` + postCmd, true},
		{"post-comments base64 pipe is not a reviewer-gate shape", `printf '%s' 'e30=' | base64 --decode | ` + postCmd, false},
		{"submit without review id heredoc", heredoc(submitCmd, "## Review\nneeds work"), true},
		{"submit without review id printf fallback", `printf '%s' 'needs work' | ` + submitCmd, true},
		{"post-comments for another worker", heredoc("ao review post-comments --session w-2 --run run-1", payload), false},
		{"post-comments printf for another worker", `printf '%s' '{}' | ao review post-comments --session w-2 --run run-1`, false},
		{"post-comments without run", heredoc("ao review post-comments --session w-1", payload), false},
		{"post-comments extra flag", heredoc(postCmd+" --extra", payload), false},
		{"post-comments chained command", heredoc(postCmd, payload) + "\ntouch pwned", false},
		{"post-comments chained with semicolon", `printf '%s' '{}' | ` + postCmd + `; touch pwned`, false},
		{"post-comments redirected", `printf '%s' '{}' | ` + postCmd + ` > out.txt`, false},
		{"post-comments heredoc redirected", heredoc(postCmd+" > out.txt", payload), false},
		{"post-comments with substitution in run", heredoc("ao review post-comments --session w-1 --run $(id)", payload), false},
		{"post-comments interior terminator", postCmd + " <<'AO_REVIEW_EOF'\n{}\nAO_REVIEW_EOF\ntouch pwned\nAO_REVIEW_EOF", false},
		{"other ao review subcommand", heredoc("ao review trigger --session w-1 --run run-1", payload), false},
		{"post-github is not post-comments", heredoc("ao review post-github --session w-1 --run run-1", payload), false},
		{"gh api review post still allowed", `printf '%s' '{"event":"COMMENT"}' | gh api --method POST repos/acme/widgets/pulls/7/reviews --input - --jq '.id'`, true},
		{"gh api other endpoint still denied", `printf '%s' '{}' | gh api --method POST repos/acme/widgets/issues/7/comments --input - --jq '.id'`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReviewerSubmitCommandAllowed(tt.command, "w-1"); got != tt.want {
				t.Fatalf("ReviewerSubmitCommandAllowed(%q) = %v, want %v", tt.command, got, tt.want)
			}
		})
	}
}
