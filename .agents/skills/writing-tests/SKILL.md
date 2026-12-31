---
name: writing-tests
description: Guides the shape of Go test functions in this repository, unit and integration alike - what one TestXxx function covers, when t.Run appears, what a test checks, how a helper reports a failure, how a test is named, which integrationtest directory it sits in, when a test is in-package rather than external and how the local stack's schema changes for a test that needs it to. Use when writing, reworking, splitting, merging or reviewing a test in any _test.go file. ExampleXxx functions and a test's doc comment have skills of their own.
---

The following documents will be helpful:

| Document | For |
| -------- | --- |
| [`DEVELOPMENT.md`](../../../DEVELOPMENT.md#testing-conventions) | The Testing conventions section, the conventions a human contributor is told as well. |
| [`DEVELOPMENT.md`](../../../DEVELOPMENT.md#two-postures-asuser-and-asproject) | The two postures of an integration test, `asuser` and `asproject`, and the rule that the key a test holds chooses its directory. |
| [`DEVELOPMENT.md`](../../../DEVELOPMENT.md#integration-tests) | The Integration tests section, for the stack's one schema file, which is always edited in place for a test that needs a table, policy or function. |
| [`writing-examples`](../writing-examples/SKILL.md) | `ExampleXxx` functions, which `go test` runs but which are documentation rather than tests. |
| [`writing-commentary`](../writing-commentary/SKILL.md) | The doc comment every test carries, which records what the test pins and may name what the service does today. |

## One Behavior Per Test Function

A `TestXxx` function at the top level of a file proves one behavior and is named for it, so a reader of `go test -v` or of a failure learns the behavior from the name alone.

## `t.Run` Is For Tables

A subtest appears only inside a table-driven test, where every case runs the same code over different inputs and expectations.

Distinct checks with completely different implementation details, that happen to share a fixture or other resources, are never defined inside one function by using multiple calls to `t.Run`. What they share is setup rather than implementation, and a table is never written for a single case.

Test each `t.Run` by its body. A body that no sibling shares is a test function in disguise and takes a name of its own at the top level. Several bodies that are each one call and one assertion, differing only in their arguments, are a table in disguise and become one.

## A Name Says What The Test Proves

The name states the behavior, and it names the call under test where the file covers more than one. It never carries what the directory already says, so a test under an `asuser` package does not say "as a signed-in user".

## Check Each Step And Everything It Returns

A test that takes several steps checks the state each step leaves before taking the next, so a failure points at the step that caused it. It also reads every value a call returns, which means each accessor of a result whose answer the test can predict - for example, the nil result beside an error and the error's type, status and code (rather than the mere presence of the error).

## In A Helper function, Call `t.Helper()` First

As is conventional for Go tests, because it makes the failure point at the line that called the helper rather than at a line inside it, which keeps failures readable as helpers accumulate.

A helper that only does setup and [`t.Cleanup`](https://pkg.go.dev/testing#T.Cleanup) and never calls `t.Error` or `t.Fatal` has no failure line to relocate and may leave it out.

## Choose The Posture Directory Before Writing Integration Tests

An integration test's directory under its `integrationtest` module is chosen before the test is written, by the key the test holds, as the Two postures section says, and the key that plants a fixture counts. A test that reads as a user a file the project put there holds both keys and lives under `asproject`, even though its subject is what the user sees.

## Tests Are External By Default

They must not leak into the published SDK surface:

- `*_test.go` files are `package x_test`
- In-package tests live only in `*_internal_test.go` files, for behavior a boundary genuinely hides
- Shared fixtures go in an internal test-support package, never into widened production API
