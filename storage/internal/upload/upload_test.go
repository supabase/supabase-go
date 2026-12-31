package upload_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/supabase/supabase-go/storage/internal/upload"
)

// TestHeaderCarriesTheSetParametersAlone pins the headers the parameters become, each set value
// under its header, upsert as the one word the service reads and nothing for a parameter that is
// not set, the declared length included, which is not a header the module writes.
func TestHeaderCarriesTheSetParametersAlone(t *testing.T) {
	testCases := []struct {
		name       string
		parameters upload.Parameters
		want       http.Header
	}{
		{name: "nothing set", want: http.Header{}},
		{
			name:       "a content type",
			parameters: upload.Parameters{ContentType: "image/png"},
			want:       http.Header{"Content-Type": {"image/png"}},
		},
		{
			name:       "a cache control",
			parameters: upload.Parameters{CacheControl: "max-age=3600"},
			want:       http.Header{"Cache-Control": {"max-age=3600"}},
		},
		{
			name:       "an upsert and a declared length",
			parameters: upload.Parameters{Upsert: true, ContentLength: 12},
			want:       http.Header{"X-Upsert": {"true"}},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := testCase.parameters.Header(); !reflect.DeepEqual(got, testCase.want) {
				t.Errorf("Header() = %v, want %v", got, testCase.want)
			}
		})
	}
}
