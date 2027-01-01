# Eulerchecker

Checks that a test really depends on the change it claims to prove.

> **Status: early.** The core runs from a terminal: it swaps the implementation, runs the tests, judges and restores. Configuration, exemptions, `--build-command` and recovery after a killed run are not built yet. [docs/contract.md](docs/contract.md) says what the finished tool promises; the open issues are the plan.

## The problem

A new test that passes proves little on its own. It may pass because the change works, or because it never exercised the change at all. Tests written quickly, by people or by coding agents, are often the second kind, and a green run does not show the difference.

## What it does

For a change and a test command, Eulerchecker:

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

Run it in a clean checkout of the head. The answer is the exit code (0 falsified, 3 not falsified, 65 cannot falsify) and one JSON document on standard output.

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

As a check in your platform's CI, so that the tests are judged from outside whoever wrote them. It can also be run from a terminal.

## Questions the contract must answer

These are open. See the issues.

- **Failing for the wrong reason.** In a compiled language, removing the implementation may break the build. That is a failure, but not evidence.
- **Changes with no change in behaviour.** The tests of a refactor rightly pass without it. That needs a declared exemption, not a red check.
- **What counts as implementation.** Worked out from the change, or declared by the caller.
- **Cost.** The check runs tests a second time, so it must be limited to the tests the change touches.

## Not goals

- Writing or repairing tests.
- Running the full test suite.
- Measuring coverage.

## How it fits with the other tools

See the [component map](https://github.com/eulerline/design/blob/main/component-map.md).

## License

Apache License 2.0. See [LICENSE](LICENSE).
