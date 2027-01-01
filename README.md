# Eulerchecker

Checks that a test really depends on the change it claims to prove.

> **Status: early.** The tool does what [docs/contract.md](docs/contract.md) says, from a terminal. It has not been tried on a real repository yet, and it does not run as a CI check yet. The open issues are the plan.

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

Or let the protected base say how tests are run, and judge every test the change adds or alters:

```sh
./eulerchecker --base main --head HEAD --changed-tests
```

The commands come from `test_commands` in `.eulerline/eulerchecker.json`, read from the base. See [The tests a change touches](docs/contract.md#the-tests-a-change-touches).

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

As a check in your platform's CI, so that the tests are judged from outside whoever wrote them. That holds only if the change cannot also alter the workflow that runs the check, and a result holds only for the base it was judged against; see the first two known limits below. It can also be run from a terminal.

The CI check is issue #3 and not built yet. A check cannot start itself: the workflow that uses it decides when it runs. On GitHub that workflow will need these triggers:

```yaml
on:
  pull_request:
    types: [opened, reopened, synchronize, edited, labeled, unlabeled]
```

`synchronize` covers new commits, and `labeled` and `unlabeled` cover an exemption mark that is set or taken away. `edited` covers a change request pointed at another base branch. It is not among GitHub's default types. Without it no new run starts when the base changes, and a green result for the old base stays on the same head.

Known limits:

- **A change can edit the workflow that judges it.** For the `pull_request` event GitHub runs the workflow file as the change has it, and that file decides whether the check runs, in which version and with which inputs. A change request could drop the checking step and keep the job's name, or name an unrelated label as the exemption mark, and show green. The check cannot prevent this, so whoever uses it must protect the workflow file: for example with a required code owner review of `.github/`, with approvals dismissed when new commits are pushed. Without the dismissal GitHub keeps an approval when commits are pushed after it, and the workflow file can change unreviewed. A required workflow that is enforced from outside the change protects the file too, but GitHub starts one only on `opened`, `synchronize` and `reopened`, whatever types it names. It does not judge again when the base or a mark changes, so an old green result can stay. `pull_request_target` is not the remedy. It runs in the context of the base repository's default branch, so the change cannot alter the workflow file, but judging the change there would run its code with that repository's privileges.
- **Change requests with the same head commit share their results.** On GitHub a check result belongs to the head commit, not to one change request, and a required check goes by the latest run of a workflow. A red result for one base may therefore be replaced by a later green one that a second change request from the same head earned against another base. The check is to fail when the current base branch is not protected, so that a throwaway branch cannot serve as that base. That does not cover a second base that is protected too, or one that brings a workflow file without the check. How far GitHub lets such a result count is to be established in issue #3. Until then, look for other change requests with the same head before relying on a green result.
- **Some events start no run, whatever the triggers.** On GitHub these are a rewritten base branch, a base changed or a mark taken away by a workflow with its own token, and anything that happens while the change request has a merge conflict. An old result can then stay visible until a run reads the current state from the platform.
- **Repeating an old run is no way to judge a changed base.** On GitHub a re-run uses the same commit and ref as the run it repeats. The check is therefore to read the current base, head and labels from the platform, and to fail when the base or the head is not the one it was started for. It then takes a new event, not another re-run, to get a fresh result.

<!-- DEFERRED: AB#3 (STORY-3 review: R2, N3; STORY-4 review: M4) -->

## Questions the contract answers

The first three are settled in [docs/contract.md](docs/contract.md). The last is settled in part, and the rest of it is issue #3.

- **Failing for the wrong reason.** Removing the implementation may break the build. That is a failure, but not evidence. A caller who gives a `--build-command` gets "cannot falsify" in that case; without one, the tool cannot tell the two apart. See [Failing for the wrong reason](docs/contract.md#failing-for-the-wrong-reason).
- **Changes with no change in behaviour.** The tests of a refactor rightly pass without it. Such a change needs a declared exemption: a mark set by a person who may maintain the repository and who neither opened the change request nor pushed or authored any commit in it. A mark set by an app, a bot or a workflow token never counts, and a mark lapses when anyone pushes new commits, points the change request at another base branch, or rewrites the base branch so that the change starts from another commit. The tool takes the mark as a flag, on trust, and never reads the platform. Reading the mark there is the job of the CI check, which is issue #3 and not built yet. Which label counts as the mark is set in the workflow file, so the first known limit under [Where it runs](#where-it-runs) applies. See [Exemptions](docs/contract.md#exemptions).
- **What counts as implementation.** It is worked out from the change, not declared by the caller: every changed file that is not a test file. The patterns that say what a test file is are built in, or set on the protected base, and never read from the change. See [What counts as implementation](docs/contract.md#what-counts-as-implementation).
- **Cost.** Each test command runs up to three times, so a check must be limited to the tests the change touches. The caller does that by choosing the test commands, or with `--changed-tests`, which gives a verdict only to the test files the change touches, with commands defined on the base. Such a command may run other tests too, and they then count towards the verdict; see the known limits under [The tests a change touches](docs/contract.md#the-tests-a-change-touches). The CI check that is to use it is issue #3 and not built yet.

## Not goals

- Writing or repairing tests.
- Running the full test suite.
- Measuring coverage.

## How it fits with the other tools

See the [component map](https://github.com/eulerline/design/blob/main/component-map.md).

## License

Apache License 2.0. See [LICENSE](LICENSE).
