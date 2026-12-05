package db

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Long-lived, revocable API tokens for the MCP connector. See
// migrations/0030_api_tokens.sql for why they exist and how they are stored.

// APITokenPrefix prefixes every token secret so it is recognizable in logs and
// config and can be told apart from a session JWT.
const APITokenPrefix = "artex_pat_"

// APITokenScopeMCP is the only scope today: the token is accepted on the MCP
// connector endpoint and nowhere else.
const APITokenScopeMCP = "mcp"

// apiTokenRandomBytes is the entropy of the secret (256 bits).
const apiTokenRandomBytes = 32

// ErrAPITokenNotFound is returned when revoking a token id that does not exist.
var ErrAPITokenNotFound = errors.New("api token not found")

// APIToken is a token's metadata as stored (never the secret, which is shown
// only once at creation).
type APIToken struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	TokenPrefix string     `json:"token_prefix"`
	Scope       string     `json:"scope"`
	CreatedAt   time.Time  `json:"created_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
}

// hashAPIToken is the SHA-256 (hex) of a token secret — the value stored and the
// value a presented token is looked up by.
func hashAPIToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// newAPITokenSecret mints a fresh token secret and returns it with its hash and
// a display prefix. The secret is `artex_pat_` + 32 random bytes (base64url, no
// padding); the prefix keeps the scheme and the first 4 secret characters.
func newAPITokenSecret() (secret, hash, prefix string, err error) {
	buf := make([]byte, apiTokenRandomBytes)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", err
	}
	secret = APITokenPrefix + base64.RawURLEncoding.EncodeToString(buf)
	hash = hashAPIToken(secret)
	// e.g. "artex_pat_AbCd…" — enough to recognize, far too little to reconstruct.
	tail := secret[len(APITokenPrefix):]
	if len(tail) > 4 {
		tail = tail[:4]
	}
	prefix = APITokenPrefix + tail + "…"
	return secret, hash, prefix, nil
}

// CreateAPIToken creates a token with the given name and returns the one-time
// plaintext secret plus the stored metadata. The secret is never retrievable
// again.
func (d *DB) CreateAPIToken(name string) (secret string, tok *APIToken, err error) {
	name = strings.TrimSpace(name)
	if len(name) > 200 {
		return "", nil, fmt.Errorf("token name too long (max 200 characters)")
	}
	secret, hash, prefix, err := newAPITokenSecret()
	if err != nil {
		return "", nil, err
	}
	tok = &APIToken{Scope: APITokenScopeMCP}
	err = d.QueryRow(`INSERT INTO api_tokens(name, token_hash, token_prefix, scope)
VALUES ($1,$2,$3,$4) RETURNING id, name, token_prefix, scope, created_at`,
		name, hash, prefix, APITokenScopeMCP).
		Scan(&tok.ID, &tok.Name, &tok.TokenPrefix, &tok.Scope, &tok.CreatedAt)
	if err != nil {
		return "", nil, err
	}
	return secret, tok, nil
}

// VerifyAPIToken reports whether secret is a live (non-revoked) API token with
// the given scope, returning its metadata. A non-matching or revoked token
// returns ok=false with no error. The constant-time scope check and the exact
// hash match avoid leaking which part failed. A successful verify touches
// last_used_at (best effort; a failure there does not fail the verify).
func (d *DB) VerifyAPIToken(secret, scope string) (tok *APIToken, ok bool, err error) {
	secret = strings.TrimSpace(secret)
	if !strings.HasPrefix(secret, APITokenPrefix) {
		return nil, false, nil // not an API token (e.g. a session JWT)
	}
	hash := hashAPIToken(secret)
	var t APIToken
	err = d.QueryRow(`SELECT id, name, token_prefix, scope, created_at, last_used_at, revoked_at
FROM api_tokens WHERE token_hash=$1 AND revoked_at IS NULL`, hash).
		Scan(&t.ID, &t.Name, &t.TokenPrefix, &t.Scope, &t.CreatedAt, &t.LastUsedAt, &t.RevokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if subtle.ConstantTimeCompare([]byte(t.Scope), []byte(scope)) != 1 {
		return nil, false, nil
	}
	_, _ = d.Exec(`UPDATE api_tokens SET last_used_at=now() WHERE id=$1`, t.ID)
	return &t, true, nil
}

// ListAPITokens returns all tokens (including revoked ones, so the UI can show
// history), newest first. Never includes the secret or its hash.
func (d *DB) ListAPITokens() ([]*APIToken, error) {
	rows, err := d.Query(`SELECT id, name, token_prefix, scope, created_at, last_used_at, revoked_at
FROM api_tokens ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*APIToken
	for rows.Next() {
		var t APIToken
		if err := rows.Scan(&t.ID, &t.Name, &t.TokenPrefix, &t.Scope, &t.CreatedAt, &t.LastUsedAt, &t.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, &t)
	}
	return out, rows.Err()
}

// RevokeAPIToken marks a token revoked (idempotent: revoking an already-revoked
// token is a no-op success). Returns ErrAPITokenNotFound for an unknown id.
func (d *DB) RevokeAPIToken(id int64) error {
	res, err := d.Exec(`UPDATE api_tokens SET revoked_at=COALESCE(revoked_at, now()) WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrAPITokenNotFound
	}
	return nil
}
