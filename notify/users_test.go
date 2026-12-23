package notify

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
)

var _ deletion.Deleter = Deleter{}

func count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, testPool.QueryRow(context.Background(), query, args...).Scan(&n))
	return n
}

func TestInvalidUserIDs(t *testing.T) {
	s := freshStore(t)
	ctx := context.Background()
	for _, bad := range []account.UserID{"", " 1", "1\n"} {
		_, err := s.UserFeed(ctx, bad, UserFilter{})
		require.ErrorIs(t, err, account.ErrInvalidUserID, "UserFeed %q", bad)
		_, err = s.UserUnreadCount(ctx, bad)
		require.ErrorIs(t, err, account.ErrInvalidUserID, "UserUnreadCount %q", bad)
		_, err = s.AdminUnreadCount(ctx, bad)
		require.ErrorIs(t, err, account.ErrInvalidUserID, "AdminUnreadCount %q", bad)
		require.ErrorIs(t, s.AdminMarkSeen(ctx, bad, time.Time{}), account.ErrInvalidUserID)
		require.ErrorIs(t, s.MarkRead(ctx, bad, 1), account.ErrInvalidUserID)
		require.ErrorIs(t, s.Dismiss(ctx, bad, 1), account.ErrInvalidUserID)
	}
	for name, ev := range map[string]Event{
		"actor":     {Actor: &Identity{UserID: "1 "}},
		"subject":   {Subject: &Identity{UserID: " 1"}},
		"recipient": {Recipients: []Identity{{UserID: "2"}, {UserID: "1 "}}},
	} {
		ev.Type, ev.Source, ev.Title = "t", "s", "x"
		_, err := s.Insert(ctx, ev)
		require.ErrorIs(t, err, ErrInvalidIdentity, name)
		require.ErrorIs(t, err, account.ErrInvalidUserID, name)
	}
	require.Zero(t, count(t, `SELECT count(*) FROM notify_events`))
}

func TestActorWithoutAccount(t *testing.T) {
	s := freshStore(t)
	insertSpaced(t, s, Event{Type: "t", Source: "s", Title: "x", Actor: &Identity{Label: "nightly import"}})
	feed, err := s.AdminFeed(context.Background(), Filter{})
	require.NoError(t, err)
	require.Equal(t, &Identity{Label: "nightly import"}, feed[0].Actor)
}

// Normalizing must not write into the caller's recipient slice.
func TestInsertLeavesRecipientsAlone(t *testing.T) {
	s := freshStore(t)
	backing := []Identity{{UserID: "1"}, {UserID: "keep"}}
	ev := userEvent("x", backing[:1]...)
	ev.Actor = &Identity{UserID: "9"}
	insertSpaced(t, s, ev)
	require.Equal(t, account.UserID("keep"), backing[1].UserID)
}

func TestDeleteUser(t *testing.T) {
	s := freshStore(t)
	ctx := context.Background()
	by := func(ev Event, id account.UserID) Event { ev.Actor = &Identity{UserID: id, Label: "l"}; return ev }
	about := userEvent("about 1", player("2"))
	about.Subject = &Identity{UserID: "1"}
	insertSpaced(t, s,
		by(userEvent("by 1", player("1"), player("2")), "1"),
		about,
		by(userEvent("by 2", player("1"), player("2")), "2"),
		by(userEvent("by 11", player("11")), "11"),
	)
	require.NoError(t, s.AdminMarkSeen(ctx, "1", time.Now()))
	require.NoError(t, s.AdminMarkSeen(ctx, "11", time.Now()))

	steps := []deletion.Step{{Name: "notify", Deleter: Deleter{}}}
	// 4 deliveries (two of "by 1", one of "about 1", user 1's of "by 2"),
	// 2 events and 1 read position.
	want := []deletion.Result{{Name: "notify", Rows: 7}}
	got, err := deletion.Preview(ctx, testPool, "1", steps)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, 4, count(t, `SELECT count(*) FROM notify_events`))

	got, err = deletion.Run(ctx, testPool, "1", steps)
	require.NoError(t, err)
	require.Equal(t, want, got)

	feed, err := s.UserFeed(ctx, "2", UserFilter{})
	require.NoError(t, err)
	require.Len(t, feed, 1)
	require.Equal(t, "by 2", feed[0].Title)
	feed, err = s.UserFeed(ctx, "11", UserFilter{})
	require.NoError(t, err)
	require.Len(t, feed, 1)
	require.Equal(t, 1, count(t, `SELECT count(*) FROM notify_admin_cursors WHERE user_id = '11'`))
	require.Zero(t, count(t, `SELECT count(*) FROM notify_admin_cursors WHERE user_id = '1'`))

	got, err = deletion.Run(ctx, testPool, "1", steps)
	require.NoError(t, err)
	require.Zero(t, got[0].Rows)

	err = pgx.BeginFunc(ctx, testPool, func(tx pgx.Tx) error {
		_, err := Deleter{}.DeleteUser(ctx, tx, "")
		return err
	})
	require.ErrorIs(t, err, account.ErrInvalidUserID)
}

