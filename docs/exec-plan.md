# Exec plan

The backlog an agent harness reads in this repository.

The GitHub issues are the plan. This file does not repeat them: a story here is
one line that points at an issue, plus the fields a harness needs to work it.
At most ten issues are open at a time, and this file never holds work that has
no issue, apart from repository setup.

States: New, InDevelopment, Deployed, Released. A story marked `[New]` is ready
for an agent.

<!-- DEFERRED: AB#3 (M4, M6, M7, M8, M9, M10, M11, M12, M13, M14, M15, M16) -->

## Requirements

What the tool must do, stated for a person who has not read the code. The
precise promises are in `docs/contract.md`. A test names the requirement it
proves with a `@verifies` comment.

Where the tool runs in a pipeline, REQ-6, REQ-7 and REQ-9 to REQ-12 hold only
if the change cannot alter the workflow that runs the check. Neither the tool
nor the action can ensure that; whoever uses the check must. The known limit on
the workflow file in STORY-5 says why and how. A result also holds only for the
base it was judged against, while the platform may show it on every change
request with the same head. The known limit on shared results in STORY-5 says
what that leaves open.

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

### REQ-9: The tests a change touches shall be judged with commands the base defines

#### Context
A pipeline knows which files a change touches, not how to run them. If the
change itself said how its tests are run, it could choose a command that always
fails without it. So the way from a test file to a test command is part of the
configuration on the protected base. Actors: the Author of a change, the
Maintainer who keeps the base, the Pipeline that asks for a verdict.

#### Behavior
```gherkin
Scenario: The Pipeline judges the tests a change touches
  Given the Maintainer has defined on the base how tests of a kind are run
    And the Author's change adds or alters a test of that kind
  When the Pipeline asks for the tests of the change to be judged
  Then each test the change touches shall get a verdict
    And the command that was run for it shall be the one the base defines

Scenario: A change that touches no test is not a pass
  Given the Author's change alters implementation and touches no test
  When the Pipeline asks for the tests of the change to be judged
  Then the result shall be cannot falsify
    And the reason shall say that the change touches no test

Scenario: A test the base has no command for is not a pass
  Given the Author's change touches a test that no definition on the base covers
  When the Pipeline asks for the tests of the change to be judged
  Then the result shall be cannot falsify
    And the reason shall name that test

Scenario: The change cannot alter how its own tests are run
  Given the Author's change also alters how tests are run
  When the Pipeline asks for the tests of the change to be judged
  Then the commands shall be the ones the base defined before the change

Scenario: A file name cannot add to the command
  Given the Author's change adds a test whose name holds characters a shell acts on
  When the Pipeline asks for the tests of the change to be judged
  Then the name shall reach the command as one argument
    And nothing in the name shall be run
```

### REQ-10: A published version shall be verified before it runs

#### Context
The check runs inside other people's pipelines with their code checked out. A
caller must be able to name an exact version and know that what runs is what
was published. Actors: the Maintainer who publishes, the Pipeline that fetches.

#### Behavior
```gherkin
Scenario: The Maintainer publishes a version
  When the Maintainer publishes a version
  Then the version shall offer one program per supported platform
    And it shall offer a checksum for each program

Scenario: The Pipeline runs a verified version
  Given a published version and its checksums
  When the Pipeline fetches that exact version
    And the program matches its published checksum
  Then the program shall be run

Scenario: A program that does not match is never run
  Given a published version and its checksums
  When the Pipeline fetches a program that does not match its published checksum
  Then the program shall not be run
    And the check shall fail and say why
```

### REQ-11: A change request shall show one check result that follows the verdict

#### Context
Tests are judged from outside whoever wrote them only if the answer appears
where reviewers look, and only if a run that could not answer never shows as
green. Actors: the Author, the Reviewer, the Pipeline.

#### Behavior
```gherkin
Scenario Outline: The Reviewer sees the verdict on the change request
  Given the Author has opened a change request
  When the Pipeline judges its tests and the result is <result>
  Then the Reviewer shall see one check that <shows>
    And the check shall name each test with its verdict and reason

  Examples:
    | result         | shows  |
    | falsified      | passes |
    | exempt         | passes |
    | not falsified  | fails  |
    | cannot falsify | fails  |

Scenario: A run that reaches no answer is not a pass
  Given the Author has opened a change request
  When the Pipeline's run ends without an answer
  Then the Reviewer shall see a check that fails
```

### REQ-12: An exemption shall count only when a maintainer who is not an author of the change marked it

