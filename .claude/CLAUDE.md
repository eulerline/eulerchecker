# Project: Eulerchecker

Checks whether a test really depends on the change it claims to prove.
Design stage: there is no code yet. The open issues are the plan.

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

None yet. It arrives with the first Go code (`go test ./...`).

## Lint Command

`git diff --check "$(git hash-object -t tree /dev/null)" HEAD`

This is what the `ci` check runs: whitespace errors and conflict markers in
every tracked file.

## Local Dev Setup

Nothing to set up yet.

## Deploy

Nothing is deployed.

## Gotchas & Patterns

## Agent Overrides
