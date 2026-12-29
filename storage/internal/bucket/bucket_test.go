package bucket_test

import (
	"slices"
	"testing"
	"time"

	"github.com/supabase/supabase-go/storage/internal/bucket"
)

// TestParse pins how one bucket's JSON decodes, covering every field the package reads, null
// settings as unset, absent timestamps as the zero time and both offset spellings the service
// writes.
func TestParse(t *testing.T) {
	testCases := []struct {
		name          string
		body          string
		wantID        string
		wantPublic    bool
		wantLimit     int64
		wantLimited   bool
		wantMIMETypes []string
		wantCreatedAt time.Time
		wantUpdatedAt time.Time
	}{
		{
			name:          "every field, with times at a +00:00 offset",
			body:          `{"id":"avatars","name":"avatars","public":true,"file_size_limit":1048576,"allowed_mime_types":["image/png","image/gif"],"created_at":"2026-12-01T09:30:00.123456+00:00","updated_at":"2026-12-02T10:15:00+00:00"}`,
			wantID:        "avatars",
			wantPublic:    true,
			wantLimit:     1048576,
			wantLimited:   true,
			wantMIMETypes: []string{"image/png", "image/gif"},
			wantCreatedAt: time.Date(2026, time.December, 1, 9, 30, 0, 123456000, time.UTC),
			wantUpdatedAt: time.Date(2026, time.December, 2, 10, 15, 0, 0, time.UTC),
		},
		{
			name:   "null settings and no timestamps",
			body:   `{"id":"scores","name":"scores","public":false,"file_size_limit":null,"allowed_mime_types":null}`,
			wantID: "scores",
		},
		{
			name:          "times written with Z",
			body:          `{"id":"posters","name":"posters","created_at":"2026-12-03T08:00:00.000001Z","updated_at":"2026-12-03T08:00:00Z"}`,
			wantID:        "posters",
			wantCreatedAt: time.Date(2026, time.December, 3, 8, 0, 0, 1000, time.UTC),
			wantUpdatedAt: time.Date(2026, time.December, 3, 8, 0, 0, 0, time.UTC),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			parsed, err := bucket.Parse([]byte(testCase.body))
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if parsed.ID() != testCase.wantID || parsed.Name() != testCase.wantID {
				t.Errorf("ID and Name = (%q, %q), want both %q", parsed.ID(), parsed.Name(), testCase.wantID)
			}
			if parsed.IsPublic() != testCase.wantPublic {
				t.Errorf("IsPublic = %t, want %t", parsed.IsPublic(), testCase.wantPublic)
			}
			if limit, limited := parsed.FileSizeLimit(); limit != testCase.wantLimit || limited != testCase.wantLimited {
				t.Errorf("FileSizeLimit = (%d, %t), want (%d, %t)", limit, limited, testCase.wantLimit, testCase.wantLimited)
			}
			if mimeTypes := parsed.AllowedMIMETypes(); !slices.Equal(mimeTypes, testCase.wantMIMETypes) {
				t.Errorf("AllowedMIMETypes = %q, want %q", mimeTypes, testCase.wantMIMETypes)
			}
			if !parsed.CreatedAt().Equal(testCase.wantCreatedAt) || !parsed.UpdatedAt().Equal(testCase.wantUpdatedAt) {
				t.Errorf("CreatedAt and UpdatedAt = (%v, %v), want (%v, %v)",
					parsed.CreatedAt(), parsed.UpdatedAt(), testCase.wantCreatedAt, testCase.wantUpdatedAt)
			}
		})
	}
}

// TestParseRejectsABodyThatIsNotJSON pins that Parse fails on a body that is not JSON at all.
func TestParseRejectsABodyThatIsNotJSON(t *testing.T) {
	if _, err := bucket.Parse([]byte("<html><body>Bad Gateway</body></html>")); err == nil {
		t.Error("Parse succeeded, want a failure")
	}
}

// TestParseList pins that a JSON array decodes into buckets in the service's order, an empty array
// into no buckets, and anything but an array fails.
func TestParseList(t *testing.T) {
	testCases := []struct {
		name        string
		body        string
		wantIDs     []string
		wantFailure bool
	}{
		{name: "two buckets", body: `[{"id":"avatars","name":"avatars"},{"id":"scores","name":"scores"}]`, wantIDs: []string{"avatars", "scores"}},
		{name: "no buckets", body: `[]`},
		{name: "an object", body: `{"id":"avatars","name":"avatars"}`, wantFailure: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			parsed, err := bucket.ParseList([]byte(testCase.body))
			if (err != nil) != testCase.wantFailure {
				t.Fatalf("ParseList error = %v, want a failure: %t", err, testCase.wantFailure)
			}
			var ids []string
			for _, item := range parsed {
				ids = append(ids, item.ID())
			}
			if !slices.Equal(ids, testCase.wantIDs) {
				t.Errorf("ParseList IDs = %q, want %q", ids, testCase.wantIDs)
			}
		})
	}
}

// TestAllowedMIMETypesIsACopy pins the defensive copy, so that changing the slice AllowedMIMETypes
// returns leaves the next call's answer as the service sent it.
func TestAllowedMIMETypesIsACopy(t *testing.T) {
	parsed, err := bucket.Parse([]byte(`{"id":"avatars","name":"avatars","allowed_mime_types":["image/png","image/gif"]}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	changed := parsed.AllowedMIMETypes()
	changed[0] = "text/html"

	if got, want := parsed.AllowedMIMETypes(), []string{"image/png", "image/gif"}; !slices.Equal(got, want) {
		t.Errorf("AllowedMIMETypes after changing an earlier copy = %q, want %q", got, want)
	}
}
