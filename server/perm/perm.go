// Package perm lists the permissions an API route can require.
//
// Every route is registered with one of them (Server.handle). For now there
// are only two: Public routes answer without a session, Authenticated routes
// need a valid session. Finer permissions come with user accounts and roles.
package perm

// Perm is the permission a route needs. The zero value means "not set", and
// a route without a permission is denied.
type Perm uint8

const (
	// Public routes are served without a session (sign-in, health, ready).
	Public Perm = iota + 1
	// Authenticated routes need a valid session.
	Authenticated
	// MCPConnector routes accept either a console session or a long-lived,
	// revocable API token (Authorization: Bearer artex_pat_…). API tokens are
	// accepted only on routes carrying this permission, so a connector token is
	// scoped to the MCP endpoint and cannot drive the rest of the console API.
	MCPConnector
)

func (p Perm) String() string {
	switch p {
	case Public:
		return "public"
	case Authenticated:
		return "authenticated"
	case MCPConnector:
		return "mcp-connector"
	}
	return "none"
}
