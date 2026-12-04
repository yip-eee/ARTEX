# Vendored Norma

This is a local copy of github.com/Autumn-27/norma (BaaRai/Norma v0.4.13) so the
ARTEX round-2 changes to the LLM layer (reasoning hygiene, cache breakpoints) can
live in-repo without a separate Norma fork. `go.mod` points the module replace at
this directory: `replace github.com/Autumn-27/norma => ./third_party/norma`.

To move these patches to a real Norma fork later, copy the changed files under
`llm/` into the fork and repoint the replace at the fork's tag. The patches are
isolated to `llm/`.
