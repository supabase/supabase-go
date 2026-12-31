# Changelog

All notable changes to this module will be documented in this file.

This module is one of a number of modules defined in a multi-module repository.
Refer to [GitHub `../DEVELOPMENT.md`](https://github.com/supabase/supabase-go/blob/main/DEVELOPMENT.md#changelogs) for further details on structure and format, and to [GitHub `../CHANGELOG.md`](https://github.com/supabase/supabase-go/blob/main/CHANGELOG.md) for sibling modules.

## `v0.1.0-alpha.8` (2026-12-31)

### Changed

`Client.WithAccessTokenProvider` and the `WithAccessTokenProvider` option now panic when given a nil provider, where before every call made with that provider failed with `ErrMissingAccessTokenProvider`.

The `ErrMissingAccessTokenProvider` error has now been removed.

- Upgrades `core` from `v0.1.0-alpha.6` to `v0.1.0-alpha.7`.

## `v0.1.0-alpha.7` (2026-12-17)

### Fixed

Aligns how our automatic retries wait between attempts with the [cross-SDK automatic retry spec](https://github.com/supabase/sdk/blob/ed04f1b542daf0c3227d2a565879ed2c09e06a5f/packages/capability-matrix/specs/database/configuration/auto_retry.md) for the `database.configuration.auto_retry` capability:

- the wait before a retry is now a random time of up to 1s, 2s or 4s, where before it was exactly 1s, 2s or 4s
- a `Retry-After` header that gives an HTTP date is now read, and the retry waits until that date, where before a date was ignored
- a `Retry-After` over 30 seconds now stops the retries and the read fails with that response, where before the client waited the full time and retried
- a read whose context ends during the wait after a transport failure now fails with the context's error, where before it failed with the transport failure

Aligns `Client.WithAccessTokenProvider` and the `WithAccessTokenProvider` option with the [cross-SDK per-request access token spec](https://github.com/supabase/sdk/blob/74b4880b0e6bea34f16d0dcffbeef1cef6f45ab6/packages/capability-matrix/specs/database/configuration/access_token.md) for the `database.configuration.access_token` capability. An empty token is now sent as given, where before the call failed with `ErrMissingAccessToken`. That error is also now renamed to `ErrMissingAccessTokenProvider`.

## `v0.1.0-alpha.6` (2026-12-09)

### Fixed

Aligns our implementation of `RPCRowsCall.ReadOnly` and `RPCValueCall.ReadOnly` with the [cross-SDK function call spec](https://github.com/supabase/sdk/blob/5914e373794bca46b7d63021b908741017d070da/packages/capability-matrix/specs/database/query/rpc.md) for the `database.query.rpc` capability. A read-only call is now sent as a POST, as it is without `ReadOnly`, when one of its arguments cannot reach the function as a query parameter, where before it was always a GET:

- a `null` argument now arrives as a null, where before it arrived as the text `null`
- a string argument that starts like a filter, such as `in.the.park` or `not.available`, now arrives as given, where before the call failed or the function ran without it
- an argument named for a request option, such as `select` or `limit`, or with a dot in its name, now arrives as given, where before PostgREST read it as that option or as the path of an embedded resource
- an array or object argument now arrives as JSON, which PostgREST converts to the type of its parameter, where before an array went as a Postgres array literal, which a parameter of a JSON type rejects

A call sent as a POST is never retried, and PostgREST runs it in a read-only transaction only when the function is declared `STABLE` or `IMMUTABLE`.

## `v0.1.0-alpha.5` (2026-12-02)

### Fixed

`CollectSingleMaybe`:  
A write to a table named `rpc` is now counted by the server, as a write to any other table is, so one that affects more than one row is rolled back and fails with `ErrTooManyRows`.
Before this fix it went out as a function call, so the server made the write whatever it affected, and an insert or delete yielded the empty result even for the row it wrote.

## `v0.1.0-alpha.4` (2026-11-27)

### Fixed

Aligns our implementation of `CollectSingleMaybe` with the [cross-SDK at-most-one-row spec](https://github.com/supabase/sdk/blob/16c8713d21a14625dfeac6c7afa558399a646be4/packages/capability-matrix/specs/database/using_modifiers/maybe_single_row.md) for the `database.using_modifiers.maybe_single_row` capability:

- the `Response` of a write that affects no row now reports HTTP status 200, where before it carried the server's 406
- a function's single array value, which the server counts as one row, now decodes whole into a slice `Row` such as `[]int`, where before the call failed with a decoding error

Automatic retries of a read:  
A retry now waits its 1s, 2s or 4s backoff when the response's `Retry-After` header asks for zero seconds, where before it went out at once.
PostgREST sends that header with every 503, so such a read spent its three retries with no wait between them.

## `v0.1.0-alpha.3` (2026-11-24)

### Fixed

`RPCRowsCall.ReadOnly` and `RPCValueCall.ReadOnly`:  
An array argument of a read-only function call now reaches the function with the elements it was given.
Before this fix an element holding a comma, brace, double quote or backslash, or one that was empty, padded with whitespace or spelled `NULL`, was split, altered or rejected.

`FilterBuilder` methods `ContainsAll`, `ContainedBy`, `OverlapsAny`, `LikeAll`, `LikeAny`, `ILikeAll` and `ILikeAny`:  
An element spelling `NULL` in any letter case now arrives as that text.
Before this fix Postgres read it as a null, which matches nothing.

## `v0.1.0-alpha.2` (2026-11-09)

### Added

The sentinel a singular request's refusal stands for, wrapped by the `Error` that answers it:

- `ErrNoRows` and `ErrTooManyRows`, from `CollectSingle`
- `ErrTooManyRows`, from a write through `CollectSingleMaybe`

### Fixed

A response body that cannot be read in full or closed fails the call, where before a failed close was ignored and a body that could not be drained was retried regardless:

- `Collect`, `CollectSingle`, `CollectSingleMaybe`, `CollectRaw` and `Execute`

Aligns `CollectSingleMaybe` with the [cross-SDK at-most-one-row spec](https://github.com/supabase/sdk/blob/fe473e180d7d579a012e9da6be7c4b16d7a78428/packages/capability-matrix/specs/database/using_modifiers/maybe_single_row.md), where before it counted every result on the client, so a write that matched more than one row changed every one before failing:

- a write through `CollectSingleMaybe` is counted by the server inside its transaction, so one that would affect more than one row changes nothing, and one that affects no row returns a `Response` carrying the server's 406
- a read is counted from the `Content-Range` header

## `v0.1.0-alpha.1` (2026-10-01)

Database client with a chained query builder over PostgREST, for filtered, ordered and paginated reads, writes (insert, upsert, update and delete) and Postgres function calls. An access-token provider runs queries as a signed-in user, so that user's Row Level Security policies apply. See the [package documentation](https://pkg.go.dev/github.com/supabase/supabase-go/postgrest).
