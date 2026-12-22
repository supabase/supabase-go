// Package asuser exercises the storage module against the live local Supabase stack that
// scripts/integration-test.sh starts, as a signed-in user. Every client here holds the publishable
// key, and the secret key is absent from the package's environment.
package asuser
