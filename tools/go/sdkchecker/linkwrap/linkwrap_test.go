package linkwrap_test

import (
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/supabase/supabase-go/tools/go/sdkchecker/linkwrap"
)

func TestAnalyzer(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), linkwrap.Analyzer, "wrap")
}