#### Context
The tests of a refactor rightly pass without it, so such a change needs an
exemption. An exemption the author could give themselves, or cause automation
to give, would be a way past the check. A mark that outlived new commits, or a
move to another base branch, would exempt work that nobody had looked at. So
it counts only for the base and head it was set on, lapses when anyone changes
either, and has to be set again. Actors: the Author, who opened the change
request; another Maintainer, a person who may maintain the repository and who
neither opened the change request nor pushed or authored any commit in it; the
Pipeline.

#### Behavior
```gherkin
Scenario Outline: Another Maintainer marks the change as exempt
  Given the Author has opened a change request
    And another Maintainer has marked it as <mark>
  When the Pipeline judges the change request
  Then the result shall be exempt with the reason <reason>

  Examples:
    | mark                | reason              |
    | no behaviour change | no behaviour change |
    | tests only          | tests only          |

Scenario: The Author's own mark does not count
  Given the Author has marked their own change request as exempt
  When the Pipeline judges the change request
  Then the tests shall be judged as if there were no mark

Scenario: A mark set by automation does not count
  Given an app, a bot or a workflow token has marked the change request as exempt
  When the Pipeline judges the change request
  Then the tests shall be judged as if there were no mark

Scenario: A mark by a Maintainer who worked on the change does not count
  Given the Author has opened a change request
    And a Maintainer who pushed or authored a commit in it has marked it as exempt
  When the Pipeline judges the change request
  Then the tests shall be judged as if there were no mark

Scenario: A mark by a person who may not maintain the repository does not count
  Given a person who may not maintain the repository has marked the change request as exempt
  When the Pipeline judges the change request
  Then the tests shall be judged as if there were no mark

Scenario: A mark lapses when new commits are pushed
  Given another Maintainer has marked the change request as exempt
    And new commits have been pushed to it since the mark was set
  When the Pipeline judges the change request
  Then the tests shall be judged as if there were no mark

Scenario: A mark lapses when the change request is pointed at another base
  Given another Maintainer has marked the change request as exempt
    And it has been pointed at another base branch since the mark was set
  When the Pipeline judges the change request
  Then the tests shall be judged as if there were no mark

Scenario: The dates in a commit do not keep a mark alive
  Given another Maintainer has marked the change request as exempt
    And a commit dated before the mark has been pushed after it
  When the Pipeline judges the change request
  Then the tests shall be judged as if there were no mark

Scenario: Who marked the change is read from the platform
  Given text or files in the change claim that it is exempt
  When the Pipeline judges the change request
  Then the claim shall be ignored
    And only the platform's own record of who marked it shall count
```

### REQ-13: The program shall be fetched only from this project's own published releases

#### Context
REQ-10 makes sure that the program matches its published checksum. That proves
nothing when the program and the checksum come from the same wrong place. A
pipeline may run on a platform with another address, where the name of this
project's organization can belong to someone else. Where the program comes from
must not depend on where the pipeline runs. Actors: the Pipeline; a Stranger,
who owns this project's organization name on the platform the Pipeline runs on.

#### Behavior
```gherkin
Scenario: The Pipeline fetches the program from this project's releases
  Given a published version in this project's own releases
  When the Pipeline fetches that version
  Then the program and its checksums shall come from this project's own releases

Scenario: A Stranger's release of the same name is never run
  Given the Pipeline runs on a platform with another address
    And a Stranger has published a program and matching checksums there under this project's name
  When the Pipeline fetches the version
  Then nothing shall be fetched from the Stranger's release
    And the Stranger's program shall not be run

Scenario: Releases that cannot be reached are not replaced
  Given this project's own releases cannot be reached
  When the Pipeline fetches the version
  Then no program shall be run
    And the check shall fail and say where it tried to fetch from
```

## Stories

### [Deployed] STORY-1: Onboard the repository to the agent harness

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

### [Deployed] STORY-2: Build the core in Go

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

### [Deployed] STORY-3: Judge the tests a change touches, with commands from the base

#### Satisfies
- REQ-9

#### Approach
Issue #3, first part. The tool gains a way to be asked for "the tests of this
change" instead of being handed test commands.

Contract first: `docs/contract.md` is changed in the same pull request, before
the code, and the maintainer accepts that text. It must follow the shared
conventions; if it cannot, stop and say which convention should change.

- The configuration read from the base gains a list that pairs a pattern with
  a command template. A template may refer to the path of the test file and to
  its directory.
