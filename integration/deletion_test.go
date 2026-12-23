package integration

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
	"github.com/infodancer/web/apitoken"
	"github.com/infodancer/web/blog"
	"github.com/infodancer/web/blog/bloguser"
	"github.com/infodancer/web/claim"
	"github.com/infodancer/web/faq"
	"github.com/infodancer/web/media"
	"github.com/infodancer/web/notify"
	"github.com/infodancer/web/profile"
	"github.com/infodancer/web/profile/store"
	"github.com/infodancer/web/search"
)

// The user under test. Each value is distinctive, so finding one anywhere in the
// database afterwards means something was missed.
const (
	goneID    = "user-id-to-delete"
	goneName  = "Name To Delete"
	goneEmail = "delete.me@example.test"
	keptID    = "user-id-to-keep"
)

// TestDeleteUserEverywhere deletes one user from every component that holds
// users, then reads every column of every table looking for them.
func TestDeleteUserEverywhere(t *testing.T) {
	ctx := context.Background()
	pool := newTestPool(t)
	populate(t, pool)

	before := findUser(t, pool)
	for _, table := range []string{
		"profile_profiles", "apitoken_tokens", "claim_invitations", "faq_users", "blog_authors",
		"notify_events", "notify_user_notifications", "notify_admin_cursors", "host_users",
		"search_documents", "media_objects",
	} {
		if !strings.Contains(strings.Join(before, "\n"), table+".") {
			t.Errorf("the setup put nothing about the user in %s, so this test does not cover it", table)
		}
	}

	hostRow := deletion.Func(func(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
		tag, err := tx.Exec(ctx, `DELETE FROM host_users WHERE id = $1`, string(id))
		return tag.RowsAffected(), err
	})
	steps := []deletion.Step{
		{Name: "apitoken", Deleter: apitoken.Deleter{}},
		{Name: "profile", Deleter: profile.Deleter{}},
		{Name: "claim", Deleter: claim.Deleter{}},
		{Name: "faq", Deleter: faq.Deleter{}},
		{Name: "blog", Deleter: blog.Deleter{}},
		{Name: "notify", Deleter: notify.Deleter{}},
		{Name: "search", Deleter: search.Deleter{Source: "site", SourceName: "profiles"}},
		// After profile, so the user's own avatar link no longer counts.
		{Name: "media", Deleter: media.Deleter{Category: "avatar", InUse: avatarInUse}},
		{Name: "users", Deleter: hostRow},
	}

	// A failure in the last step undoes all the others.
	broken := append(steps[:len(steps)-1:len(steps)-1], deletion.Step{Name: "users", Deleter: deletion.Func(
		func(context.Context, pgx.Tx, account.UserID) (int64, error) { return 0, fmt.Errorf("refused") })})
	if _, err := deletion.Run(ctx, pool, goneID, broken); err == nil {
		t.Fatal("a failing step did not fail the run")
	}
	if after := findUser(t, pool); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("a failed deletion changed something:\nbefore %v\nafter  %v", before, after)
	}

	results, err := deletion.Run(ctx, pool, goneID, steps)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Rows == 0 {
			t.Errorf("%s removed nothing", r.Name)
		}
	}
	if left := findUser(t, pool); len(left) > 0 {
		t.Errorf("the user is still in the database:\n%s", strings.Join(left, "\n"))
	}

	// What other people rely on is still there.
	for query, want := range map[string]int{
		`SELECT count(*) FROM media_blobs`:                                 0,
		`SELECT count(*) FROM host_users`:                                  1,
		`SELECT count(*) FROM profile_profiles`:                            1,
		`SELECT count(*) FROM faq_questions`:                               1,
		`SELECT count(*) FROM faq_answers`:                                 1,
		`SELECT count(*) FROM blog_posts WHERE status = 'published'`:       1,
		`SELECT count(*) FROM claim_invitations WHERE consumed_at NOTNULL`: 1,
		`SELECT count(*) FROM notify_user_notifications`:                   1,
	} {
		var n int
		if err := pool.QueryRow(ctx, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%s = %d, want %d", query, n, want)
		}
	}
}

