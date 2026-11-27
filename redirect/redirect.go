// Package redirect records that a page moved and answers requests for its old
// path with the new one.
//
// A caller whose URLs change -- a retitle that moves a slug, a renamed entity,
// a restructured section -- calls [Module.Add] with the old and new paths when
// the move happens, and [Module.Lookup] just before it would answer 404. A
// lookup that finds a redirect is answered with a 301 to [Redirect.To]; the
// module itself does no HTTP.
//
// # Same site, paths only
//
// Both sides of a redirect are paths on the caller's own site: no scheme, host,
// query string or fragment, and nothing from the request is carried over. They
// are validated as clean absolute paths on the way in, so a stored redirect can
// only ever send a visitor to another page of the same site; it cannot be used
// as an open redirect. Paths are kept in escaped form, as
// [net/url.URL.EscapedPath] returns them, and matched exactly, case included.
//
// # What a redirect reveals
//
// A redirect tells anyone who asks that the old path existed and what the new
// one is. That is accepted: the page at the new path still runs its own access
// checks, and a URL is not a secret. The module does no authorization.
//
// # Chains
//
// Adding B -> C repoints every A -> B at C, so a lookup is always one hop, and
// adding a redirect to a path removes any redirect from it, since that path is
// live again. Every redirect carries the time it was recorded, so old ones can
// be expired later.
package redirect

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/infodancer/web/redirect/db"
)

//go:embed db/migrations/*.sql
var migrationsFS embed.FS

// migrationsTableName is this component's dedicated goose version table, so
// its history never collides with the host's own migrations or another
// component's in the same database.
const migrationsTableName = "redirect_goose_db_version"

// MaxPathLen is the longest path the module stores. Longer is no page anyone
// meant to link to.
const MaxPathLen = 2048

var (
	// ErrNotFound means no redirect is recorded for the path.
	ErrNotFound = errors.New("redirect: not found")
	// ErrInvalidPath means a path is not a clean absolute path on this site,
	// or a redirect would point a path at itself.
	ErrInvalidPath = errors.New("redirect: invalid path")
)

// Redirect is one recorded move.
type Redirect struct {
	From      string
	To        string
	CreatedAt time.Time
}

// Module is the runtime entry point. Construct with [New].
type Module struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// New constructs a Module from cfg, optionally running the embedded migrations.
func New(cfg Config) (*Module, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	m := &Module{pool: cfg.DB, q: db.New(cfg.DB)}
	if cfg.AutoMigrate {
		if err := m.Migrate(context.Background()); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// Migrate applies the embedded migrations. Safe to call repeatedly; goose
// tracks applied versions in redirect_goose_db_version.
func (m *Module) Migrate(ctx context.Context) error {
	sub, err := fs.Sub(migrationsFS, "db/migrations")
	if err != nil {
		return fmt.Errorf("redirect: migrate: %w", err)
	}
	sqldb := stdlib.OpenDBFromPool(m.pool)
	defer func() { _ = sqldb.Close() }()
	prov, err := goose.NewProvider(goose.DialectPostgres, sqldb, sub,
		goose.WithTableName(migrationsTableName),
		goose.WithLogger(goose.NopLogger()),
	)
	if err != nil {
		return fmt.Errorf("redirect: migrate: %w", err)
	}
	if _, err := prov.Up(ctx); err != nil {
		return fmt.Errorf("redirect: migrate: %w", err)
	}
	return nil
}

// Add records that the page at oldPath now lives at newPath. Any redirect
// that pointed at oldPath is repointed at newPath, any redirect from newPath
// is dropped (it is live again), and re-adding oldPath replaces its target
// and restamps it. Returns ErrInvalidPath if either path fails validation or
// they are equal.
func (m *Module) Add(ctx context.Context, oldPath, newPath string) error {
	if !validPath(oldPath) || !validPath(newPath) || oldPath == newPath {
		return ErrInvalidPath
	}
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("redirect: add: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := m.q.WithTx(tx)

	if err := q.DeleteRedirectFrom(ctx, newPath); err != nil {
		return fmt.Errorf("redirect: add: clear target: %w", err)
	}
	if err := q.RepointRedirectsTo(ctx, db.RepointRedirectsToParams{OldTarget: oldPath, NewTarget: newPath}); err != nil {
		return fmt.Errorf("redirect: add: collapse chains: %w", err)
	}
	if err := q.UpsertRedirect(ctx, db.UpsertRedirectParams{OldPath: oldPath, NewPath: newPath}); err != nil {
		return fmt.Errorf("redirect: add: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("redirect: add: commit: %w", err)
	}
	return nil
}

// Lookup returns the redirect recorded for path, which should be the request's
// escaped path ([net/url.URL.EscapedPath]). Returns ErrNotFound when there is
// none, including for a path that could never have been stored.
func (m *Module) Lookup(ctx context.Context, path string) (*Redirect, error) {
	if !validPath(path) {
		return nil, ErrNotFound
	}
	r, err := m.q.GetRedirect(ctx, path)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("redirect: lookup: %w", err)
	}
	return &Redirect{From: r.OldPath, To: r.NewPath, CreatedAt: r.CreatedAt.Time}, nil
}

// validPath reports whether p is a clean absolute path in escaped form: it
// starts with "/", holds only RFC 3986 path characters with well-formed
// percent escapes, and has no empty, "." or ".." segment (escaped dots
// included, since browsers resolve those too). A trailing "/" is allowed.
//
// Everything that could take a visitor off the site is outside that set: a
// leading "//" or "\" (which browsers read as the start of a host) is an empty
// segment or a forbidden byte, a scheme cannot come first because "/" does, and
// "?", "#", whitespace, controls and non-ASCII are all rejected.
func validPath(p string) bool {
	if p == "" || len(p) > MaxPathLen || p[0] != '/' {
		return false
	}
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case isUnreserved(c), isSubDelim(c), c == ':', c == '@', c == '/':
		case c == '%':
			if i+2 >= len(p) || !isHex(p[i+1]) || !isHex(p[i+2]) {
				return false
			}
			i += 2
		default:
			return false
		}
	}
	segs := strings.Split(p[1:], "/")
	for i, s := range segs {
		if s == "" && i != len(segs)-1 {
			return false
		}
		if d := strings.ReplaceAll(strings.ToLower(s), "%2e", "."); d == "." || d == ".." {
			return false
		}
	}
	return true
}

func isUnreserved(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

func isSubDelim(c byte) bool {
	return strings.IndexByte("!$&'()*+,;=", c) >= 0
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}
