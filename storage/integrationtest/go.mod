// Integration tests for the storage module. A non-published module outside
// the go.work workspace, so the published storage go.mod stays free of
// test-only requirements. Scripts run it with GOWORK=off, and the replace
// directives below resolve every requirement from the local tree.
module github.com/supabase/supabase-go/storage/integrationtest

go 1.26

require (
	github.com/supabase/supabase-go/core v0.1.0-alpha.6
	github.com/supabase/supabase-go/integration-testing/testkit v0.0.0-00010101000000-000000000000
	github.com/supabase/supabase-go/storage v0.0.0-00010101000000-000000000000
)

replace (
	github.com/supabase/supabase-go/core => ../../core
	github.com/supabase/supabase-go/integration-testing/testkit => ../../integration-testing/testkit
	github.com/supabase/supabase-go/storage => ../../storage
)
