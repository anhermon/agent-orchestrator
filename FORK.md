# agent-orchestrator fork: Bitbucket Cloud and local repos

A temporary fork of agent-orchestrator. It is upstream plus a small set of patches,
and it will be retired once upstream supports these features.

## What the fork adds
- Bitbucket Cloud repositories (REST 2.0): PR observation, comments, checks, merge,
  `ao pr create`, and automatic linking of a session's PR (the token's account opened
  it from the session's branch). Remotes using `ssh.bitbucket.org` or
  `altssh.bitbucket.org` (for example via a git `insteadOf` rewrite) are treated as
  `bitbucket.org`.
- Local repositories with no remote: import does not require creating a GitHub
  repository, and the default branch is resolved locally (`ao.defaultBranch`,
  `init.defaultBranch`, a single `main`/`master`, then the checked-out branch).
- Desktop auto-update is disabled in fork builds (the upstream feed has no such
  support, so an updating build would revert it). Build with
  `AO_FORK_ENABLE_UPDATES=1` to keep updates on.

## Staying in sync
`scripts/upstream-sync/sync.sh` merges `upstream/main` into the fork's `main` in a
temporary sibling worktree and runs the checks. A clean merge with green checks is
fast-forward pushed to `origin/main`. Conflicts or red checks go to a resolver, and the
result is pushed only to `sync/upstream-<UTC yyyymmdd-HHMM>` for review. It never
pushes to upstream and never force-pushes. See `scripts/upstream-sync/README.md`.

## Clone and build
Clone this repository from its GitHub URL.
Build and test as described in `AGENTS.md`.

## Bitbucket setup
Credentials only; there is no config file entry. Restart the daemon after changing them.
- Create an Atlassian API token. Believed scopes (inferred from the endpoints used):
  `read:pullrequest:bitbucket`, `write:pullrequest:bitbucket`,
  `read:repository:bitbucket`, `read:pipeline:bitbucket`, `read:user:bitbucket`
  (needed for auto-linking). On a 403, check scopes first.
- Auth is HTTP basic: the Atlassian account email and the API token.
- Environment variables, first complete pair wins: `AO_BITBUCKET_USERNAME` with
  `AO_BITBUCKET_API_TOKEN`, then `BITBUCKET_USERNAME` with `BITBUCKET_API_TOKEN`.
- macOS Keychain, tried after env: service `ao-bitbucket`, account = the username
  (`security add-generic-password -s ao-bitbucket -a <username> -w`). Without a username
  env var, the account name of the `ao-bitbucket` item is used as the username; the env
  vars take precedence when set.
- Nothing configured is silent (Debug log, provider not registered). A half-set
  configuration logs the Warn `scm provider disabled: setup failed`; a rejected token
  logs `no usable token`.

## Limitations
- Bitbucket Cloud only; no Server or Data Center, no custom ports (except
  `altssh.bitbucket.org:443`), no Bitbucket issue tracker.
- `RequestReview`, merge queue, reopening a declined PR, draft changes and comment
  attachments are unsupported. Failed-check log tails work for Pipelines only.
- PR diffs from a fork source repository, or from a deleted source branch, are not
  available locally.
- Merge is asynchronous: if the PR is not `MERGED` within 10 seconds the adapter
  returns `ErrMergePending`; check the PR before retrying.
- `ao pr create` opens PRs on Bitbucket Cloud only (GitHub and GitLab origins get 501;
  use `gh` / `glab`). The source branch must already be pushed.
