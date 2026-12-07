# upstream-sync

Keeps the fork's `main` (upstream plus the fork's patches) current with `upstream/main`.
Run it by hand or wrap it in any scheduler (cron, a systemd timer, a CI job); it does one
sync per invocation.

1. Fetches `upstream` and `origin`. If `origin/<target>` already contains `upstream/main`: nothing to do (exit 0).
2. Otherwise merges `upstream/main` into `origin/<target>` on a local branch in a sibling worktree (`<repo>-sync`).
3. Conflict-free merge with green checks: fast-forwards `origin/<target>` (exit 0, never forced).
4. Conflicts or red checks: a resolver edits the worktree (below). A resolved merge never reaches the target branch automatically; it is pushed only to `sync/upstream-<UTC yyyymmdd-HHMM>` for review (exit 10).

The target branch is `main` unless `AO_SYNC_TARGET_BRANCH` says otherwise. The job never pushes to `upstream`, never force-pushes and never touches the checkout you invoked it from (it needs `origin` and `upstream` remotes with different URLs).

## Pluggable programs

Each is a single executable path (paths with spaces are fine). A flag wins over its env var, which wins over the bundled default.

| Flag | Env var | Default |
| --- | --- | --- |
| `--checks` | `AO_SYNC_CHECKS` | `checks.sh`: run in the sync worktree, exit 0 = green |
| `--resolver` | `AO_SYNC_RESOLVER` | built-in restricted Claude Code session (optional, see below) |
| `--notify` | `AO_SYNC_NOTIFY` | `notify.sh`: appends to `status.log`, prints `notify=local-only` |

A notifier receives one text argument; if its last output line is `notify=<status>` the status is recorded in `sync.log`. A resolver runs in the worktree with `AO_SYNC_UPSTREAM_SHA`, `AO_SYNC_BRANCH`, `AO_SYNC_TARGET_BRANCH` and `AO_SYNC_LOG_DIR` exported.

Options: `sync.sh [--repo PATH] [--checks PROGRAM] [--resolver PROGRAM] [--notify PROGRAM] [--dry-run] [--debug]`. `--repo` defaults to the checkout containing the script (or `AO_SYNC_REPO`). `--dry-run` still fetches and checks preconditions, then stops before any merge or push.

## Resolver and safety model

- The built-in resolver is optional and needs the `claude` CLI. It runs a session in the worktree with file tools only (`Read,Edit,Write,Grep,Glob`; no shell, no git, no network, no MCP), a script-written settings file with no hooks and deny rules for common credential directories under `$HOME`, `/etc` and the invoking checkout, and no other settings sources. A worktree that carries its own agent settings is refused before the resolver starts. The prompt (`resolve-prompt.md`) takes only three controlled values (SHA, branch, target branch). Use `--resolver` / `AO_SYNC_RESOLVER` to replace it with your own program, or point it at a program that exits non-zero to always escalate. Residual risk: the session reads untrusted upstream files (prompt injection); containment is the tool restriction, the deny rules, the path-scope check, the secret scan, and the fact that a needs-human result is never pushed.
- After the resolver the script verifies: HEAD still attached to the sync branch, merge still in progress (the resolver did not commit), no conflict markers, the test-weakening guard, and green checks. Then it commits and pushes only to the sync branch (explicit `HEAD:refs/heads/<branch>`, verified with `ls-remote`) and notifies.
- Test-weakening guard (heuristic; compares the staged result with both parents and the merge base, so one-sided upstream or fork changes are legitimate): fails if a test file (`*_test.go`, `*.test.*`, `*.spec.*`) present in both parents is deleted or renamed away, a skip/only/todo marker is added, or an assertion/test-definition line is removed that the other side did not itself remove. Not covered: conditions like `if got != want {`, early returns, `__tests__` naming, paths with spaces.
- Config guard: if the resolver authored a change in package.json, lockfiles, go.mod, go.sum, .npmrc, go.work, Makefile/Taskfile, vite/vitest/playwright config, .golangci, a workflow, an agent settings directory, .mcp.json, CLAUDE.md or AGENTS.md, the checks are NOT run.
- Path scope: only conflicted files (for red checks after a clean merge: only files the merge brought in) may be resolver-authored; any other changed or new path is needs-human.
- Secret scan: before any push, added lines of resolver-authored paths are scanned with gitleaks (`AO_SYNC_GITLEAKS`: empty = on PATH, `none` = off, else a program path) or, without it, a regex for common token and key formats. A hit is needs-human.
- Needs-human (path scope, config guard, secret scan): exit 20, result `needs-human`, nothing is pushed. The worktree and local `sync/upstream-*` branch are kept; the next run removes the worktree but not the branch.
- Unresolved: exit 20, nothing is pushed except, after a clean merge with red checks, the committed merge on its sync branch for inspection. The conflict diff and `SYNC_SUMMARY.md` stay in the log directory.

## Operation

Exit codes: 0 landed or nothing to do, 10 resolved and pushed to a sync branch (awaiting land), 20 unresolved or needs a human (target branch untouched), 30 precondition failure (lock held, remote missing, push rejected, fetch failed), 2 bad usage.

Checks (`checks.sh`): gofmt, go build, go vet, `go test -race -count=1 -timeout=10m -json ./...`, golangci-lint (only the pinned CI version; another or missing version is SKIPPED), frontend `npm ci`, `npm run typecheck`, `npm run typecheck:e2e`, `npx vitest run`, and the sqlc and API codegen drift checks. A skipped item makes the result "green with skips", never plain green.

Known-red baseline: `known-red.txt` lists failures that already exist on the fork's `main` (missing CLIs, timeouts, unresolved modules), as normalised `kind|scope|name` lines (`known-red.sh`). Only failures NOT in the list make `checks.sh` exit 1. Entries ending in `|*` are package/file-level seeds; narrow them with `regen-known-red.sh` (runs the full suites, 20+ minutes, from a clean checkout of `main` after `npm ci`) and review the diff first.

Safety details: the lock holds the PID (liveness check) and is cleaned on INT/TERM/EXIT; timed jobs run in their own process group which is killed on completion, timeout or signal; a leftover `<repo>-sync` worktree from a killed run is removed only if git registers it as a worktree of this repo; the worktree HEAD must still equal the merge commit before the target is pushed; the resolver is limited to 45 min (`AO_SYNC_RESOLVER_TIMEOUT`, seconds) and the checks to 60 min (`AO_SYNC_CHECKS_TIMEOUT`).

Logs: `${AO_SYNC_LOG_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/ao-upstream-sync}/` holds `sync.log` (one line per run, with `skipped=<items>` when checks skipped something), `<timestamp>.log` (full output), `<timestamp>-SUMMARY.md`, `<timestamp>-conflict.diff` and `status.log` (every notification). Files older than 30 days are pruned. `--debug` adds DEBUG lines.

Tests: `scripts/upstream-sync/test/sync_test.sh` (temporary bare repos, fake claude on PATH, no network).
