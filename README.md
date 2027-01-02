# Eulerchecker

Checks that a test really depends on the change it claims to prove.

> **Status: early.** The tool does what [docs/contract.md](docs/contract.md) says, from a terminal. It can run as a check on a GitHub pull request, see [Where it runs](#where-it-runs), but it has not been tried as a required check on a real repository yet. The open issues are the plan.

## The problem

A new test that passes proves little on its own. It may pass because the change works, or because it never exercised the change at all. Tests written quickly, by people or by coding agents, are often the second kind, and a green run does not show the difference.

## What it does

For a change and its tests, Eulerchecker:

1. puts the implementation back to how it was before the change,
2. keeps the new tests,
3. runs the tests,
4. and requires them to **fail**.

If the tests still pass without the change, they do not depend on it.

Your working tree is restored exactly afterwards, on every exit path.

## Try it

```sh
go build .
./eulerchecker --base main --head HEAD --test-command 'go test ./pkg/...'
```

Or let the base say how tests are run, and judge every test the change adds or alters:

```sh
./eulerchecker --base main --head HEAD --changed-tests
```

The commands come from `test_commands` in `.eulerline/eulerchecker.json`, read from the commit given as `--base`. Only take a commit of a protected branch. See [The tests a change touches](docs/contract.md#the-tests-a-change-touches).

Run it in a clean checkout of the head. The answer is the exit code (0 falsified, 3 not falsified, 65 cannot falsify) and one JSON document on standard output.

## Releases

`sh scripts/release.sh <version> <output-dir>` builds what a version offers into an empty directory: one program each for `linux/amd64`, `linux/arm64`, `darwin/amd64` and `darwin/arm64`, named `eulerchecker_<os>_<arch>`, and `checksums.txt` with the SHA-256 checksum of each. Windows is not supported: the program needs `sh`, process groups and `flock`.

`--version` prints the version a program was built as, and `dev` for one built any other way. Built from a clean checkout with the same Go version, the same commit gives the same checksums, so a published version can be rebuilt and compared; `go version <program>` shows which Go version built it. The script does not check that the checkout is clean: a source file that is not committed is built in too.

A version is published when its tag is pushed: `v1.2.3`, or `v1.2.3-rc.1` for a version to try out. The `release` workflow then runs the tests, runs the script and attaches the programs and `checksums.txt` to a release of that tag. It does not replace a release that exists.

## Verdicts

| Verdict | Meaning |
|---|---|
| **Falsified** | The test fails without the change. It depends on it. This is the good result |
| **Not falsified** | The test passes without the change. It proves nothing about it |
| **Cannot falsify** | The test could not be run in a way that answers the question, for example the build broke |

"Cannot falsify" is never treated as a pass.

## How it differs from mutation testing

Mutation testing makes many small edits across the code and asks whether any test notices. It is thorough and slow. Eulerchecker asks one cheaper question about one change: do these tests need this change? That makes it suitable as a check on every change request.

## Where it runs

As a check in your platform's CI, so that the tests are judged from outside whoever wrote them. That holds only if the change cannot also alter the workflow that runs the check, and a result holds only for the base it was judged against; see the known limits below. It can also be run from a terminal.

### On GitHub

This repository is an action. A workflow in the repository to be checked uses it:

```yaml
name: eulerchecker
on:
  pull_request:
    types: [opened, reopened, synchronize, edited, labeled, unlabeled]
permissions:
  contents: read
  pull-requests: read
jobs:
  eulerchecker:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
        with:
          ref: ${{ github.event.pull_request.head.sha }}
          fetch-depth: 0
          persist-credentials: false
      # Set up here what the tests need to run. Code of the change that runs
      # here can tamper with the check; see the known limits.
      - uses: eulerline/eulerchecker@<commit of a published version>
        with:
          version: <that version, without the "v">
```

Version `0.1.0-rc.1` was published before the action existed. Its program can be named as `version`, but the action has to come from a later commit.

Name both the action and `version` exactly. The commit fixes the script, and `version` fixes the program. The checksum comes from the same release as the program. It shows that the program is the one the release offers, not that nobody has replaced both.

**Where the program comes from.** On GitHub and on GitHub Enterprise Server alike, the action fetches the program and its checksums from this project's releases, `https://github.com/eulerline/eulerchecker/releases`. It does not take the address from the server the job runs on, where the name `eulerline` can belong to someone else. The address is written in `action.yml` and no input changes it. So the runner has to reach `github.com`, and the host it redirects the download to, over HTTPS. If it cannot, the check is red and says which address it tried. The download reads no curl settings file, so a proxy or a certificate authority that the runner needs for it has to be set in the environment, for example as `https_proxy` and `CURL_CA_BUNDLE`. Neither do the calls to GitHub's API, which carry the token. None of this covers the action itself. `uses:` is looked up on the server the job runs on, so on GitHub Enterprise Server the `eulerline/eulerchecker` found there can be someone else's, with its own `action.yml` and script. There only the full commit id of a published version in `uses:` keeps that out; a tag or a branch does not.

The base branch must be protected, and its `.eulerline/eulerchecker.json` must say how tests are run; see [The tests a change touches](docs/contract.md#the-tests-a-change-touches). The program reads that file from the commit the change starts from, which the author chooses by choosing where to branch. So the check is red unless the file there is the same as at the current tip of the base branch, or is missing in both. After the file changes on the base, the next run of every open change request is red, exempt or not, until the base is merged into it. The change of the file starts no run itself, so a green result from before it stays until then; see [Some events start no run](#known-limits). A change that touches no test is red unless it is exempt.

**The triggers.** All six types are needed. `opened` and `reopened` give the first result, and `synchronize` covers new commits. `labeled` and `unlabeled` cover an exemption mark that is set or taken away. `edited` covers a change request pointed at another base branch, and is also raised when only the title or the text is edited. A workflow that names no types gets only `opened`, `synchronize` and `reopened`. Without `edited` no new run starts when the base changes, and a green result for the old base stays on the same head.

**The result.** The job is the one check. It is green when every test is falsified or the change is exempt, and red for everything else. The job summary names each test with its verdict and reason, and the base they were judged against. Every rule here and under the exemption marks is checked when a run happens, not in between: an earlier result stays as it was until the next run. In a run, the check is also red, without a verdict, when:

- the program does not match its published checksum, or cannot be fetched;
- the current base or head of the change request cannot be read, or is not the one the run was started for. The base differs when it is another branch, or when the base branch cannot be shown to still hold the base commit the run was started for, as after a rewrite. New commits on the base branch are not a difference, also when the change has merged them in: the run judges against the current tip;
- the configuration where the change starts is not the one at the current tip of the base branch;
- the checkout does not hold the head itself with its full history and the current tip of the base branch, or the change starts from more than one commit of the base;
- the base branch is not protected, or GitHub does not say whether it is. A change request stacked on an unprotected branch is red in every run until it is pointed at a protected one.

**Exemption marks.** A mark is a label: `no behaviour change` or `tests only`. The inputs `no-behaviour-change-label` and `tests-only-label` name other ones, and an empty one turns that exemption off. The label counts only when GitHub's own record shows all of this:

- It is on the change request now, and a person applied it, not an app, a bot or a workflow token.
- That person has the `maintain` or `admin` role. A custom role does not count unless GitHub reports it as `admin`.
- They neither opened the change request nor authored any commit in it, and they never pushed to its branch. Pushes from before the branch was reset, or deleted and created again, count too, also when their commits are gone. Only a push that left nothing but commits of the base does not.
- No push to the head came at the same moment or later, and neither did a change or a rewrite of the base branch. The change still starts from the same commit.
- The label itself was last edited before it was applied, going by the time GitHub gives for its last update. If editing its name, colour or description moves that time, no mark made with it before counts from the next run on. The edit itself starts no run. What is not known about that time is under the known limits.

If any of this cannot be established, the tests are judged as if there were no label, and the summary says why. That happens when:

- a commit has an author who is not known to GitHub by their email address, or the change request has more than 250 commits;
- the pushes to a fork cannot be read;
- the record of the pushes has a gap, or its oldest push neither created the branch nor started from a commit of the base;
- the record of the base branch is empty, has a gap, or does not go back to before the label was applied;
- GitHub does not say when the label was last edited.

Some things the record does not show: a co-author named only in a commit message, a script that uses a maintainer's personal token, and who pushed a commit to another branch before it came to this one, or to this one under an earlier name.

### Known limits

- **A change can edit the workflow that judges it.** For the `pull_request` event GitHub runs the workflow file as the change has it, and that file decides whether the check runs, in which version and with which inputs. A change request could drop the checking step and keep the job's name, or name an unrelated label as the exemption mark, and show green. The check cannot prevent this, so whoever uses it must protect the workflow file: for example with a required code owner review of `.github/`, with approvals dismissed when new commits are pushed. Without the dismissal GitHub keeps an approval when commits are pushed after it, and the workflow file can change unreviewed. A required workflow that is enforced from outside the change protects the file too, but GitHub starts one only on `opened`, `synchronize` and `reopened`, whatever types it names. It does not judge again when the base or a mark changes, so an old green result can stay. `pull_request_target` is not the remedy. It runs in the context of the base repository's default branch, so the change cannot alter the workflow file, but judging the change there would run its code with that repository's privileges.
- **A renamed label may exempt a change.** Anyone with write access can [edit a label](https://docs.github.com/en/issues/using-labels-and-milestones-to-track-work/managing-labels#editing-a-label). They could give the name of an exemption mark to a label that a maintainer applied for another reason, and so exempt a change in the maintainer's name. When it runs, the check refuses a label that was edited after it was applied, going by the time GitHub gives for [the label's last update](https://docs.github.com/en/graphql/reference/issues). **Still open:** what GitHub's record of an old mark says after a rename, and whether a rename always moves that time. Until both are known, a person with write access may be able to exempt a change this way. If applying a label moves that time too, no label counts, and the check is red, not wrong.
- **All code of the change that runs can tamper with the check.** That is the tests, every file they load, and anything from the change that a setup step runs, such as an install script. It runs on the same machine and as the same user as the check, and it can read the job's token. Nothing here prevents that, so all of this code must be reviewed, not only the tests. The check also finds `sh`, `git`, `curl`, `jq` and its other tools through `PATH`, and `git` reads settings from `HOME` and `XDG_CONFIG_HOME`. So never put a directory of the checkout on `PATH`, or make one `HOME` or `XDG_CONFIG_HOME`, before the check, or the change can bring its own. The check only keeps some things from lying about: it does not hand the program the token or the files that steer the workflow, and no process of the check that is running by then was started with the token in its environment. The runner still holds the token. Give the job read permissions only and no secrets, and never set the input `token` to anything that may do more than the job's own read-only token.
- **Only the configuration file is compared with the base.** A command in it may call a script or a build file of the repository. Those come from the change, and are as old as the commit it starts from. See the known limits under [The tests a change touches](docs/contract.md#the-tests-a-change-touches).
- **Change requests with the same head commit share their results.** On GitHub a check result belongs to the head commit, not to one change request, and a result proves something only about the base it was judged against. GitHub's documentation says that a required check [must pass on the latest commit](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-required-status-checks) and that only the latest check suite of each workflow is evaluated. It names no exception for a run that another change request started. So a red result for one base may be replaced by a later green one that a second change request from the same head earned against another base. **Still open:** whether GitHub really accepts that. Until it is known, look for other change requests with the same head before relying on a green result.
  - The check is red on an unprotected base, so a throwaway branch cannot serve as the second base where the check runs. That does not help when the second base is protected too.
  - The second base can bring its own workflow file. GitHub [takes the file from the commit of the event](https://docs.github.com/en/actions/concepts/workflows-and-actions/workflows), and for `pull_request` that is [the merge of the change and its base](https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows#pull_request). If the change leaves the file alone, the merge has it as the second base does, possibly without the checking step. Protecting the file on the first base does not reach that.
- **"Protected" does not mean that nobody can push.** GitHub's API was seen to report a branch as protected for classic rules and for rulesets alike, without saying what they allow. A classic rule [by default only stops force pushes and deletion](https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches), and does not bind administrators. The action sees only whether the branch is protected. The full settings take [a permission for administration](https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps) that a workflow's token cannot be given. So whoever uses the check must set the rule up: changes only through a pull request with review, with no exceptions.
- **There is no mirror.** The program is fetched from `github.com` only. A runner that cannot reach it, as may be the case with GitHub Enterprise Server, cannot run the check: it is red, without a verdict. Fetching from a mirror is not supported.
- **The way to the releases is the runner's.** The action fixes the address, not the machine that asks for it. Whoever can set the job's environment, such as the workflow file or a step before the check, can put their own proxy and certificate authority in between, or their own `curl` on `PATH`, and so decide what is fetched and run. The calls to GitHub's API go the same way, so they can also get the token and answer in GitHub's place.
- **Merge queues are not supported.** The action judges one change request and is red on any event other than `pull_request`, `merge_group` included.
- **Some events start no run, whatever the triggers.** An earlier result, also a green one, then stays until a run reads the current state from the platform, even if a rule above would now make it red. After such an event, do not rely on a green result from before it: start a new run on each open change request it concerns, for example by setting any label. On GitHub these events are, for the rules above:
  - the base branch is rewritten, or takes in commits of the change, so that the change starts from another commit;
  - the configuration or the workflow file changes on the base branch;
  - the protection of the base branch is taken away or altered;
  - a label that serves as a mark is edited, which includes renaming it;
  - what GitHub says about a person changes, for example when whoever set a mark loses the role that made it count;
  - a workflow with its own token changes the base, or sets or takes away a mark;
  - anything that happens while the change request has a merge conflict.
  - **Still open:** whether deleting a label from the repository starts a run for the change requests that had it. Until it is known, treat it as an event that starts no run.
  - **Still open:** whether a run starts when GitHub changes the base by itself. It does so for open change requests when [their base branch is deleted after it was merged](https://docs.github.com/en/pull-requests/how-tos/commit-changes/managing-branches-within-your-repository). Until it is known, treat it as an event that starts no run. The next run does not count a mark set before it.
  - **Still open:** which new event carries the current base after the base branch was rewritten. GitHub's API was seen to report the new base on change requests after such a rewrite, which suggests that any of the types above does. If one does not, the check is red, not wrong. A new commit is then the safest event.
- **Repeating an old run is no way to judge a changed base.** On GitHub a re-run [uses the same commit and ref](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs) as the run it repeats. The check reads the current base, head and labels from the platform, and is red when the base or the head is not the one it was started for. It then takes a new event, not another re-run, to get a fresh result. A base branch that has only gained commits since is still the same base: the repeated run judges against its current tip.
- **A later run replaces an earlier one.** When one head has a green run and a later one that failed, for the same base, the later one counts, because [only the latest check suite of each workflow is evaluated](https://docs.github.com/en/pull-requests/how-tos/merge-and-close-pull-requests/troubleshooting-required-status-checks). **Still open:** whether repeating an older run makes its result the latest.

<!-- DEFERRED: AB#3 (STORY-3 review: R2, N3; STORY-4 review: M4; STORY-5 review: C1, C2, C3, M5, M6, M7, M8, M9, M10, N2, N3, N4) -->
<!-- DEFERRED: AB#3 (SR-9, SR-10, P1, P2) -->
<!-- DEFERRED: AB#20 (C1, M1, M2, M3, M4) -->
<!-- DEFERRED: AB#21 (C1, M1, M2, M3, M4, M5) -->

## Questions the contract answers

They are settled in [docs/contract.md](docs/contract.md), the cost in part: how long the check takes on a real repository is not known yet.

- **Failing for the wrong reason.** Removing the implementation may break the build. That is a failure, but not evidence. A caller who gives a `--build-command` gets "cannot falsify" in that case; without one, the tool cannot tell the two apart. See [Failing for the wrong reason](docs/contract.md#failing-for-the-wrong-reason).
- **Changes with no change in behaviour.** The tests of a refactor rightly pass without it. Such a change needs a declared exemption: a mark set by a person who may maintain the repository and who neither opened the change request nor pushed or authored any commit in it. A mark set by an app, a bot or a workflow token never counts, and a mark lapses when anyone pushes new commits, points the change request at another base branch, or rewrites the base branch so that the change starts from another commit. A lapse shows in the next run, and not every event starts one; see the [known limits](#known-limits). The tool takes the mark as a flag, on trust, and never reads the platform. Reading the mark there is the job of the action; see [On GitHub](#on-github). Which label counts as the mark is set in the workflow file, so the first known limit under [Where it runs](#where-it-runs) applies. See [Exemptions](docs/contract.md#exemptions).
- **What counts as implementation.** It is worked out from the change, not declared by the caller: every changed file that is not a test file. The patterns that say what a test file is are built in, or set in the configuration at the base commit, and never read from the change. See [What counts as implementation](docs/contract.md#what-counts-as-implementation).
- **Cost.** Each test command runs up to three times, so a check must be limited to the tests the change touches. The caller does that by choosing the test commands, or with `--changed-tests`, which gives a verdict only to the test files the change touches, with commands defined on the base. Such a command may run other tests too, and they then count towards the verdict; see the known limits under [The tests a change touches](docs/contract.md#the-tests-a-change-touches). The action uses `--changed-tests`.

## Not goals

- Writing or repairing tests.
- Running the full test suite.
- Measuring coverage.

## How it fits with the other tools

See the [component map](https://github.com/eulerline/design/blob/main/component-map.md).

## License

Apache License 2.0. See [LICENSE](LICENSE).
