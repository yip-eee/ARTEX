-- llm_profiles.reasoning_format (Groq reasoning-format fix, round 2 Part A).
--
-- The column was added to the CREATE TABLE in schema.sql only. CREATE TABLE IF
-- NOT EXISTS leaves an existing llm_profiles table untouched, so a database
-- created before that change never got the column, and every query that selects
-- it (profileCols) failed with `column "reasoning_format" does not exist`
-- (SQLSTATE 42703). That broke loading any LLM profile on upgraded installs.
--
-- Idempotent: a fresh database already has the column from schema.sql.
ALTER TABLE llm_profiles ADD COLUMN IF NOT EXISTS reasoning_format TEXT NOT NULL DEFAULT '';
