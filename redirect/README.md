# redirect

Database-backed redirects for pages that moved.

When a page's URL changes -- a retitle that moves a slug, a renamed entity, a restructured section -- every link already shared to the old URL breaks. This component records the move and answers the old path with the new one. It has two calls and no HTTP surface of its own.

```go
r, err := redirect.New(redirect.Config{DB: pool, AutoMigrate: true})

// When the page moves:
err = r.Add(ctx, "/notes/old-title", "/notes/new-title")

// In the handler, just before answering 404:
if to, err := r.Lookup(ctx, req.URL.EscapedPath()); err == nil {
	http.Redirect(w, req, to.To, http.StatusMovedPermanently)
	return
}
```

## Behavior

- **Same site, paths only.** Both sides are absolute paths on the caller's own site. No scheme, host, query string or fragment is stored, and nothing from the request is carried onto the target. `Add` refuses anything that is not a clean path (`ErrInvalidPath`): a leading `//` or `\`, `.` or `..` segments (escaped ones included), empty segments, whitespace, controls, non-ASCII, or a bad percent escape. A stored redirect therefore cannot send a visitor off the site.
- **Escaped and exact.** Pass paths in escaped form, as `url.URL.EscapedPath` returns them. Matching is exact, case and trailing slash included.
- **One hop.** Adding B -> C repoints every A -> B at C. Adding a redirect to a path removes any redirect from that path, since it is live again. Re-adding an old path replaces its target.
- **Dated.** Every redirect records when it was added (re-adding restamps it), so old ones can be expired once there is a policy for it. There is none yet.
- **No authorization.** A redirect reveals that the old path existed and what the new one is. The page at the new path still runs its own access checks, and URLs are not secrets, so that is accepted. A caller that considers even the existence of a path sensitive should not record it.

## Database

Postgres through the host's `*pgxpool.Pool`. One table, `redirect_paths`, migrated by goose under its own version table, `redirect_goose_db_version`, either at `New` (`AutoMigrate`) or by calling `Migrate`.

## Testing

```bash
WEB_TEST_PG='postgres://user:pass@localhost:5432/postgres?sslmode=disable' task test
```

Each test gets a fresh database on that server through `pgtest`; without `WEB_TEST_PG` the database tests skip.
