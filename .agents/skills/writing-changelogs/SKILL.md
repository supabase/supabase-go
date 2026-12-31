---
name: writing-changelogs
description: Guides the writing and editing of changelog entries in the per-module CHANGELOG.md files. Use when a user-facing change needs an entry, when drafting or reshaping an Unreleased section, or when reviewing entries at release time. Covers the type headings, the entry shape and the succinctness bar - what an entry says and what it leaves to the docs.
---

The following document will be helpful:

| Document | For |
| -------- | --- |
| [`DEVELOPMENT.md`](../../../DEVELOPMENT.md#changelogs) | The repository's changelog conventions: the deviations from Keep a Changelog, the unreleased-heading rules, the humans-and-machines philosophy and the entry shape. |

Each published module owns a `CHANGELOG.md` beside its code, and a user-facing change adds its entry alongside the change it describes.

The entry speaks to a consumer deciding whether and how to upgrade. One lead line names the surface, terse bullets name its key entry points, and everything discoverable from the entry points themselves - signatures, parameter and result types, options, field lists, wire behavior, doc-comment content - stays out. When more depth genuinely helps, link the canonical source rather than restating it.

A lone item rarely needs a bullet, since the lead line can carry it, whether a single new identifier or a single change in behavior. Mark behavior that changed with "now", as in "now fails with `ErrNotYetValidJWT`", so a human reader sees at a glance what differs after upgrading. An entry that aligns our implementation with a spec names the capability as well as linking the spec, by its fully qualified id from `sdk-compliance.yaml` written as code, such as `auth.session.get_claims`.

A module that has never been released has a single entry, the one its first release will carry. Write it in the shape of the `v0.1.0-alpha.1` entries in `auth/CHANGELOG.md`, `core/CHANGELOG.md` and `postgrest/CHANGELOG.md`, which are prose with no type headings or bullets. Each change that reaches the module extends that entry, so it has to read as one description of the whole module when the release is cut. Read it as it stands before adding to it, because its lines set the shape, phrasing and length of any line added. Fold the change into those lines where it fits, such as one more method in a list or one more phrase in a sentence, and where it does not, give it a line of its own that is no longer than the lines beside it.

Completeness is the failure to guard against: a draft naming every identifier a change introduced buries the few calls a consumer starts from beneath everything that arrived with them. Before finishing, strike each identifier that arrived only as part of another new one the entry already names. Options are the likeliest to slip through, because what they choose reads as part of the feature, but a consumer finds them from the call that takes them. Apply the same test to a draft you were handed as to one you wrote.

For example, the storage module's `Client.From` returns a `Bucket` whose `Upload` and `Update` take an `io.Reader` and options from the `fileoptions` package. That earns one line in the voice of the entry around it, with the reader, the package and what its options choose left out.

```markdown
`Client.From` returns a `Bucket` with methods `Upload` and `Update` for its files.
```
