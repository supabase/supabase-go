// The backend the RLS walkthrough builds: verify an inbound end-user access
// token, then serve that user's own rows under Row Level Security, through one
// configured root client. A non-published module outside the go.work
// workspace; the replace directives resolve the SDK modules from the local
// tree.
module github.com/supabase/supabase-go/examples/rls-backend

go 1.26

require (
	github.com/supabase/supabase-go v0.1.0-alpha.10
	github.com/supabase/supabase-go/core v0.1.0-alpha.6
	github.com/supabase/supabase-go/postgrest v0.1.0-alpha.7
)

require (
	github.com/supabase/supabase-go/auth v0.1.0-alpha.9 // indirect
	github.com/supabase/supabase-go/storage v0.0.0-00010101000000-000000000000 // indirect
)

replace (
	github.com/supabase/supabase-go => ../..
	github.com/supabase/supabase-go/auth => ../../auth
	github.com/supabase/supabase-go/core => ../../core
	github.com/supabase/supabase-go/postgrest => ../../postgrest
	github.com/supabase/supabase-go/storage => ../../storage
)