- A flag asks the tool to work out the test commands itself: every test file
  the change adds or alters, matched against that list in order, first match
  wins, equal commands run once.
- A value put into a template reaches the shell as one quoted argument.
- Two new reasons for cannot falsify: the change touches no test, and a test
  the change touches has no command. Both join the closed list in the contract
  and in `docs/verdict.v1.schema.json`.
- The flag and `--test-command` together are a usage error.

Every test names its requirement with a `@verifies` comment, and REQ-9 joins
`.claude/requirements.json` in the same change.

#### Target files
- docs/contract.md
- docs/verdict.v1.schema.json
- internal/checker/*.go
- .claude/requirements.json
- README.md

#### Verify
`go test ./...`

#### Feature toggle
none

#### Dependencies
none

#### Routing
implementer

### [Deployed] STORY-4: Publish each version as binaries with checksums

#### Satisfies
- REQ-10

#### Approach
Issue #3, second part: the publishing half of REQ-10.

- A script outside `.github/` builds the program for each supported platform
  from a given version, without cgo and with trimmed paths, stamps the version
  into it, and writes one checksum file for all of them. Running it twice on
  the same commit gives the same checksums.
- A test runs the script for the platform it is on and checks that the program
  reports the version and matches its line in the checksum file.
- The release workflow that runs the script on a version tag and attaches the
  results to a release lives under `.github/`, which is protected: put its full
  text in the pull request description for the maintainer to commit. Actions
  are pinned by commit, as in `ci.yml`.

REQ-10 joins `.claude/requirements.json` in the same change.

#### Target files
- scripts/release.sh
- internal/checker/*.go
- internal/release/*_test.go
- .claude/requirements.json
- README.md

#### Verify
`go test ./...`

#### Feature toggle
none

#### Dependencies
none

#### Routing
implementer

### [Deployed] STORY-5: Run as a check on a change request

#### Satisfies
- REQ-10
- REQ-11
- REQ-12

#### Approach
Issue #3, third part. An action at the root of this repository (`action.yml`,
outside `.github/`) that another repository uses with one line.

- It takes an exact version, fetches that version's program and checksum file,
  and runs the program only if it matches.
- It reads the current base and head of the change request from the platform
  each time it runs, and asks the tool for the tests of the change (STORY-3).
- It fails when the current base or head differs from what the event or the
  checkout holds, or cannot be read, and says that a new event is needed. On
  GitHub a re-run of an earlier run uses the same `GITHUB_SHA` and `GITHUB_REF`
  as the event that started it. Without this rule, re-running a green run after
  the base was changed would judge the old base again and report green. The base
  differs when it is another branch, or when the change now starts from another
  commit. New commits on the base branch that leave that commit as it was are
  not a difference.
- It fails when the current base branch of the change request is not protected,
  or when it cannot read whether it is, and says so. The configuration is read
  from the base, so whoever can push to the base freely decides what passes.
  `docs/contract.md` makes the caller responsible for this, and here the action
  is the caller. A change request against an unprotected branch, for example
  one stacked on another, stays red until it is pointed at a protected one.
  Whether GitHub also reports a branch as protected when people can still push
  to it directly, and how the action can tell, is to be established when this
  story is built.
- It passes `--exempt` only for a label applied by a person who may maintain
  the repository and who neither opened the change request nor pushed or
  authored any commit in it. A label applied by an app, a bot or a workflow
  token never counts. Who applied it is read from the platform's record of the
  labelling. Whether it is still applied is read from the platform at run time
  too, not from the event, which may be old.
- The label names are inputs with defaults. Like the version and every other
  input they come from the workflow file, and the action cannot tell whether
  the change altered them. See the known limit on the workflow file below.
- The label counts only while no new commits have been pushed since it was
  applied, whoever pushed them. After that it has lapsed, and has to be
  applied again. The action checks this from the platform's record of the
  pushes. The author and committer dates of a commit are set by whoever makes
  it and must not be used to decide this.
- The label must also be newer than the last change of the base branch: the
  change request pointed at another one, or the branch rewritten so that the
  change starts from another commit. Whoever did it, the label has lapsed. The
  action checks this from the platform's own record too.
- If the action cannot establish that the label is newer than the push of the
  current head and the last change of the base branch, or that the person who
  applied it meets the rule above, the label does not count.
- The change request must be judged again when it is pointed at another base
  branch, not only when commits are pushed. A result for the old base says
  nothing about the new one. An action cannot start itself: the workflow that
  uses it has to start it, in this repository and in every other. On GitHub
  that workflow must name these types of the `pull_request` event:
  - `opened` and `reopened`, for the first result and for a change request that
    was closed in between;
  - `synchronize`, for new commits pushed to the change request;
  - `edited`, for a change request pointed at another base branch. It is also
    raised when the title or the text is edited, and the action then judges
    again as well;
  - `labeled` and `unlabeled`, for a label applied or taken away.
- The usage in `README.md` must show the workflow with all of these types, and
  say why `edited` is there. A workflow that names no types gets only `opened`,
  `synchronize` and `reopened`. Without `edited`, no new run starts when the
  base branch is changed, and a green result for the old base stays on the same
  head.
- Known limit, which the usage must state too: the change can edit the workflow
  file that judges it. Under the `pull_request` event, GitHub takes that file,
  and every input it passes to the action, from the change. A change request can
  drop the checking step and keep the job's name, or point the input for a label
  name at an unrelated label that a maintainer applied for another reason. The
  action cannot prevent either.
  - The usage must say that whoever uses the action has to protect the workflow
    file: for example with a required code owner review of `.github/`, with
    approvals dismissed when new commits are pushed. Without the dismissal
    GitHub keeps an approval when commits are pushed after it, and the workflow
    file can change unreviewed.
  - A required workflow that is enforced from outside the change protects the
    file too, and the usage must name its price. GitHub starts one only on
    `opened`, `synchronize` and `reopened`, whatever types it names. It does not
    judge again when the base or a label changes, so a green result for the old
    base, or for a label since taken away, can stay.
  - The usage must also say that `pull_request_target` is not the remedy. It
    runs in the context of the base repository's default branch, so the change
    cannot alter the workflow file, but judging the change there would run its
    code with that repository's privileges.
- Known limit, which the usage must state too: a check result belongs to the
  head commit, and every change request with that head shares it. GitHub's
  documentation says that a required check goes by the latest run of each
  workflow on that commit. So a change request that is red against its own base
  may be satisfied by a later green run that a second change request from the
  same head earned against another base, with every rule here followed in both
  runs. A result proves something only about the base it was judged against.
  - The rule on unprotected bases keeps a throwaway branch from serving as that
    other base, but only where the action runs. It does not help when the other
    base is protected too.
  - To be established when this story is built, and the usage must say what was
    found: whether a required check on one change request does accept a later
    green run that another one earned on the same head; and whether the second
    base can bring its own workflow file, without the checking step, since a
    `pull_request` run works on the merge of the change and its base.
    Protection of the workflow file on the first base would not reach that.
- Known limit, which the usage must state too: some events start no run,
  whatever the workflow names. The label is no longer valid, but the old result
  can stay visible until a run reads the current state from the platform. By the
  rules above a re-run does read it: it fails if the base or the head has
  changed, and otherwise goes by the labels as they are now. On GitHub the
  events that start no run are:
  - a rewritten base branch, for which the `pull_request` event has no type;
  - a change request pointed at another base, or a label taken away, by a
    workflow with its own token;
  - any of the events above while the change request has a merge conflict.

  Whether GitHub starts a run when it changes the base by itself, after the old
  base branch was deleted, is to be established when this story is built. If it
  does not, that joins this list. Two more things are to be established then,
  and the usage must say what was found: which new event carries the current
  base after the base branch was rewritten, and which result a required check
  goes by when one head has both a green run and a later one that failed, for
  the same base. The opposite order, across two bases, is in the limit on shared
  results above.
- The action may read the platform it runs on: the base and head of the change
  request, who opened it, who pushed and authored its commits, when commits
  were pushed, when its base branch was changed or rewritten, whether that
  branch is protected, which labels it has now, who set a label and when, and
  whether that is a person who may maintain the repository. The program never
  does; what it needs to know it gets as flags (design decision D10).
- It reports one check: green for exit code 0, red for every other exit code and
  whenever a rule above makes the action fail. The job summary holds each test,
  its verdict and its reason, taken from the document, and names the base they
  were judged against.
- The logic lives in a script that can be run and tested without the platform.
  Tests cover: a checksum that does not match, each verdict, a run without an
  answer, a label by the author, a label by another maintainer, a label by a
  maintainer who pushed or authored a commit in the change request, a label by
  a person who may not maintain the repository, a label set by automation, a
  label that lapsed when the author pushed new commits, a label that lapsed
  when someone else did, a commit pushed after the label but dated before it,
  a label applied before the base branch was changed, a label applied before
  the base branch was rewritten, a label whose age against the last push or the
  last change of the base branch cannot be established, a re-run of a green run
  after the change request was pointed at another base branch, a re-run after
  the base branch was rewritten, a re-run after new commits were pushed, a
  re-run after the label was taken away, a current base or head that cannot be
  read, a current base branch that is not protected, a base branch whose
  protection cannot be read.
- The workflow that uses the action in this repository lives under `.github/`:
  put its full text in the pull request description for the maintainer to
  commit. It must name the same event types as the usage in `README.md`. It must
  use a published version of the action, not the one in the checkout, which is
  the change's own. The known limits on the workflow file and on shared results
  hold here too, so the description also says how the maintainer can protect
  `.github/`, the dismissal of approvals included.

Done when the issue's own test is shown: a change request whose new test does
not depend on its change gets a red check that names the test. That needs the
maintainer's workflow commit and a published version, so the pull request says
how to show it and does not claim it.

REQ-11 and REQ-12 join `.claude/requirements.json` in the same change.

#### Target files
- action.yml
- action/*
- internal/action/*_test.go
- .claude/requirements.json
- README.md

#### Verify
`go test ./...`

#### Feature toggle
none

#### Dependencies
- STORY-3
- STORY-4

#### Routing
implementer

### [Deployed] STORY-6: A check started with an older base commit still follows the verdict

#### Satisfies
- REQ-11

#### Approach
Root cause: Hypothesis: not reproduced — `action/check.sh` requires the change to start from the same commit for the base commit named in the event as for the current tip of the base branch, so an event that names an older commit of the same branch keeps the check red.

Issue #20. A defect in the action of STORY-5.

- The script works out where the change starts twice: from the base commit in
  the event and from the current tip of the base branch. It fails when the two
  differ, and says that a new event is needed.
- With the same head, the two differ in two cases. The base branch was
  rewritten, which must stay red. Or the event names an older commit of the
  same branch than the change has already merged in, which is no reason to
  fail: the run judges against the current tip either way. Whether GitHub ever
  sends such an event is not known. The fix must not depend on the answer.
- Replace the comparison with the question it stands for: is the base commit
  in the event still part of the base branch as it is now? If it is the tip or
  an ancestor of the tip, the run goes on and judges against the current tip.
  If it is not, or if that cannot be established, the run fails as it does now.
- Every other rule of STORY-5 stays as it is: a changed head, another base
  branch, a rewritten base and a lapsed mark still fail or lapse as before.
- Tests cover: an event whose base commit is an ancestor of the tip while the
  change has merged the tip in, which is judged and follows the verdict; a
  rewritten base, which stays red; an event base whose place in the branch
  cannot be established, which is red.
- `README.md` says what a run does when the base branch has moved on since the
  event, where it describes repeated runs.

Done when a run whose event names an older commit of the unchanged base branch
shows the verdict of its tests, and a run after a rewrite of the base is still
red.

#### Target files
- action/check.sh
- internal/action/*_test.go
- README.md

#### Verify
`go test ./...`

#### Feature toggle
none

#### Dependencies
- STORY-5

#### Routing
debugger

### [Deployed] STORY-7: Fetch the program from this project's releases on every server

#### Satisfies
- REQ-13

#### Approach
Root cause: Hypothesis: not reproduced — `action/check.sh` builds the address of the program and of its checksums from `GITHUB_SERVER_URL`, which on GitHub Enterprise Server is that server, so both come from whoever owns this project's organization name there.

Issue #21. A defect in the action of STORY-5.

- The address the program and its checksums are fetched from no longer comes
  from the platform the job runs on. It is `https://github.com`, written in
  `action.yml` and handed to the script in the step's own environment. It is
  not an input, so a workflow cannot point it elsewhere.
- The script refuses to run without that address, and allows no redirect to
  another protocol, as now.
- The tests hand the script the address of their stand-in the same way.
- A pipeline that cannot reach `github.com` gets a red check that names the
  address it tried. Fetching from a mirror is not part of this story:
  `README.md` states it as a known limit.
- `README.md` says where the program comes from, on GitHub and on GitHub
  Enterprise Server.
- REQ-13 joins `.claude/requirements.json` in the same change.

Done when a run on a platform with another address fetches nothing from that
platform's organization of the same name, and a test shows it.

#### Target files
- action.yml
- action/check.sh
- internal/action/*_test.go
- .claude/requirements.json
- README.md

#### Verify
`go test ./...`

#### Feature toggle
none

#### Dependencies
- STORY-5
- STORY-6

#### Routing
debugger
