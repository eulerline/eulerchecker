# Exec plan

The backlog an agent harness reads in this repository.

The GitHub issues are the plan. This file does not repeat them: a story here is
one line that points at an issue, plus the fields a harness needs to work it.
At most ten issues are open at a time, and this file never holds work that has
no issue, apart from repository setup.

States: New, InDevelopment, Deployed, Released. A story marked `[New]` is ready
for an agent.

## Requirements

What the tool must do, stated for a person who has not read the code. The
precise promises are in `docs/contract.md`. A test names the requirement it
proves with a `@verifies` comment.

### REQ-1: A test that depends on the change is reported as falsified

#### Context
A passing test is only evidence for a change when it would fail without it. This is the good result, and the only ordinary one that lets a change through.

#### Behavior
```gherkin
Scenario: A test that needs the change
  Given a change whose test passes with it and fails without it
  When the test is judged
  Then the verdict is falsified and the exit code is 0
```

### REQ-2: A test that passes without the change is reported as not falsified

#### Context
A test that never exercised the change proves nothing about it. The author must be told, in a way a pipeline can act on.

#### Behavior
```gherkin
Scenario: A test that does not need the change
  Given a change whose test passes with it and also passes without it
  When the test is judged
  Then the verdict is not falsified and the exit code is 3
```

### REQ-3: A run that cannot answer the question is never a pass

#### Context
A missing runner, a crash, a test that already fails, a build that breaks without the change or an input that does not describe one change are not evidence. Counting any of them as a pass would defeat the tool.

#### Behavior
```gherkin
Scenario: The question cannot be answered
  Given a run whose inputs cannot be judged, or whose commands do not run cleanly or repeatably
  When the run ends
  Then the verdict is cannot falsify with a reason from a closed list, and the exit code is 65
```

### REQ-4: The working tree is left as it was found

#### Context
The tool changes the files of a checkout that someone else owns. They must get it back exactly, whether the run ends with an answer, an error, an interrupt, or is killed outright.

#### Behavior
```gherkin
Scenario: Everything is put back
  Given a clean checkout of the change
  When a run ends in any way, or a later run follows one that was killed
  Then every file the tool swapped has its content and permission bits back, tracked files equal the head, and files the commands created are still there
```

### REQ-5: Nothing outside the files of the change is put at risk

#### Context
A checkout can hold links that lead elsewhere and files nobody has committed. The tool must not write through the first or over the second, and two runs must not work in one checkout at once.

#### Behavior
```gherkin
Scenario: A path that is not safe to swap
  Given an implementation path that is a link, leads outside the checkout, or already holds something untracked
  When the run starts
  Then nothing is swapped and the verdict is cannot falsify
```

### REQ-6: A change cannot reconfigure the tool that judges it

#### Context
If the change under judgement could say what counts as a test or as exempt, it could make itself pass. What counts as implementation is worked out from the change with patterns that come from the protected base.

#### Behavior
```gherkin
Scenario: Configuration comes from the base
  Given a change that edits the tool's configuration
  When the change is judged
  Then the configuration of the base commit is used, and a mistake in it is a usage error
```

### REQ-7: An exemption is declared, never assumed

#### Context
Some changes have no behaviour to prove: documentation, a refactor, tests for behaviour that already exists. They need a result of their own that cannot be mistaken for falsified, and a change must not be able to grant it to itself.

#### Behavior
```gherkin
Scenario: A declared exemption
  Given a change declared exempt by the base's patterns or by the caller
  When the run starts
  Then the verdict is exempt, nothing is swapped and no command is run; a change with no implementation files that nobody declared is cannot falsify
```

### REQ-8: A caller can act on the exit code and one document alone

#### Context
The tool runs inside pipelines. They need one machine-readable answer, one exit code that follows it, and silence on standard output when there is no answer.

#### Behavior
```gherkin
Scenario: One answer per run
  Given a run with one or more test commands
  When the run reaches an answer
  Then standard output holds one document whose kind is the worst of the verdicts and the exit code follows it; a usage error prints no document
```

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
- REQ-1
- REQ-2
- REQ-3
- REQ-4
- REQ-5
- REQ-6
- REQ-7
- REQ-8

#### Approach
Issue #2. What the tool must do is in `docs/contract.md`.

#### Target files
- go.mod
- main.go
- internal/checker/*.go
- .claude/requirements.json

#### Verify
`go test ./...`

#### Feature toggle
none

#### Dependencies
none

#### Routing
implementer
