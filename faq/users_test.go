package faq_test

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
	"github.com/infodancer/web/faq"
	"github.com/infodancer/web/pgtest"
)

var _ deletion.Deleter = faq.Deleter{}

func hash(login string) []byte { h := sha256.Sum256([]byte(login)); return h[:] }

func setup(t *testing.T) (*faq.Module, *pgxpool.Pool, func(string, ...any), func(string, ...any) int) {
	t.Helper()
	pool := pgtest.Pool(t)
	m, err := faq.New(faq.Config{DB: pool, AutoMigrate: true, Resolver: faq.UserResolverFunc(
		func(context.Context, *http.Request) (*faq.User, error) { return nil, nil })})
	require.NoError(t, err)
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := pool.Exec(context.Background(), q, args...)
		require.NoError(t, err, q)
	}
	num := func(q string, args ...any) (n int) {
		t.Helper()
		require.NoError(t, pool.QueryRow(context.Background(), q, args...).Scan(&n), q)
		return n
	}
	return m, pool, exec, num
}

func TestDeleteUser(t *testing.T) {
	m, pool, exec, num := setup(t)
	ctx := context.Background()
	exec(`INSERT INTO faq_users (user_id, display_name) VALUES ('1','Ada Lovelace'), ('2','Brook'), ('11','Cass')`)
	exec(`INSERT INTO faq_questions (title, body_md, body_html, author_user_id, last_editor_user_id, closed_by_user_id) VALUES
	      ('Ada asks','b','b',1,1,NULL), ('Brook asks','b','b',2,1,NULL), ('Cass asks','b','b',3,2,1)`)
	exec(`INSERT INTO faq_answers (question_id, body_md, body_html, author_user_id, last_editor_user_id) VALUES (1,'b','b',2,NULL), (2,'b','b',1,1), (2,'b','b',3,NULL)`)
	exec(`UPDATE faq_questions SET accepted_answer_id = 2 WHERE id = 2`)
	exec(`INSERT INTO faq_comments (question_id, body_md, body_html, author_user_id) VALUES (1,'b','b',1), (1,'b','b',2)`)
	exec(`INSERT INTO faq_votes (answer_id, user_id, value) VALUES (1,1,'up'), (1,3,'up'), (3,1,'down'), (2,2,'up')`)

	steps := []deletion.Step{{Name: "faq", Deleter: faq.Deleter{}}}
	// 3 questions, 1 answer, 1 comment, 2 votes, 1 user.
	want := []deletion.Result{{Name: "faq", Rows: 8}}
	got, err := deletion.Preview(ctx, pool, "1", steps)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, 3, num(`SELECT count(*) FROM faq_users`))

	got, err = deletion.Run(ctx, pool, "1", steps)
	require.NoError(t, err)
	require.Equal(t, want, got)

	require.Zero(t, num(`SELECT count(*) FROM faq_users WHERE user_id = '1'`))
	require.Equal(t, 1, num(`SELECT local_score FROM faq_answers WHERE id = 1`), "score without the deleted vote")
	require.Equal(t, 0, num(`SELECT local_score FROM faq_answers WHERE id = 3`))
	require.Equal(t, 1, num(`SELECT local_score FROM faq_answers WHERE id = 2`), "votes for their answer stay")
	require.Equal(t, 1, num(`SELECT count(*) FROM faq_questions WHERE id = 2 AND author_user_id = 2 AND last_editor_user_id IS NULL AND accepted_answer_id = 2`))
	require.Equal(t, 1, num(`SELECT count(*) FROM faq_questions WHERE id = 3 AND author_user_id = 3 AND last_editor_user_id = 2 AND closed_by_user_id IS NULL`))

	rec := httptest.NewRecorder()
	m.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/q/1/ada-asks", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "deleted user")
	require.Contains(t, rec.Body.String(), "Brook")
	require.NotContains(t, rec.Body.String(), "Lovelace")

	got, err = deletion.Run(ctx, pool, "1", steps)
	require.NoError(t, err)
	require.Zero(t, got[0].Rows)
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := faq.Deleter{}.DeleteUser(ctx, tx, " 2")
		return err
	})
	require.ErrorIs(t, err, account.ErrInvalidUserID)
}

func TestAdoptLegacyUsers(t *testing.T) {
	_, pool, exec, num := setup(t)
	ctx := context.Background()
	exec(`INSERT INTO faq_users (sub_hash, display_name) VALUES ($1,'Ada old'), ($2,'Ada new'), ($3,'Brook'), ($4,'Stranger')`,
		hash("https://old:a"), hash("https://new:z"), hash("https://new:b"), hash("https://new:x"))
	exec(`INSERT INTO faq_questions (title, body_md, body_html, author_user_id) VALUES ('q','b','b',1), ('r','b','b',2)`)
	exec(`INSERT INTO faq_answers (question_id, body_md, body_html, author_user_id) VALUES (1,'b','b',1), (1,'b','b',3), (1,'b','b',4)`)
	// As two people Ada voted twice on answer 2, and once on her own answer 1.
	exec(`INSERT INTO faq_votes (answer_id, user_id, value) VALUES (2,1,'up'), (2,2,'up'), (1,2,'up'), (3,1,'up')`)

	ids := []account.LegacyIdentity{
		{Issuer: "https://new", Subject: "z", UserID: "1"},
		{Issuer: "https://old", Subject: "a", UserID: "1"},
		{Issuer: "https://new", Subject: "b", UserID: "2"},
		{Issuer: "https://new", Subject: "never posted", UserID: "3"},
	}
	_, _, err := faq.AdoptLegacyUsers(ctx, pool, append(ids, account.LegacyIdentity{Issuer: "https://new", Subject: "b", UserID: "1"}))
	require.Error(t, err, "a login that names two users")
	require.Zero(t, num(`SELECT count(*) FROM faq_users WHERE user_id IS NOT NULL`))

	moved, unmatched, err := faq.AdoptLegacyUsers(ctx, pool, ids)
	require.NoError(t, err)
	require.EqualValues(t, 3, moved)
	require.EqualValues(t, 1, unmatched)
	require.Equal(t, 3, num(`SELECT count(*) FROM faq_users`))
	ada := num(`SELECT id FROM faq_users WHERE user_id = '1' AND sub_hash IS NULL`)
	require.Equal(t, 2, num(`SELECT count(*) FROM faq_questions WHERE author_user_id = $1`, ada))
	require.Equal(t, 1, num(`SELECT count(*) FROM faq_answers WHERE author_user_id = $1`, ada))
	require.Equal(t, 0, num(`SELECT local_score FROM faq_answers WHERE id = 1`), "no vote on her own answer")
	require.Equal(t, 1, num(`SELECT local_score FROM faq_answers WHERE id = 2`), "one vote, not two")
	require.Equal(t, 1, num(`SELECT local_score FROM faq_answers WHERE id = 3`), "the old login's vote is kept")
	require.Equal(t, 1, num(`SELECT count(*) FROM faq_votes WHERE answer_id = 3 AND user_id = $1`, ada))

	moved, unmatched, err = faq.AdoptLegacyUsers(ctx, pool, ids)
	require.NoError(t, err)
	require.Zero(t, moved)
	require.EqualValues(t, 1, unmatched)
}
