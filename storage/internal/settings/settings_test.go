package settings_test

import (
	"encoding/json"
	"testing"

	"github.com/supabase/supabase-go/storage/internal/settings"
)

// option is an option type as package bucketsettings declares one, a struct embedding a Setter.
type option struct{ settings.Setter }

// TestResolveAppliesOptionsInOrder pins that options apply in the order given, so the last setting
// of a parameter wins, that an option with nothing behind it sets nothing and that a parameter no
// option set stays nil.
func TestResolveAppliesOptionsInOrder(t *testing.T) {
	first, second := int64(1), int64(2)
	resolved := settings.Resolve([]any{
		option{func(parameters *settings.Parameters) { parameters.FileSizeLimit = &first }},
		nil,
		option{func(parameters *settings.Parameters) { parameters.FileSizeLimit = &second }},
	})
	if resolved.FileSizeLimit == nil || *resolved.FileSizeLimit != second {
		t.Errorf("FileSizeLimit = %v, want %d", resolved.FileSizeLimit, second)
	}
	if resolved.Public != nil || resolved.AllowedMIMETypes != nil {
		t.Errorf("Public and AllowedMIMETypes = (%v, %v), want both nil", resolved.Public, resolved.AllowedMIMETypes)
	}
}

// TestParametersMarshalTheSetFieldsAlone pins the request body the settings become. A field an
// option set is present, a false, a zero and a null included, and a field no option set is absent.
func TestParametersMarshalTheSetFieldsAlone(t *testing.T) {
	public, zero := false, int64(0)
	var cleared []string
	allowed := []string{"image/png"}
	testCases := []struct {
		name       string
		parameters settings.Parameters
		want       string
	}{
		{name: "nothing set", want: `{}`},
		{name: "public false", parameters: settings.Parameters{Public: &public}, want: `{"public":false}`},
		{name: "a zero limit", parameters: settings.Parameters{FileSizeLimit: &zero}, want: `{"file_size_limit":0}`},
		{name: "a removed allowlist", parameters: settings.Parameters{AllowedMIMETypes: &cleared}, want: `{"allowed_mime_types":null}`},
		{name: "an allowlist", parameters: settings.Parameters{AllowedMIMETypes: &allowed}, want: `{"allowed_mime_types":["image/png"]}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			encoded, err := json.Marshal(testCase.parameters)
			if err != nil || string(encoded) != testCase.want {
				t.Errorf("Marshal = (%s, %v), want (%s, nil)", encoded, err, testCase.want)
			}
		})
	}
}
