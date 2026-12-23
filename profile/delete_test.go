package profile_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
	"github.com/infodancer/web/profile"
	"github.com/infodancer/web/profile/profileuser"
	"github.com/infodancer/web/profile/store"
)

func TestDeleteUser(t *testing.T) {
	ctx := context.Background()
	pool := newPool(t)
	m, err := profile.New(profile.Config{DB: pool, Resolver: resolver{&profileuser.User{Key: "1"}}, AutoMigrate: true})
	require.NoError(t, err)
	for _, k := range []string{"1", "11"} {
		_, err := m.Store().Upsert(ctx, store.UpsertParams{UserKey: k, DisplayName: "n", IsPublic: true})
		require.NoError(t, err)
	}
	require.NoError(t, m.Store().ClaimHandle(ctx, "1", "ada"))

	steps := []deletion.Step{{Name: "profile", Deleter: profile.Deleter{}}}
	_, err = deletion.Preview(ctx, pool, "1", steps)
	require.NoError(t, err)
	_, err = m.Store().Get(ctx, "1")
	require.NoError(t, err)

	got, err := deletion.Run(ctx, pool, "1", steps)
	require.NoError(t, err)
	require.EqualValues(t, 1, got[0].Rows)
	_, err = m.Store().Get(ctx, "1")
	require.ErrorIs(t, err, store.ErrNotFound)
	require.NoError(t, m.Store().ClaimHandle(ctx, "11", "ada"), "the handle is free again")

	got, err = deletion.Run(ctx, pool, "1", steps)
	require.NoError(t, err)
	require.Zero(t, got[0].Rows)
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := profile.Deleter{}.DeleteUser(ctx, tx, "")
		return err
	})
	require.ErrorIs(t, err, account.ErrInvalidUserID)
}
