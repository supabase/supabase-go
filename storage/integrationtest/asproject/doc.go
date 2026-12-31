// Package asproject exercises the storage module against the live local Supabase stack that
// scripts/integration-test.sh starts, as the project. The secret key is in the package's
// environment, and the service applies no Row Level Security policy to a client holding it. A test
// of the boundary between the project and a signed-in user also holds the publishable key, acting
// as that user under the policies.
package asproject
