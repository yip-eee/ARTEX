package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Autumn-27/artex/db"
	"github.com/Autumn-27/artex/server/perm"
)

// TestMCPConnectorTokenAuth exercises the auth chain for the MCP endpoint:
// a live API token or a console session reaches an MCPConnector route, a
// revoked / wrong / missing token is rejected, and an API token is NOT accepted
// on an ordinary Authenticated route (it is scoped to the MCP endpoint only).
func TestMCPConnectorTokenAuth(t *testing.T) {
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		db.SkipPGUnavailable(t, err)
	}
	defer m.Close()

	stamp := time.Now().UnixNano()
	s := &Server{
		m:              m,
		jwtKey:         []byte("0123456789abcdef0123456789abcdef"),
		loginLimit:     newLoginLimiter(time.Now),
		pwdLimit:       newLoginLimiter(time.Now),
		authHashKey:    fmt.Sprintf("test.password_hash.%d", stamp),
		authVersionKey: fmt.Sprintf("test.password_version.%d", stamp),
	}
	t.Cleanup(func() {
		_, _ = m.pg.Exec(`DELETE FROM settings WHERE key=$1 OR key=$2`, s.authHashKey, s.authVersionKey)
	})

	// Initialise a password to get a working session token (also readies pwdState).
	s.setupToken = "setup-ok"
	w := httptest.NewRecorder()
	s.authInit(w, httptest.NewRequest("POST", "/api/auth/init",
		strings.NewReader(`{"password":"correct-horse-1","setup_token":"setup-ok"}`)))
	if w.Code != 200 {
		t.Fatalf("init status=%d body=%s", w.Code, w.Body.String())
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &issued); err != nil || issued.Token == "" {
		t.Fatalf("init token: %v body=%s", err, w.Body.String())
	}
	session := issued.Token

	// Mint a live MCP-scoped API token, and a second one we will revoke.
	liveSecret, live, err := m.pg.CreateAPIToken("live connector")
	if err != nil {
		t.Fatal(err)
	}
	defer m.pg.Exec(`DELETE FROM api_tokens WHERE id=$1`, live.ID)
	revokedSecret, revoked, err := m.pg.CreateAPIToken("revoked connector")
	if err != nil {
		t.Fatal(err)
	}
	defer m.pg.Exec(`DELETE FROM api_tokens WHERE id=$1`, revoked.ID)
	if err := m.pg.RevokeAPIToken(revoked.ID); err != nil {
		t.Fatal(err)
	}

	// A tiny handler stands in for the real route handlers so this test exercises
	// only the auth middleware (requireAuth + requirePerm/mcpAuthOK).
	var reached bool
	stub := func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(200) }
	mux := newAPIMux()
	s.handle(mux, "POST /api/mcp/serve", perm.MCPConnector, stub)
	s.handle(mux, "GET /api/tasks", perm.Authenticated, stub)
	chain := s.requireAuth(s.requirePerm(mux))

	do := func(method, target, token string) int {
		reached = false
		r := httptest.NewRequest(method, target, nil)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, r)
		return rec.Code
	}

	cases := []struct {
		name   string
		method string
		path   string
		token  string
		want   int
	}{
		{"mcp with live API token", "POST", "/api/mcp/serve", liveSecret, 200},
		{"mcp with session", "POST", "/api/mcp/serve", session, 200},
		{"mcp with revoked token", "POST", "/api/mcp/serve", revokedSecret, 401},
		{"mcp with garbage token", "POST", "/api/mcp/serve", "artex_pat_not-real", 401},
		{"mcp with no token", "POST", "/api/mcp/serve", "", 401},
		{"authenticated route rejects API token", "GET", "/api/tasks", liveSecret, 401},
		{"authenticated route accepts session", "GET", "/api/tasks", session, 200},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := do(c.method, c.path, c.token)
			if got != c.want {
				t.Fatalf("status = %d, want %d", got, c.want)
			}
			// The handler must run exactly when the request was allowed (200),
			// and must never run when the middleware rejected it.
			if wantReached := c.want == 200; reached != wantReached {
				t.Fatalf("handler reached = %v, want %v", reached, wantReached)
			}
		})
	}
}
