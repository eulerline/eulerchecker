# Project: Eulerchecker

Checks whether a test really depends on the change it claims to prove.
Early stage: the core exists (issue #2). The open issues are the plan.

## Scope rules

- The agreed scope is README.md, the open issues, and the design repository:
  https://github.com/eulerline/design (component-map.md, decisions.md,
  conventions.md). Do not widen it without asking the maintainer.
- Contracts before code. `docs/contract.md` follows conventions.md. Where it
  cannot, say which convention should change and why; do not work around it.
- At most ten open issues. A new one means closing or rejecting an old one.
  Reviews do not file follow-up issues.
- This repository is public. Nothing here names a project, organization or
  account outside the ones the design repository already names.

## Stack

Go (decision D9 in the design repository). One static binary, no server.

## Work Item Source

The GitHub issues of this repository are the plan.
`docs/exec-plan.md` is the file backlog a harness reads; its stories point at
issues and do not repeat them.

## Repo Hosting & Git

GitHub, `eulerline/eulerchecker`. Use the `gh` CLI.
`main` is protected: a pull request and a green `ci` check are required, for
administrators too. Nothing is pushed to `main` directly.

## Delivery Path

- Port: `forge.env` is present (`FORGE_PLATFORM=github`).
- Landing: PR + required checks; no integration queue in this repository.
  **Publish the pull request and stop.** An agent never merges here. Merging
  is the maintainer's step.

## Test Command

`go test ./...`

The tests build the program and run it against small repositories they
create, so they need `git` and `sh`.

## Lint Command

`git diff --check "$(git hash-object -t tree /dev/null)" HEAD`

This is what the `ci` check runs: whitespace errors and conflict markers in
every tracked file. For Go code also `gofmt -l .` (must print nothing) and
`go vet ./...`.

## Local Dev Setup

Go, at least the version in `go.mod`. No other dependencies.

## Deploy

Nothing is deployed.

## Gotchas & Patterns

## Agent Overrides
