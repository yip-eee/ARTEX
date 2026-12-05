package db

import (
	"strings"
	"testing"
)

// openAPITokenTestDB opens a DB for the api_tokens tests, skipping without PG.
func openAPITokenTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	return d
}

// cleanupAPIToken removes a token row so the test leaves no fixtures behind.
func cleanupAPIToken(d *DB, id int64) {
	d.Exec(`DELETE FROM api_tokens WHERE id=$1`, id)
}

func TestAPITokenCreateVerifyRevoke(t *testing.T) {
	d := openAPITokenTestDB(t)
	defer d.Close()

	secret, tok, err := d.CreateAPIToken("test connector")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupAPIToken(d, tok.ID)

	// The secret is shown once, carries the scheme prefix, and the stored row
	// never holds it.
	if !strings.HasPrefix(secret, APITokenPrefix) {
		t.Fatalf("secret %q missing prefix %q", secret, APITokenPrefix)
	}
	if tok.Name != "test connector" {
		t.Fatalf("name = %q, want %q", tok.Name, "test connector")
	}
	if tok.Scope != APITokenScopeMCP {
		t.Fatalf("scope = %q, want %q", tok.Scope, APITokenScopeMCP)
	}
	if !strings.HasPrefix(tok.TokenPrefix, APITokenPrefix) || !strings.Contains(tok.TokenPrefix, "…") {
		t.Fatalf("display prefix %q not a truncated display form", tok.TokenPrefix)
	}

	// A live token with the right scope verifies.
	got, ok, err := d.VerifyAPIToken(secret, APITokenScopeMCP)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("live token did not verify")
	}
	if got.ID != tok.ID {
		t.Fatalf("verify returned id %d, want %d", got.ID, tok.ID)
	}

	// A different scope does not verify, even for a live token.
	if _, ok, err := d.VerifyAPIToken(secret, "not-mcp"); err != nil || ok {
		t.Fatalf("wrong scope verified: ok=%v err=%v", ok, err)
	}

	// A garbage / non-prefixed secret does not verify and is not an error.
	if _, ok, err := d.VerifyAPIToken("not-an-artex-token", APITokenScopeMCP); err != nil || ok {
		t.Fatalf("non-token verified: ok=%v err=%v", ok, err)
	}

	// After revoke, the same secret no longer verifies.
	if err := d.RevokeAPIToken(tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := d.VerifyAPIToken(secret, APITokenScopeMCP); err != nil || ok {
		t.Fatalf("revoked token verified: ok=%v err=%v", ok, err)
	}

	// Revoke is idempotent.
	if err := d.RevokeAPIToken(tok.ID); err != nil {
		t.Fatalf("second revoke errored: %v", err)
	}
}

func TestAPITokenRevokeUnknown(t *testing.T) {
	d := openAPITokenTestDB(t)
	defer d.Close()

	if err := d.RevokeAPIToken(-1); err != ErrAPITokenNotFound {
		t.Fatalf("revoke unknown id = %v, want ErrAPITokenNotFound", err)
	}
}

func TestAPITokenListIncludesRevoked(t *testing.T) {
	d := openAPITokenTestDB(t)
	defer d.Close()

	_, live, err := d.CreateAPIToken("live one")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupAPIToken(d, live.ID)
	_, dead, err := d.CreateAPIToken("dead one")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanupAPIToken(d, dead.ID)
	if err := d.RevokeAPIToken(dead.ID); err != nil {
		t.Fatal(err)
	}

	tokens, err := d.ListAPITokens()
	if err != nil {
		t.Fatal(err)
	}
	var sawLive, sawDeadRevoked bool
	for _, tok := range tokens {
		switch tok.ID {
		case live.ID:
			sawLive = true
			if tok.RevokedAt != nil {
				t.Fatalf("live token shows revoked_at %v", tok.RevokedAt)
			}
		case dead.ID:
			sawDeadRevoked = true
			if tok.RevokedAt == nil {
				t.Fatal("revoked token shows no revoked_at")
			}
		}
	}
	if !sawLive || !sawDeadRevoked {
		t.Fatalf("list missing tokens: live=%v deadRevoked=%v", sawLive, sawDeadRevoked)
	}
}
