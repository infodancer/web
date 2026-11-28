-- name: DeleteRedirectFrom :exec
-- The target of a new redirect is live again: it no longer redirects anywhere.
DELETE FROM redirect_paths WHERE old_path = @path;

-- name: RepointRedirectsTo :exec
-- Collapse chains: everything that pointed at @old_target now points at
-- @new_target, so a lookup never takes two hops.
UPDATE redirect_paths SET new_path = @new_target WHERE new_path = @old_target;

-- name: UpsertRedirect :exec
INSERT INTO redirect_paths (old_path, new_path)
VALUES (@old_path, @new_path)
ON CONFLICT (old_path) DO UPDATE
SET new_path = EXCLUDED.new_path, created_at = NOW();

-- name: GetRedirect :one
SELECT old_path, new_path, created_at FROM redirect_paths WHERE old_path = @old_path;
