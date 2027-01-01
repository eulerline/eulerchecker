# Exec plan

The backlog an agent harness reads in this repository.

The GitHub issues are the plan. This file does not repeat them: a story here is
one line that points at an issue, plus the fields a harness needs to work it.
At most ten issues are open at a time, and this file never holds work that has
no issue, apart from repository setup.

States: New, InDevelopment, Deployed, Released. A story marked `[New]` is ready
for an agent.

## Requirements

None yet. The contract (issue #1) is where the behaviour gets stated.

## Stories

### [InDevelopment] STORY-1: Onboard the repository to the agent harness

#### Satisfies
- none (repository setup)

#### Approach
Declare the governance rung, the protected paths, the tracking mode, the
delivery path and the feedback transport.

#### Target files
- .claude/CLAUDE.md
- .claude/gate.json
- .claude/onboarding.json
- docs/exec-plan.md
- forge.env
- feedback.env
- .gitignore

#### Verify
`git diff --check "$(git hash-object -t tree /dev/null)" HEAD`

#### Feature toggle
none

#### Dependencies
none

#### Routing
implementer

### [InDevelopment] STORY-2: Build the core in Go

#### Satisfies
- none yet (the requirements from the contract are not adopted here yet)

#### Approach
Issue #2. What the tool must do is in `docs/contract.md`.

#### Target files
- go.mod
- *.go

#### Verify
`go test ./...`

#### Feature toggle
none

#### Dependencies
none

#### Routing
implementer
