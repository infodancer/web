package media

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
)

func TestDeleter(t *testing.T) {
	st, blobs := fresh(t)
	ctx := context.Background()
	image := func(category, hash, subject string, thumbs ...string) {
		t.Helper()
		require.NoError(t, blobs.Put(ctx, category, hash, "image/png", []byte(hash)))
		require.NoError(t, st.Put(ctx, ObjectMeta{Category: category, Hash: hash, ContentType: "image/png", Subject: subject, CreatedAt: time.Now()}))
		for _, th := range thumbs {
			require.NoError(t, blobs.Put(ctx, category, th, "image/png", []byte(th)))
			require.NoError(t, st.PutVariant(ctx, Variant{Category: category, ParentHash: hash, Name: th, Hash: th, ContentType: "image/png", CreatedAt: time.Now()}))
		}
	}
	image("avatar", "mine", "1", "minethumb", "samethumb")
	image("avatar", "borrowed", "1", "borrowedthumb")
	image("avatar", "other", "11", "samethumb")
	image("campaign", "seven", "1", "seventhumb") // subject is campaign 1, not user 1

	inUse := func(_ context.Context, _ pgx.Tx, hash string) (bool, error) { return hash == "borrowed", nil }
	steps := func(d Deleter) []deletion.Step { return []deletion.Step{{Name: "media", Deleter: d}} }
	d := Deleter{Category: "avatar", InUse: inUse}

	got, err := deletion.Preview(ctx, testPool, "1", steps(d))
	require.NoError(t, err)
	require.EqualValues(t, 2, got[0].Rows)
	_, ok, err := st.Lookup(ctx, "avatar", "mine")
	require.NoError(t, err)
	require.True(t, ok)

	_, err = deletion.Run(ctx, testPool, "1", steps(d))
	require.NoError(t, err)
	for _, c := range []struct {
		category, hash string
		kept           bool
	}{
		{"avatar", "mine", false}, {"avatar", "minethumb", false},
		{"avatar", "samethumb", true}, {"avatar", "other", true},
		{"avatar", "borrowed", true}, {"avatar", "borrowedthumb", true},
		{"campaign", "seven", true}, {"campaign", "seventhumb", true},
	} {
		has, err := blobs.Has(ctx, c.category, c.hash)
		require.NoError(t, err)
		require.Equal(t, c.kept, has, "%s/%s", c.category, c.hash)
	}
	_, ok, err = st.Lookup(ctx, "avatar", "mine")
	require.NoError(t, err)
	require.False(t, ok)
	kept, ok, err := st.Lookup(ctx, "avatar", "borrowed")
	require.NoError(t, err)
	require.True(t, ok)
	require.Empty(t, kept.Subject)
	left, err := st.ListVariants(ctx, "avatar", "mine")
	require.NoError(t, err)
	require.Empty(t, left)
}

func TestDeleterRefuses(t *testing.T) {
	st, _ := fresh(t)
	ctx := context.Background()
	require.NoError(t, st.Put(ctx, ObjectMeta{Category: "avatar", Hash: "nobytes", ContentType: "image/png", Subject: "1", CreatedAt: time.Now()}))
	unused := func(context.Context, pgx.Tx, string) (bool, error) { return false, nil }
	boom := errors.New("boom")
	run := func(d Deleter, id account.UserID) error {
		return pgx.BeginFunc(ctx, testPool, func(tx pgx.Tx) error { _, err := d.DeleteUser(ctx, tx, id); return err })
	}
	require.ErrorIs(t, run(Deleter{Category: "avatar", InUse: unused}, "1"), ErrBlobElsewhere)
	require.ErrorIs(t, run(Deleter{Category: "avatar", InUse: unused}, ""), account.ErrInvalidUserID)
	require.ErrorIs(t, run(Deleter{Category: "avatar", InUse: func(context.Context, pgx.Tx, string) (bool, error) { return false, boom }}, "1"), boom)
	require.Error(t, run(Deleter{Category: "avatar"}, "2"), "no InUse")
	require.Error(t, run(Deleter{InUse: unused}, "2"), "no Category")
	_, ok, err := st.Lookup(ctx, "avatar", "nobytes")
	require.NoError(t, err)
	require.True(t, ok)
}
