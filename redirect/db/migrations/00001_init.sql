-- +goose Up

-- redirect_paths records that a page on this site moved: a request for
-- old_path is answered with a 301 to new_path.
--
-- Both are paths on the host's own site, never URLs: no scheme, host, query or
-- fragment. The module validates them before writing (see validPath), so a row
-- here can only ever send a visitor to another page of the same site. Paths are
-- stored in escaped form and matched exactly, case included.
--
-- Chains are collapsed when a redirect is added, so new_path is always a page
-- that was live when the row was written, and a lookup is one hop.
CREATE TABLE redirect_paths (
  old_path   text PRIMARY KEY,
  new_path   text NOT NULL,
  -- When the redirect was recorded (re-adding an old path restamps it), so
  -- old redirects can be expired once a policy exists.
  created_at timestamptz NOT NULL DEFAULT NOW(),
  CHECK (old_path <> new_path)
);

-- Adding B -> C repoints every A -> B; this finds them.
CREATE INDEX redirect_paths_new_path ON redirect_paths (new_path);

-- +goose Down
DROP TABLE IF EXISTS redirect_paths;
