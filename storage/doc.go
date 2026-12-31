// Package storage is the Supabase Storage client for a Go backend's buckets. A [Client] lists the
// project's buckets with [Client.ListBuckets] and fetches one with [Client.GetBucket]:
//
//	result, err := client.GetBucket(ctx, "avatars")
//	if err != nil {
//	    // handle the failure
//	}
//	limit, limited := result.Info().FileSizeLimit()
//
// A backend holding the secret key also manages buckets. [Client.CreateBucket] creates one with the
// settings that [github.com/supabase/supabase-go/storage/bucketsettings] options choose,
// [Client.UpdateBucket] changes those settings, [Client.EmptyBucket] removes a bucket's files and
// [Client.DeleteBucket] removes the bucket:
//
//	_, err = client.CreateBucket(ctx, "avatars",
//	    bucketsettings.WithPublic(true),
//	    bucketsettings.WithFileSizeLimit(1 << 20))
//
// [Client.From] returns the [Bucket] through which a bucket's files are written, where
// [Bucket.Upload] stores a file and [Bucket.Update] replaces one. The body is an [io.Reader] that
// is sent as it is read, whatever its size. The content type and cache control stored with the
// file, the length the request declares and whether an existing file is replaced are options from
// [github.com/supabase/supabase-go/storage/fileoptions]:
//
//	result, err := client.From("avatars").Upload(ctx, "folder/cat.png", file,
//	    fileoptions.WithContentType("image/png"))
//
// Every request authenticates with the project API key, and the Storage service applies the
// [Row Level Security] policies of the role that key carries. A publishable key alone reads what
// the project's policies on storage.buckets grant the anon role, which is nothing until the project
// adds one, and the secret key reads everything. To act for a signed-in end user instead, attach an
// access-token provider with [Client.WithAccessTokenProvider]. A static token the program received,
// such as the bearer token of an inbound HTTP request, can be attached via
// [configuration.NewAccessTokenProvider]:
//
//	userClient := client.WithAccessTokenProvider(
//	    configuration.NewAccessTokenProvider(accessToken))
//
// A failure the service reports is an [*Error] carrying its machine-readable [error code], such as
// NoSuchBucket, which is the field to branch on. The service answers nearly every failure with HTTP
// 400 and states the status it means in the body, which [Error.ServiceStatus] carries.
//
// [Row Level Security]: https://supabase.com/docs/guides/storage/security/access-control
// [error code]: https://supabase.com/docs/guides/storage/debugging/error-codes
package storage
