package apitoken_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
	"github.com/infodancer/web/apitoken"
)

func TestDeleteUser(t *testing.T) {
	ctx := context.Background()
	m, pool := newModule(t)
	scope := []string{testScopes[0].Name}
	plain, _, err := m.Mint(ctx, "1", "a", scope)
	require.NoError(t, err)
	_, second, err := m.Mint(ctx, "1", "b", scope)
	require.NoError(t, err)
	require.NoError(t, m.Revoke(ctx, "1", second.ID))
	other, _, err := m.Mint(ctx, "11", "c", scope)
	require.NoError(t, err)

	steps := []deletion.Step{{Name: "apitoken", Deleter: apitoken.Deleter{}}}
	_, err = deletion.Preview(ctx, pool, "1", steps)
	require.NoError(t, err)
	_, err = m.Authenticate(ctx, plain)
	require.NoError(t, err, "a preview leaves the token working")

	got, err := deletion.Run(ctx, pool, "1", steps)
	require.NoError(t, err)
	require.EqualValues(t, 2, got[0].Rows)
	_, err = m.Authenticate(ctx, plain)
	require.Error(t, err)
	_, err = m.Authenticate(ctx, other)
	require.NoError(t, err)

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := apitoken.Deleter{}.DeleteUser(ctx, tx, " 11")
		return err
	})
	require.ErrorIs(t, err, account.ErrInvalidUserID)
}
