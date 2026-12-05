package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Autumn-27/artex/db"
)

// Console REST API for managing long-lived API tokens (the MCP connector
// credential). All routes here are perm.Authenticated — only a logged-in
// operator can mint or revoke a token. The token secret is returned exactly
// once, by POST; it is never retrievable afterwards.

const maxAPITokenRequestBytes = 4 << 10

type apiTokenRequest struct {
	Name string `json:"name"`
}

// pgListAPITokens — GET /api/api-tokens. Returns all tokens (including revoked
// ones, for history), newest first; never the secret or its hash.
func (s *Server) pgListAPITokens(w http.ResponseWriter, _ *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	tokens, err := pg.ListAPITokens()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

// pgCreateAPIToken — POST /api/api-tokens. Mints a token and returns the
// one-time plaintext secret alongside the stored metadata.
func (s *Server) pgCreateAPIToken(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAPITokenRequestBytes)
	var req apiTokenRequest
	if err := decode(w, r, &req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeErr(w, http.StatusRequestEntityTooLarge, "request body too large")
		} else {
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	secret, tok, err := pg.CreateAPIToken(strings.TrimSpace(req.Name))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// `secret` is here and only here — the client must store it now.
	writeJSON(w, http.StatusCreated, map[string]any{"secret": secret, "token": tok})
}

// pgRevokeAPIToken — DELETE /api/api-tokens/{id}. Idempotent: revoking an
// already-revoked token still succeeds.
func (s *Server) pgRevokeAPIToken(w http.ResponseWriter, r *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	id, ok := pathInt(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad api token id")
		return
	}
	if err := pg.RevokeAPIToken(id); err != nil {
		if errors.Is(err, db.ErrAPITokenNotFound) {
			writeErr(w, http.StatusNotFound, "api token not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": id})
}
