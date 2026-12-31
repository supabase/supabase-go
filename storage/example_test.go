package storage_test

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/supabase/supabase-go/storage"
	"github.com/supabase/supabase-go/storage/bucketsettings"
	"github.com/supabase/supabase-go/storage/fileoptions"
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
	avatars := result.Info()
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

// ExampleBucket_Upload stores a file from disk with the project's secret key, declaring the file's
// size so that the request carries its length rather than sending the body chunked, naming its
// content type and branching on the service's error code when the key is already in use. It
// requires a reachable Supabase project and a file named cat.png, so it is compiled but not run by
// go test.
func ExampleBucket_Upload() {
	client, err := storage.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}
	file, err := os.Open("cat.png")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			fmt.Println(closeErr)
		}
	}()
	info, err := file.Stat()
	if err != nil {
		fmt.Println(err)
		return
	}

	result, err := client.From("avatars").Upload(context.Background(), "folder/cat.png", file,
		fileoptions.WithContentLength(info.Size()),
		fileoptions.WithContentType("image/png"))
	if err != nil {
		if storageError, ok := errors.AsType[*storage.Error](err); ok && storageError.Code == "KeyAlreadyExists" {
			fmt.Println("folder/cat.png is already in avatars")
			return
		}
		fmt.Println(err)
		return
	}
	fmt.Println("stored", result.FullPath())
}

// ExampleBucket_DownloadStream reads a file with the project's secret key and writes it to disk
// through a temporary file and one rename, branching on the service's error code when the file does
// not exist. It requires a reachable Supabase project, so it is compiled but not run by go test.
func ExampleBucket_DownloadStream() {
	client, err := storage.New("https://PROJECT_ID.supabase.co", "sb_secret_...")
	if err != nil {
		fmt.Println(err)
		return
	}

	stream, err := client.From("avatars").DownloadStream(context.Background(), "folder/cat.png")
	if err != nil {
		if storageError, ok := errors.AsType[*storage.Error](err); ok && storageError.Code == "NoSuchKey" {
			fmt.Println("folder/cat.png is not in avatars")
			return
		}
		fmt.Println(err)
		return
	}
	if err := stream.WriteToFileAtPath("cat.png"); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("wrote cat.png, a", stream.ContentType())
}