func TestAdoptLegacyUsers(t *testing.T) {
	s := freshStore(t)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		_, err := testPool.Exec(ctx, q, args...)
		require.NoError(t, err)
	}
	for _, title := range []string{"one", "two", "three"} {
		exec(`INSERT INTO notify_events (source, type, title, audience, actor_issuer, actor_subject, actor_label, subject_issuer, subject_subject)
		      VALUES ('s','t',$1,'user','https://old','sub-1','Ada','site','user:2')`, title)
	}
	// Event 1 reached user 1 under two names. Only the second was read.
	exec(`INSERT INTO notify_user_notifications (event_id, recipient_issuer, recipient_subject, read_at, dismissed_at) VALUES
	      (1,'site','user:1',NULL,NULL), (1,'https://old','sub-1','2026-01-01',NULL),
	      (2,'site','user:1','2026-01-02',NULL), (3,'site','user:1',NULL,'2026-01-03'),
	      (1,'site','user:2',NULL,NULL), (1,'site','user:3',NULL,NULL), (2,'other','user:1',NULL,NULL)`)
	exec(`INSERT INTO notify_admin_read_cursor (issuer, subject, last_seen_at) VALUES
	      ('https://old','sub-1','2026-02-02'), ('https://new','sub-9','2026-02-01'), ('https://x','y','2026-02-01')`)

	ids := []account.LegacyIdentity{
		{Issuer: "site", Subject: "user:1", UserID: "1"},
		{Issuer: "https://old", Subject: "sub-1", UserID: "1"},
		{Issuer: "https://new", Subject: "sub-9", UserID: "1"},
		{Issuer: "site", Subject: "user:2", UserID: "2"},
	}
	_, _, err := AdoptLegacyUsers(ctx, testPool, append(ids, account.LegacyIdentity{Issuer: "site", Subject: "user:1", UserID: "2"}))
	require.Error(t, err, "a pair that names two users")
	require.Zero(t, count(t, `SELECT count(*) FROM notify_user_notifications WHERE user_id IS NOT NULL`))

	moved, unmatched, err := AdoptLegacyUsers(ctx, testPool, ids)
	require.NoError(t, err)
	require.EqualValues(t, 13, moved)    // 5 deliveries, 3 actors, 3 subjects, 2 read positions
	require.EqualValues(t, 3, unmatched) // site user:3, other user:1, and one read position

	feed, err := s.UserFeed(ctx, "1", UserFilter{})
	require.NoError(t, err)
	require.Len(t, feed, 2, "event 3 was dismissed")
	for _, n := range feed {
		require.NotNil(t, n.ReadAt, "%s was read", n.Title)
		require.Equal(t, &Identity{UserID: "1", Label: "Ada"}, n.Actor)
		require.Equal(t, &Identity{UserID: "2"}, n.Subject)
	}
	feed, err = s.UserFeed(ctx, "2", UserFilter{})
	require.NoError(t, err)
	require.Len(t, feed, 1)
	require.Equal(t, 1, count(t, `SELECT count(*) FROM notify_admin_cursors WHERE user_id='1' AND last_seen_at='2026-02-02'`))

	moved, unmatched, err = AdoptLegacyUsers(ctx, testPool, ids)
	require.NoError(t, err)
	require.Zero(t, moved)
	require.EqualValues(t, 3, unmatched)
}
