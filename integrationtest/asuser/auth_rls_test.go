package asuser

import (
	"testing"

	"github.com/supabase/supabase-go"
	"github.com/supabase/supabase-go/core/configuration"
	"github.com/supabase/supabase-go/integration-testing/testkit"
	"github.com/supabase/supabase-go/postgrest"
)

// practiceLog maps a row of the public.practice_logs table, whose Row Level Security policies admit
// a user to only their own rows. The id is a server-defaulted UUID, so omitzero leaves it out of an
// insert.
type practiceLog struct {
	ID      string `json:"id,omitzero"`
	UserID  string `json:"user_id"`
	Piece   string `json:"piece"`
	Minutes int    `json:"minutes"`
}

// TestVerifiedTokenScopesRLSQuery is the composed Alpha use case through one configured root
// client: a backend verifies an inbound end-user token with the Auth client, then issues a database
// call as that user, and Row Level Security confines the result to the user's own rows.
// Standalone-module coverage of the same flow lives in auth/integrationtest/asuser.
func TestVerifiedTokenScopesRLSQuery(t *testing.T) {
	projectURL, apiKey := testkit.Credentials(t)
	user := testkit.SignUpUser(t, projectURL, apiKey)

	client, err := supabase.New(projectURL, apiKey)
	if err != nil {
		t.Fatalf("supabase.New: %v", err)
	}

	// 1. Verify the token the way backend middleware would.
	result, err := client.Auth().GetClaims(t.Context(), user.AccessToken)
	if err != nil {
		t.Fatalf("GetClaims: %v", err)
	}
	if claims := result.Claims(); claims.Subject() != user.ID {
		t.Fatalf("verified subject = %q, want %q", claims.Subject(), user.ID)
	}

	// 2. Act as the verified user against the database with the same token.
	userDatabase := client.Database().WithAccessTokenProvider(
		configuration.NewAccessTokenProvider(user.AccessToken),
	)

	_, err = postgrest.Execute(
		t.Context(), userDatabase,
		postgrest.From[practiceLog]("practice_logs").Insert(
			practiceLog{UserID: user.ID, Piece: "Verified Etude", Minutes: 25},
		),
	)
	if err != nil {
		t.Fatalf("insert as verified user: %v", err)
	}

	rows, _, err := postgrest.Collect(t.Context(), userDatabase, postgrest.From[practiceLog]("practice_logs"))
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("verified user saw %d rows, want exactly 1 (only their own)", len(rows))
	}
	if rows[0].UserID != user.ID {
		t.Errorf("row owned by %q, want the verified user %q", rows[0].UserID, user.ID)
	}
}
