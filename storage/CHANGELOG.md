# Changelog

All notable changes to this module will be documented in this file.

This module is one of a number of modules defined in a multi-module repository.
Refer to [GitHub `../DEVELOPMENT.md`](https://github.com/supabase/supabase-go/blob/main/DEVELOPMENT.md#changelogs) for further details on structure and format, and to [GitHub `../CHANGELOG.md`](https://github.com/supabase/supabase-go/blob/main/CHANGELOG.md) for sibling modules.

## Unreleased

Storage client for the project's buckets and their files.

- `Client` has methods `ListBuckets`, `GetBucket`, `CreateBucket`, `UpdateBucket`, `EmptyBucket` and `DeleteBucket`
- `Client.From` returns a `Bucket` with methods `Upload`, `Update`, `Download` and `DownloadStream` for its files
- `Client.WithAccessTokenProvider` runs any of them as a signed-in user, so that user's Row Level Security policies apply

See the [package documentation](https://pkg.go.dev/github.com/supabase/supabase-go/storage).
