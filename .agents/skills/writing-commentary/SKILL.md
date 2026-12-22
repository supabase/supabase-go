---
name: writing-commentary
description: Guides the content and style of all comments - Go doc comments on exported or internal identifiers, package overviews in doc.go, inline comments and comments in scripts, workflows, SQL and configuration files. Use when writing, editing or reviewing any comment on any surface, including comments authored in passing while implementing something else. Covers audience focus (API consumer versus codebase maintainer), contract-first phrasing, which service behaviors a comment may name, how a Go comment wraps and where rationale, history and cross-component notes belong instead.
---

The following documents will be helpful:

| Document | For |
| -------- | --- |
| [`DEVELOPMENT.md`](../../../DEVELOPMENT.md) | The Commentary section defining the normative rules for what any comment may say and how it is laid out. For example: contract not rationale, self-contained at its boundary, no language tutoring, no roadmap narration, each fact stated once at the site that owns it, paragraphs and lists for scanning. |
| [`decisions.md`](../../../decisions.md) | The destination for the "why" that comments must not carry: rationale, alternatives considered and history live there as What+Why records. |
| [`standard.md`](../../../standard.md) | The requirement that every exported identifier carries a Go-idiomatic doc comment with runnable examples where apt - the coverage rule that the Commentary section's content rules complement. Frozen: consult it, never edit it (see `DEVELOPMENT.md`). |

When removing why-content from an existing comment, check whether [`decisions.md`](../../../decisions.md) already records it and move it there in the same change if not.

## Convention Goes Unsaid

A comment states only what its reader could not assume. Behavior every well-behaved Go API would reasonably be expected to promise should not be described, aligning with the principle of "convention over configuration" where that convention does not need to be explicitly documented by our SDK. For example, returning ctx's error once ctx ends is a common case within a function implementation that does not need documenting by us as it would be reasonable for a user to expect us to do that by Go conventions.

Test each sentence by its opposite. If no well-behaved Go API would do the opposite, the sentence states convention, so delete it. Where an API departs from convention, the comment says so.

## A Service's Choice Does Not Belong In Our Public API Docs

A comment contributing to our public API documentation for this SDK states only what this SDK does and what a caller must do.

It names a service behavior only where that behavior is settled beyond one version of the service, such as an error code the service's own documentation lists. Most often a settled behavior is also one the SDK has to act on itself.

SDKs are [thin clients](https://github.com/supabase/sdk/blob/main/docs/principles.md#clients-are-thin-layers) over services whose implementation they do not control, so a service choice that could change without this SDK knowing does not belong in this SDK's public API commentary. Such choices include:

- a refusal based on the caller's role
- the value the service defaults to when the SDK user provides nothing
- an input that the service does not accept
- a likely bug in the service
- a design choice of the service's that looks arguable

Test each sentence by asking whether the service could change it without telling this SDK. If it could, and the change would make the sentence wrong, delete it.

A public API doc comment promises, so it carries only what is settled. A test records, so it may pin what the service does today, with a comment saying so, and a change in the service then shows up as a failing assertion to read rather than as a stale promise a caller relied on.

## Wrapping Go Comments

`scripts/lint.sh` fails a Go comment line wider than 100 columns, indentation included, where a tab counts as four columns. The two numbers are the `limit` and `tabWidth` constants of the [`commentwidth`](../../../tools/go/sdkchecker/commentwidth/commentwidth.go) analyzer.

When a comment's text wraps, fill each line with as many whole words as fit within that width and break at the last space that keeps it there. Punctuation is no reason to break sooner, whether a comma or the end of a sentence.

A spaced dash never starts a line, where it would read as a list item. Where one would, the word before it moves to the next line with it.

A bracketed span, whether a doc link such as `[Client.GetUser]` or a link such as `[signing keys]`, never breaks across lines. Where it would, the whole span moves to the next line and the line before it ends short.

## Supabase Writing Skill

Defines the writing style to use, sometimes referred to as the "Supabase voice".

Available as a shared, internal skill (at the time of writing this, it is not open source or otherwise public).
Defines style guide rules, bans AI writing patterns, and sets the documentation tone.

If this is available to you then you must use it.

### Arbitrary Limits

The writing skill might define a maximum quantity of some concept in the writing, for example:

- the number of links allowed on a 'page'
- the number of bullets allowed in a list
- the number of characters allowed in a 'post'

These limits are usually arbitrary and subjective, applying to other content types rather than API commentary. Also, often the concept of a 'page' is difficult or impossible to define in this commentary writing context. For this reason, when you come across such limits, ignore them.