// avatarInUse is what a host supplies: does anyone's profile show this image?
func avatarInUse(ctx context.Context, tx pgx.Tx, hash string) (used bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM profile_profiles WHERE position($1 in avatar_url) > 0)`, hash).Scan(&used)
	return used, err
}

func populate(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	mustExec(t, pool, `CREATE TABLE host_users (id text PRIMARY KEY, email text)`)
	mustExec(t, pool, fmt.Sprintf(`INSERT INTO host_users VALUES ('%s','%s'), ('%s','k@example.test')`, goneID, goneEmail, keptID))

	profiles, err := profile.New(profile.Config{DB: pool, AutoMigrate: true, Resolver: profile.ResolverFunc(
		func(context.Context, *http.Request) (*profile.User, error) { return nil, nil })})
	must(err)
	for id, name := range map[string]string{goneID: goneName, keptID: "Kept"} {
		_, err := profiles.Store().Upsert(ctx, store.UpsertParams{UserKey: id, DisplayName: name})
		must(err)
	}

	must(media.Migrate(ctx, pool))
	objects := media.NewStore(pool)
	must(media.NewPostgresBlobStore(pool).Put(ctx, "avatar", "face", "image/png", []byte("face")))
	must(objects.Put(ctx, media.ObjectMeta{Category: "avatar", Hash: "face", ContentType: "image/png", Subject: goneID, CreatedAt: time.Now()}))
	must(profiles.Store().SetAvatarURL(ctx, goneID, "/media/avatar/face.png"))

	index, err := search.New(search.Config{DB: pool, IndexerDB: pool, AutoMigrate: true})
	must(err)
	_, err = index.Index(ctx, search.IngestDocument{Source: "site", SourceName: "profiles", ExternalID: goneID, URL: "/p", Title: goneName, Body: "bio"})
	must(err)

	tokens, err := apitoken.New(apitoken.Config{DB: pool, AutoMigrate: true, Prefix: "tst_", Scopes: []apitoken.Scope{{Name: "read"}}})
	must(err)
	_, _, err = tokens.Mint(ctx, goneID, "laptop", []string{"read"})
	must(err)

	claims, err := claim.New(claim.Config{DB: pool, AutoMigrate: true})
	must(err)
	token, _, err := claims.Invite(ctx, claim.InviteParams{EntityType: "vendor", EntityRef: "shop", Email: goneEmail, CreatedBy: keptID})
	must(err)
	_, err = claims.Consume(ctx, token, goneID)
	must(err)

	_, err = faq.New(faq.Config{DB: pool, AutoMigrate: true, Resolver: faq.UserResolverFunc(
		func(context.Context, *http.Request) (*faq.User, error) { return nil, nil })})
	must(err)
	mustExec(t, pool, fmt.Sprintf(`INSERT INTO faq_users (user_id, display_name) VALUES ('%s','%s'), ('%s','Kept')`, goneID, goneName, keptID))
	mustExec(t, pool, `INSERT INTO faq_questions (title, body_md, body_html, author_user_id) VALUES ('q','b','b',1)`)
	mustExec(t, pool, `INSERT INTO faq_answers (question_id, body_md, body_html, author_user_id) VALUES (1,'b','b',2)`)

	posts, err := blog.New(blog.Config{DB: pool, Resolver: bloguser.ResolverFunc(
		func(context.Context, *http.Request) (*bloguser.User, error) { return nil, nil })})
	must(err)
	must(posts.Migrate(ctx))
	mustExec(t, pool, fmt.Sprintf(`INSERT INTO blog_authors (user_key, slug, display_name) VALUES ('%s','gone','%s')`, goneID, goneName))
	mustExec(t, pool, fmt.Sprintf(`INSERT INTO blog_posts (slug, title, body_md, body_html, author_key, status) VALUES
		('p','p','b','b','%[1]s','published'), ('d','d','by %[2]s','b','%[1]s','draft')`, goneID, goneName))

	must(notify.Migrate(ctx, pool))
	events := notify.NewStore(pool)
	gone := &notify.Identity{UserID: goneID, Label: goneEmail}
	for _, ev := range []notify.Event{
		{Title: "New account: " + goneName, Actor: gone, Payload: map[string]any{"email": goneEmail}},
		{Title: "About " + goneName, Subject: gone, Recipients: []notify.Identity{{UserID: keptID}}},
		{Title: "Something else", Recipients: []notify.Identity{{UserID: goneID}, {UserID: keptID}}},
	} {
		ev.Type, ev.Source = "test", "test"
		_, err := events.Insert(ctx, ev)
		must(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO notify_admin_cursors (user_id) VALUES ($1)`, goneID)
	must(err)
}

// findUser searches every table in the database, whole rows as text, for the
// user's id, name or email address, and returns "table.: row" for each match.
func findUser(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	ctx := context.Background()
	rows, err := pool.Query(ctx, `SELECT quote_ident(table_name) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, table := range tables {
		rows, err := pool.Query(ctx, `SELECT r FROM (SELECT x::text AS r FROM `+table+` x) y
			WHERE position($1 in r) > 0 OR position($2 in r) > 0 OR position($3 in r) > 0`, goneID, goneName, goneEmail)
		if err != nil {
			t.Fatal(err)
		}
		hits, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			found = append(found, table+".: "+h)
		}
	}
	sort.Strings(found)
	return found
}
