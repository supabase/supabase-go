package options_test

import (
	"testing"

	"github.com/supabase/supabase-go/storage/internal/options"
)

// parameters is a parameters type as a package under storage/internal declares one.
type parameters struct {
	first, second int
}

// option is an option type as a package under storage declares one, a struct embedding a Setter.
type option struct{ options.Setter[parameters] }

// TestResolveAppliesOptionsInOrder pins that options apply in the order given, so the last setting
// of a parameter wins, that a nil option and an option of another parameters type set nothing and
// that a parameter no option set stays zero.
func TestResolveAppliesOptionsInOrder(t *testing.T) {
	type other struct{ options.Setter[struct{}] }
	resolved := options.Resolve[parameters]([]any{
		option{func(p *parameters) { p.first = 1 }},
		nil,
		other{func(*struct{}) {}},
		option{func(p *parameters) { p.first = 2 }},
	})
	if resolved.first != 2 || resolved.second != 0 {
		t.Errorf("Resolve = %+v, want first 2 and second 0", resolved)
	}
}
