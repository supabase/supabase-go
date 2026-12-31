package storage_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/bucketsettings"
)

// ExampleClient_GetBucket reads one bucket's settings with the project's secret key, which sees
// every bucket whatever the project's policies, and branches on the service's error code when the
// bucket does not exist. It requires a reachable Supabase project, so it is compiled but not run by
// go test.
func ExampleClient_GetBucket() {
	client, err := storage.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := client.GetBucket(context.Background(), "avatars")
	if err != nil {
		if storageError, ok := errors.AsType[*storage.Error](err); ok && storageError.Code == "NoSuchBucket" {
			fmt.Println("no bucket named avatars")
			return
		}
		fmt.Println(err)
		return
	}
	avatars := result.Bucket()
	limit, limited := avatars.FileSizeLimit()
	fmt.Println(avatars.Name(), avatars.IsPublic(), limit, limited)
}

// ExampleClient_CreateBucket creates a bucket with the project's secret key, choosing its settings
// through bucketsettings options, where a setting no option chooses is left to the service's
// default, and treats a bucket that already exists as done. It requires a reachable Supabase
// project, so it is compiled but not run by go test.
func ExampleClient_CreateBucket() {
	client, err := storage.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := client.CreateBucket(context.Background(), "avatars",
		bucketsettings.WithFileSizeLimit(1<<20),
		bucketsettings.WithAllowedMIMETypes("image/png", "image/gif"))
	if err != nil {
		if storageError, ok := errors.AsType[*storage.Error](err); ok && storageError.Code == "BucketAlreadyExists" {
			fmt.Println("avatars already exists")
			return
		}
		fmt.Println(err)
		return
	}
	fmt.Println("created", result.Name())
}
