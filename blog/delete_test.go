package blog_test

import (
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
	"github.com/infodancer/web/blog"
	"github.com/infodancer/web/blog/bloguser"
	"github.com/infodancer/web/pgtest"
)

func TestDeleteUser(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t)
	var viewer *bloguser.User
	m, err := blog.New(blog.Config{
		DB: pool, BasePath: "/blog", SiteName: "S", BaseURL: "https://blog.example",
		Resolver: bloguser.ResolverFunc(func(context.Context, *http.Request) (*bloguser.User, error) { return viewer, nil }),
		AuthorCard: func(_ context.Context, key string) (template.HTML, error) {
			if key == "" {
				t.Error("AuthorCard was asked for the deleted author")
			}
			return "", http.ErrNoLocation
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	// User 11 already has the slug the shared author would like.
	if _, err := pool.Exec(ctx, `
		INSERT INTO blog_authors (user_key, slug, display_name) VALUES
			('1','ada','Ada Lovelace'), ('2','brook','Brook'), ('11','deleted-user','Joker'), ('3','cass','Cass');
		INSERT INTO blog_posts (slug, title, body_md, body_html, author_key, status, published_at, deleted_at) VALUES
			('pub','P','b','b','1','published',now(),NULL), ('arch','A','b','b','1','archived',now(),NULL),
			('draft','D','b','b','1','draft',NULL,NULL),    ('binned','B','b','b','1','published',now(),now()),
			('pub2','P2','b','b','2','published',now(),NULL), ('eleven','E','b','b','11','draft',NULL,NULL),
			('cassdraft','C','b','b','3','draft',NULL,NULL)`); err != nil {
		t.Fatal(err)
	}
	num := func(q string) (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		m.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	steps := []deletion.Step{{Name: "blog", Deleter: blog.Deleter{}}}

	// Someone with nothing published leaves no shared author behind.
	got, err := deletion.Run(ctx, pool, "3", steps)
	if err != nil || got[0].Rows != 2 {
		t.Fatalf("delete user 3 = %v, %v; want 2 rows", got, err)
	}
	if n := num(`SELECT count(*) FROM blog_authors WHERE user_key = ''`); n != 0 {
		t.Errorf("shared author created with no posts to hold")
	}

	got, err = deletion.Preview(ctx, pool, "1", steps)
	if err != nil || got[0].Rows != 5 || num(`SELECT count(*) FROM blog_posts WHERE author_key = '1'`) != 4 {
		t.Fatalf("preview = %v, %v; want 5 rows and nothing changed", got, err)
	}
	// 2 deleted posts, 2 moved, 1 author.
	got, err = deletion.Run(ctx, pool, "1", steps)
	if err != nil || got[0].Rows != 5 {
		t.Fatalf("delete user 1 = %v, %v; want 5 rows", got, err)
	}
	for q, want := range map[string]int{
		`SELECT count(*) FROM blog_authors WHERE user_key = '1' OR display_name LIKE 'Ada%'`: 0,
		`SELECT count(*) FROM blog_authors WHERE user_key = '' AND slug = 'deleted-user-2'`:  1,
		`SELECT count(*) FROM blog_posts WHERE author_key = '' AND slug IN ('pub','arch')`:   2,
		`SELECT count(*) FROM blog_posts WHERE slug IN ('draft','binned')`:                   0,
		`SELECT count(*) FROM blog_posts WHERE author_key IN ('2','11')`:                     2,
	} {
		if n := num(q); n != want {
			t.Errorf("%s = %d, want %d", q, n, want)
		}
	}
	if rec := get("/p/pub"); rec.Code != http.StatusOK {
		t.Errorf("published post: status %d", rec.Code)
	}
	if rec := get("/authors/deleted-user-2"); rec.Code != http.StatusOK {
		t.Errorf("shared author page: status %d", rec.Code)
	}
	// A resolver that forgets the key must not own every orphaned post.
	viewer = &bloguser.User{Author: true}
	if rec := get("/p/arch"); rec.Code != http.StatusNotFound {
		t.Errorf("archived post for a user with no key: status %d, want 404", rec.Code)
	}

	// A second deletion shares the same author.
	if _, err := deletion.Run(ctx, pool, "2", steps); err != nil {
		t.Fatal(err)
	}
	if n := num(`SELECT count(*) FROM blog_posts WHERE author_key = ''`); n != 3 {
		t.Errorf("posts under the shared author = %d, want 3", n)
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := blog.Deleter{}.DeleteUser(ctx, tx, "")
		return err
	})
	if !errors.Is(err, account.ErrInvalidUserID) {
		t.Errorf("empty id, which is the shared author's key: err = %v", err)
	}
}
