# Contract

> **Status:** built. The tool does what this page says, from a terminal.
> Running it as a CI check is issue #3.

What a caller can rely on, from this page alone. It follows the shared
[conventions](https://github.com/eulerline/design/blob/main/conventions.md)
for kinds of answer, exit codes, output, flags and configuration.

## The question

For one change and one or more tests: does each test fail when the
implementation is put back to how it was before the change?

The caller either gives the test commands, or asks for the tests the change
touches. In the second case the commands come from the base. See
[The tests a change touches](#the-tests-a-change-touches).

The change is the difference between two commits, a base and a head. The tool
works in a checkout of the head. It puts the implementation files of the change
back to their base state, leaves the tests as they are at head, runs each test
command, and judges the result. Then it puts everything back.

Nothing is edited by pattern. The only alteration made is "the implementation
of this change was never written".

## Command line

```
eulerchecker --base <commit> --head <commit> --test-command <command>
             [--test-command <command>]... [--build-command <command>]
             [--exempt <reason>] [--worktree <dir>] [--metadata <json>]
eulerchecker --base <commit> --head <commit> --changed-tests
             [--build-command <command>]
             [--exempt <reason>] [--worktree <dir>] [--metadata <json>]
eulerchecker --help
eulerchecker --version
```

| Flag | Required | Meaning |
|---|---|---|
| `--base` | yes | The commit the change starts from. It must resolve, and must be an ancestor of the head |
| `--head` | yes | The commit that holds the change. The worktree must have exactly this commit checked out |
| `--test-command` | one or more, or `--changed-tests` | A test to judge. Each one gets its own verdict |
| `--changed-tests` | this, or `--test-command` | Judge every test file the change adds or alters, with the commands the base defines. Takes no value. See [The tests a change touches](#the-tests-a-change-touches) |
| `--build-command` | no | A command that fails when the code cannot be built or loaded, without running tests. See [Failing for the wrong reason](#failing-for-the-wrong-reason) |
| `--exempt` | no | Declares that the question does not apply to this change. See [Exemptions](#exemptions) |
| `--worktree` | no | The checkout to work in. Defaults to the current directory. It must be the top of a git worktree |
| `--metadata` | no | A JSON object. Returned unchanged in the output and never looked into |

A commit may be given in any form git resolves. The output always names it by
its full hash.

`--changed-tests` and `--test-command` together are a usage error, and so is
neither of them.

Commands are run by `sh -c`, with the worktree as the working directory and the
caller's environment, in the order given. The tool never asks a question on the
terminal.

`--help` and `--version` are accepted only on their own. Beside any other flag
they are a usage error, so that exit code 0 can never be read as a verdict.

**The implementation files are not declared by the caller.** There is
no flag for it. The next section says why.

## What counts as implementation

**It is worked out from the change.** The implementation is every
file that differs between base and head and is not a test file. A caller who
could name the files could also leave one out, and in CI nobody is present to
name them.

A test file is a file whose path matches a test pattern. Patterns use the
syntax of `.gitignore` and are matched against the path from the root of the
repository. The defaults:

```
*_test.*
test_*.*
*.test.*
*_spec.*
*.spec.*
conftest.py
test/
tests/
testdata/
__tests__/
spec/
```

Each implementation file is swapped in one of three ways:

| In the change, the file is | For the run, it is | Named in the output as |
|---|---|---|
| modified | given its base content and permission bits | `reverted` |
| new | removed | `removed` |
| deleted | brought back as it was at base | `recreated` |

A renamed file is a deleted file and a new file. Files that are the same at
base and head are never touched.

Base content is written the way git would check it out, so that a file that
passes through a filter arrives in the form the tests expect.

The patterns decide the verdict, and a wrong pattern can mislead in either
direction. A new test file taken for implementation is removed; its runner
then fails because the file is gone, and that is not evidence. A support file
taken for a test file stays in place and may no longer fit the swapped code.
The trial in issue #4 has to show whether the defaults hold.

### Configuration

`.eulerline/eulerchecker.json`, read from the **base** commit and never from
the head or the working tree. A change cannot reconfigure the tool that judges
it. The caller is responsible for the base being on the protected branch.

The caller is also responsible for the change not being able to alter the
caller. A workflow file taken from the change can leave the tool out or pass
it other flags, and the tool cannot notice. See the known limits under
[Where it runs](../README.md#where-it-runs).

| Setting | Type | Default | Meaning |
|---|---|---|---|
| `test_patterns` | array of strings | the list above | Replaces the default list |
| `exempt_patterns` | array of strings | empty | A change whose files all match is exempt. See [Exemptions](#exemptions) |
| `test_commands` | array of objects | empty | How test files are run when the caller asks for the tests the change touches. See the next section |

A missing file means the defaults. A setting the tool does not recognise, a
value it does not accept, or a file that is not valid JSON, is a usage error.

## The tests a change touches

With `--changed-tests` the caller names no command. The tool takes every test
file the change adds or alters and looks up in `test_commands`, as the base has
it, how that file is run.

```json
{
  "test_commands": [
    { "patterns": ["*_test.go"], "command": "go test \"$1\"", "argument": "directory" },
    { "patterns": ["*_test.sh"], "command": "sh \"$1\"" }
  ]
}
```

| Key | Required | Meaning |
|---|---|---|
| `patterns` | yes, at least one | Which test files the command is for, in the syntax of `test_patterns` |
| `command` | yes | The command, run by `sh -c` |
| `argument` | no | What the command gets as its one argument, `$1`: `file` (the default) is the path of the test file, `directory` is the directory it is in, `none` is no argument |

The list is tried in order and **the first definition that matches is used**. A
definition does not make a file a test: only files that match `test_patterns`
are looked up.

**A file name cannot add to the command.** The command is run exactly as the
base has it. The path is never written into it. It is handed to the shell
beside the command, as the single argument `$1`, so nothing in a name is run,
whatever characters it holds. The path is given from the root of the worktree
and starts with `./`, so that a name that begins with a dash is not taken for an
option. The root directory itself is `.`. Whoever writes a definition must put
`"$1"` inside double quotes. Without them the shell splits the path and expands
wildcards in it, and a command that passes its argument to `eval` or to another
shell as code undoes the protection. The tool does not check for either.

**Which files count.** A new and a modified test file both count, and a renamed
one counts under its new path. A test file the change deletes cannot be run and
does not count, so a change that only deletes tests touches no test.

**Each test file gets one verdict.** Files whose command and argument are both
equal share one run, and so have the same verdict. Two Go test files in one
directory are an example, with the definition above.

Two things end as `cannot_falsify`, never as a pass:

- The change touches no test: `no_test_in_change`.
- The change touches a test that no definition matches: `no_command_for_test`.
  The other tests are still judged, the result as a whole is `cannot_falsify`,
  and the `reason` of the document names every such test, in quotes. When the
  run stopped for another cause, for example `worktree_dirty`, `build_failed`
  or `restore_failed`, `reason` gives that cause first and then, after a
  semicolon in the same sentence, names the tests without a command in the same
  way.

An exemption comes before both. See [Exemptions](#exemptions).

**Known limits.**

- The command comes from the base, but what it calls may not. With the change
  in place, a script or a runner's settings file in the repository is used as
  the change has it. With the implementation swapped, such a file is back to its
  base state if the change altered it, and gone if the change added it, unless
  it matches `test_patterns`. A file that matches them counts as a test and
  stays as the change has it in every run. The tool does not check what a
  command calls. Whoever writes the definitions should call only what the
  change cannot alter, or protect those files in another way.
- A verdict says how the command ended, not which tests it ran. So it can come
  from other tests than those in the file it is listed for, and a file can be
  `falsified` although its own tests prove nothing or were never run:
  - Files that share one run share its verdict. One test that depends on the
    change makes the run fail without it, and every file of that run is then
    `falsified`. With `argument` set to `none`, that includes a file the
    command does not run at all.
  - A runner may read special characters in a path as a pattern, although the
    shell does not. `go test` takes `...` as a wildcard, so with the definition
    above a test file in a directory named `pkg/...` makes it test `pkg` and
    the packages below it, and not that file. Some other runners read a path as
    a regular expression.
- Every file that matches `test_patterns` counts as a test, including support
  files such as those under `testdata/`. They need a definition too, for example
  one that runs the tests that use them.

## Verdicts

Each test gets exactly one verdict. A test is a `--test-command`, or with
`--changed-tests` a test file the change touches.

| Verdict | Kind | Precisely |
|---|---|---|
| `falsified` | positive | The command exited 0 at head, exited with a status from 1 to 125 with the implementation swapped, and exited 0 at head again after the restore |
| `not_falsified` | negative | The command exited 0 at head, and exited 0 with the implementation swapped |
| `cannot_falsify` | indeterminate | The question applies, and the run could not produce either answer above |
| `exempt` | positive | The question does not apply to this change. Nothing was swapped and nothing was run |

`cannot_falsify` is never a pass. Every such verdict carries a reason code from
this closed list:

| Reason code | What happened |
|---|---|
| `not_a_worktree` | The directory is not the top of a git worktree |
| `base_unresolved` | The base does not resolve to a commit |
| `base_not_ancestor` | The base is not an ancestor of the head, so the difference is not one change |
| `head_mismatch` | The head does not resolve, or the worktree has another commit checked out |
| `worktree_dirty` | A tracked file differs from the head before the run |
| `unsupported_path` | An implementation path is a symbolic link at base, at head or on disk, lies under a linked directory that leads outside the worktree, or is a submodule |
| `path_occupied` | A file the run would bring back already has something untracked at its path |
| `no_implementation_in_change` | The change has no implementation files, so there is nothing to put back |
| `no_test_in_change` | `--changed-tests` was given, and the change neither adds nor alters a test file |
| `no_command_for_test` | `--changed-tests` was given, and the base defines no command for this test file |
| `fails_at_head` | The command exited with a status from 1 to 125 with the change in place |
| `build_failed` | The build command exited with a status from 1 to 125 with the implementation swapped |
| `command_not_runnable` | A test or build command exited 126 or 127: its runner is missing or may not be executed |
| `killed_by_signal` | A test or build command was ended by a signal, or exited with a status of 128 or more |
| `not_repeatable` | The command failed without the change, then did not pass again at head. Its failure cannot be put down to the change |
| `snapshot_failed` | A file could not be saved before the swap. Nothing was swapped |
| `restore_failed` | A file could not be put back. Standard error names it |

`falsified` and `not_falsified` each have one reason code:
`failed_without_change` and `passed_without_change`. The reason codes of
`exempt` are listed under [Exemptions](#exemptions).

**A test is run at head before the swap, and again after the restore
if it failed in between.** A test that already fails with the change in place,
or that cannot be run twice, would fail without the change and be called
`falsified` while proving nothing. This costs up to two more runs of each test
command. It is not left to the caller, because the verdict is wrong without
it.

### Failing for the wrong reason

A test can fail without the change for reasons that say nothing about the
behaviour.

**A missing tool or a crash.** Exit statuses 126 and 127 mean the shell could
not run the command. A signal means the process did not finish. Neither is a
test failing, so both are `cannot_falsify`.

**Code that no longer builds or loads.** The exit status of a test command
cannot tell "the code did not compile" or "the import failed" from "the
assertion failed". So the caller may give a `--build-command` that fails in
exactly those cases, test code included, without running tests: for example
`go vet ./...`, or a runner's collect-only mode. It is run once after the swap.
If it fails, every test is `cannot_falsify`, and no test is run.

It is a flag and not a setting: it is one command for the whole run, and the
caller chooses it. It may be given with `--changed-tests` too.

**Known limits.** A caller must weigh these; the tool cannot remove them.

- Without `--build-command`, a test that fails only because code it refers to
  is gone is reported as `falsified`. This holds in every language, not only
  compiled ones.
- With it, a new test that calls a function the change adds is
  `cannot_falsify`, every time, and that is the most common shape of an honest
  change. Stubbing the function is ruled out, because nothing is edited by
  pattern.
- The tool sees exit statuses only. A wrapper that turns a crash, a timeout or
  a missing tool into a status from 1 to 125 hides it, and the result is
  `falsified`.

How often the second case happens, and whether the tool is still useful as a
required check when it does, is what the trial in issue #4 has to measure.

### Several tests

The implementation is swapped once. The commands run one after another in that
state, in the order given, or with `--changed-tests` in the order git lists the
files.

The document as a whole has one kind, the worst of its verdicts, and the exit
code follows it:

1. `cannot_falsify`, exit 65, if any test is `cannot_falsify`.
2. Otherwise `not_falsified`, exit 3, if any test is `not_falsified`.
3. Otherwise `falsified`, exit 0.

When the run stops before any test can be judged, for example on
`base_unresolved`, every test is listed with that verdict and reason. Two cases
differ with `--changed-tests`:

- A test without a command keeps `no_command_for_test`, unless the reason is
  `restore_failed`. In both cases the `reason` of the document gives the cause
  the run stopped for, and then, in the same sentence, names every test without
  a command.
- When there is no test to list, because the change touches none or the run
  stopped before working them out, `tests` is empty and the reason code is in
  `data.reason_code`. The result is then `cannot_falsify` or `exempt`, never
  `falsified`.

## Exemptions

A change the question does not apply to is `exempt`: kind positive, exit
code 0, and never reported as `falsified`. Nothing is swapped and no command
is run. Every test is listed with the verdict `exempt`. With `--changed-tests`
that holds for a test without a command too, and a change that touches no test
has an empty list.

The ordinary checks on the inputs still apply first: a base that does not
resolve is `cannot_falsify` even when an exemption is declared.

| Reason code | Declared by | Meaning |
|---|---|---|
| `only_exempt_paths` | `exempt_patterns`, read from the base | Every file in the change matches an exempt pattern, such as documentation |
| `no_behaviour_change` | `--exempt no-behaviour-change` | The change is declared to alter no behaviour: a refactor or a rename |
| `tests_only` | `--exempt tests-only` | The change is declared to add or alter tests for behaviour that already exists |

**Who may declare one.** The patterns come from the protected base branch.
The flag stands for a mark on the change request. The mark counts only when it
was set by a person who may maintain the repository and is not an author of
the change: someone who neither opened the change request nor pushed or
authored any commit in it. A mark set by an app, a bot or a workflow token
never counts, because the author may be able to cause it.

Such a mark counts only for the base and head it was set on. It lapses as soon
as new commits are pushed to the change, whoever pushes them, and has to be set
again. It lapses in the same way when the change request is pointed at another
base branch, or when its base branch is rewritten so that the change starts
from another commit. Either can bring work into the change without a push to
it. A mark that outlived any of these would exempt work that nobody had looked
at.

Who set the mark, and whether it is newer than the last push and the last
change of the base branch, come from the platform's own record. The dates in a
commit are not such a record: whoever makes the commit sets them. A mark that
cannot be shown to meet these rules does not count.

The command cannot see the platform, so it takes the flag on trust and checks
none of this. The caller must pass it only for a mark that is valid for the
base and head being judged, and must never take it from a file or a message in
the change. For a change request, that base and head must be the current ones,
read from the platform when the check runs: the event that started a run may
be old. Reading the mark is the CI check's job (issue #3). A person at a
terminal who passes the flag is declaring it themselves.

`--exempt` with any other value is a usage error.

**A change with no implementation files is not exempt on its own.**
It is `cannot_falsify` with `no_implementation_in_change` unless it is declared
`tests-only`. Otherwise a pattern that wrongly takes the implementation for
tests would turn every change into a pass.

## Exit codes

| Code | Meaning here |
|---|---|
| 0 | Every test is `falsified`, or the change is `exempt`. Also `--help` and `--version` |
| 3 | At least one test is `not_falsified`, and none is `cannot_falsify` |
| 64 | Usage error: a flag is missing, unknown, malformed or given beside one it excludes, or the configuration is wrong |
| 65 | At least one test is `cannot_falsify` |
| 75 | Another run holds this worktree. Nothing was touched. Try again later |
| Any other | An internal error, or the tool itself was interrupted. Treat it as `cannot_falsify` |

No other code is used for a result.

## Output

A run that ends with exit code 0, 3 or 65 prints one JSON document on standard
output and nothing else, described by
[verdict.v1.schema.json](verdict.v1.schema.json).
Everything for people goes to standard error, including the last lines a
failing command printed.

```json
{
  "schema": "eulerline/eulerchecker/verdict/v1",
  "tool": "eulerchecker",
  "version": "0.1.0",
  "kind": "positive",
  "result": "falsified",
  "reason": "The test fails without the change.",
  "data": {
    "base": "2f6a1c0d9b7e4a53c8d1e0f6b3a49c7d5e8f0a12",
    "head": "9c1185a5c5e9fc54612808977ee8f548b2258d31",
    "implementation": [
      { "path": "greet.sh", "swap": "reverted" }
    ],
    "build": null,
    "tests": [
      {
        "command": "sh greet_test.sh",
        "verdict": "falsified",
        "reason_code": "failed_without_change",
        "exit_at_head": 0,
        "exit_without_change": 1,
        "exit_at_head_again": 0
      }
    ]
  },
  "metadata": {}
}
```

| Field in `data` | Holds |
|---|---|
| `base`, `head` | Full commit hashes, or null when one did not resolve |
| `implementation` | The files swapped, or that would have been, each with how. Empty if the run stopped before working them out, or the change is exempt |
| `build` | Null, or the build command and its exit status |
| `reason_code` | Only there when `tests` is empty: the reason code of the result |
| `tests` | One entry per test command, in the order given. With `--changed-tests`, one entry per test file the change touches, in the order git lists them |
| `tests[].path` | Only there with `--changed-tests`: the path of the test file from the root of the repository |
| `tests[].command` | The command. With `--changed-tests` it is the one the base defines, unaltered, or null when the base defines none |
| `tests[].argument` | Only there with `--changed-tests`, when the base defines a command for the test file and its `argument` is not `none`: the value of `$1`. Listed even when the command was not run, for example for an exempt change |
| `tests[].exit_at_head` | The exit status with the change in place, before the swap |
| `tests[].exit_without_change` | The exit status with the implementation swapped |
| `tests[].exit_at_head_again` | The exit status at head after the restore. Only run for a test that failed without the change |

An exit status is null when the command was not run or was ended by a signal.

The document holds no names, no email addresses and no times. Adding a field
does not change the schema version. Removing one, or changing what one means,
does. An empty `tests` and a null `command` occur only with `--changed-tests`,
so a caller that does not pass it sees the document it always did.

### When there is no answer

The document is promised for exit codes 0, 3 and 65 only.

| Run | Standard output | Exit code |
|---|---|---|
| Usage error | Empty | 64 |
| Another run holds the worktree | Empty | 75 |
| Internal error, or the tool was interrupted | Undefined: it may be empty or cut short | Any other |
| `--help` | The help text | 0 |
| `--version` | The version, on one line | 0 |

What went wrong goes to standard error. A caller reads standard output only
after exit code 0, 3 or 65, and ignores it after any other.

The tool never exits 0 or 3 unless the whole document was written. A caller
that finds no readable document after 0, 3 or 65 treats the run as
`cannot_falsify`.

## Safety

- **Every file the tool changes is put back**, with its exact content and its
  permission bits, on every exit path: a verdict, an error, or a signal the
  tool can catch. A caught signal ends the run with an internal-error exit
  code after the restore.
- **Tracked files a command changed are put back too.** The run starts from a
  clean checkout of the head, so afterwards every tracked file is made equal to
  the head again. If that cannot be done, the result is `cannot_falsify` with
  `restore_failed`, whatever the tests said.
- **The saved copies are on disk before the first swap**, inside the worktree's
  git directory. If the tool is killed outright, the next run in that worktree
  finds them and puts back each file that is still as the killed run left it.
  A file that has changed since is left alone, and that run is
  `cannot_falsify` with `restore_failed`.
- **A path is never written through a link, and nothing untracked is
  overwritten.** See `unsupported_path` and `path_occupied`.
- **Only one run works in a worktree at a time.** A second one exits 75. The
  turn is held by the running process and ends with it, so a killed run never
  leaves a worktree locked.

**Modification times are not kept.** A restored file gets the time
of the restore. Build tools that compare times would otherwise keep what they
built from the swapped files and treat it as current.

**Files the test commands create are left alone.** Untracked and ignored
files that a test or build command writes, such as caches and reports, belong
to the caller and stay where they are. The tool never removes a file it did
not create.

## Examples

A repository with two commits. At the base, `greet.sh` holds
`greet() { echo hi; }`. The head changes it to `greet() { echo hello; }` and
adds two tests. Both match the default pattern `*_test.*`, so `greet.sh` is
the only implementation file.

```sh
# greet_test.sh: depends on the change
. ./greet.sh; [ "$(greet)" = "hello" ]

# shape_test.sh: does not
. ./greet.sh; [ -n "$(greet)" ]
```

**Falsified.** The output is the document shown under [Output](#output). Exit
code 0.

```sh
eulerchecker --base "$BASE" --head "$HEAD" --test-command 'sh greet_test.sh'
```

**Not falsified.** `shape_test.sh` passes with either version. Exit code 3.

```sh
eulerchecker --base "$BASE" --head "$HEAD" --test-command 'sh shape_test.sh'
```

```json
{
  "schema": "eulerline/eulerchecker/verdict/v1",
  "tool": "eulerchecker",
  "version": "0.1.0",
  "kind": "negative",
  "result": "not_falsified",
  "reason": "The test passes without the change, so it does not depend on it.",
  "data": {
    "base": "2f6a1c0d9b7e4a53c8d1e0f6b3a49c7d5e8f0a12",
    "head": "9c1185a5c5e9fc54612808977ee8f548b2258d31",
    "implementation": [
      { "path": "greet.sh", "swap": "reverted" }
    ],
    "build": null,
    "tests": [
      {
        "command": "sh shape_test.sh",
        "verdict": "not_falsified",
        "reason_code": "passed_without_change",
        "exit_at_head": 0,
        "exit_without_change": 0,
        "exit_at_head_again": null
      }
    ]
  },
  "metadata": {}
}
```

**Cannot falsify.** The runner does not exist, so the command exits 127 at
head and nothing is swapped. Exit code 65.

```sh
eulerchecker --base "$BASE" --head "$HEAD" --test-command 'no-such-runner greet_test.sh'
```

```json
{
  "schema": "eulerline/eulerchecker/verdict/v1",
  "tool": "eulerchecker",
  "version": "0.1.0",
  "kind": "indeterminate",
  "result": "cannot_falsify",
  "reason": "The test command could not be run: its runner is missing.",
  "data": {
    "base": "2f6a1c0d9b7e4a53c8d1e0f6b3a49c7d5e8f0a12",
    "head": "9c1185a5c5e9fc54612808977ee8f548b2258d31",
    "implementation": [
      { "path": "greet.sh", "swap": "reverted" }
    ],
    "build": null,
    "tests": [
      {
        "command": "no-such-runner greet_test.sh",
        "verdict": "cannot_falsify",
        "reason_code": "command_not_runnable",
        "exit_at_head": 127,
        "exit_without_change": null,
        "exit_at_head_again": null
      }
    ]
  },
  "metadata": {}
}
```

**Exempt.** A maintainer who is not an author of the change has marked it as a
refactor, and the caller passes that on. Nothing is run. Exit code 0.

```sh
eulerchecker --base "$BASE" --head "$HEAD" --exempt no-behaviour-change \
  --test-command 'sh shape_test.sh'
```

```json
{
  "schema": "eulerline/eulerchecker/verdict/v1",
  "tool": "eulerchecker",
  "version": "0.1.0",
  "kind": "positive",
  "result": "exempt",
  "reason": "The change is declared to alter no behaviour, so the question does not apply.",
  "data": {
    "base": "2f6a1c0d9b7e4a53c8d1e0f6b3a49c7d5e8f0a12",
    "head": "9c1185a5c5e9fc54612808977ee8f548b2258d31",
    "implementation": [],
    "build": null,
    "tests": [
      {
        "command": "sh shape_test.sh",
        "verdict": "exempt",
        "reason_code": "no_behaviour_change",
        "exit_at_head": null,
        "exit_without_change": null,
        "exit_at_head_again": null
      }
    ]
  },
  "metadata": {}
}
```

**Several tests.** Both tests in one run give one verdict each: `falsified`
and `not_falsified`. The document as a whole is `not_falsified`, exit code 3.

```sh
eulerchecker --base "$BASE" --head "$HEAD" \
  --test-command 'sh greet_test.sh' --test-command 'sh shape_test.sh'
```

**The tests of the change.** The base defines how shell tests are run:

```json
{ "test_commands": [{ "patterns": ["*_test.sh"], "command": "sh \"$1\"" }] }
```

The caller names no command. `greet_test.sh` is `falsified` and `shape_test.sh`
is `not_falsified`, so the exit code is 3.

```sh
eulerchecker --base "$BASE" --head "$HEAD" --changed-tests
```

```json
{
  "schema": "eulerline/eulerchecker/verdict/v1",
  "tool": "eulerchecker",
  "version": "0.1.0",
  "kind": "negative",
  "result": "not_falsified",
  "reason": "1 of 2 tests ended as not_falsified; the first of them: the test passes without the change, so it does not depend on it.",
  "data": {
    "base": "2f6a1c0d9b7e4a53c8d1e0f6b3a49c7d5e8f0a12",
    "head": "9c1185a5c5e9fc54612808977ee8f548b2258d31",
    "implementation": [
      { "path": "greet.sh", "swap": "reverted" }
    ],
    "build": null,
    "tests": [
      {
        "path": "greet_test.sh",
        "command": "sh \"$1\"",
        "argument": "./greet_test.sh",
        "verdict": "falsified",
        "reason_code": "failed_without_change",
        "exit_at_head": 0,
        "exit_without_change": 1,
        "exit_at_head_again": 0
      },
      {
        "path": "shape_test.sh",
        "command": "sh \"$1\"",
        "argument": "./shape_test.sh",
        "verdict": "not_falsified",
        "reason_code": "passed_without_change",
        "exit_at_head": 0,
        "exit_without_change": 0,
        "exit_at_head_again": null
      }
    ]
  },
  "metadata": {}
}
```

**A change that touches no test.** Had the change altered only `greet.sh`, the
same call would exit 65 with this in `data`, beside the other fields:

```json
{ "reason_code": "no_test_in_change", "tests": [] }
```
