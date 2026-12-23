package claim_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
	"github.com/infodancer/web/claim"
)

func TestDeleteUser(t *testing.T) {
	ctx := context.Background()
	m, pool := newModule(t)
	issue := func(ref, by, email string) string {
		t.Helper()
		tok, _, err := m.Invite(ctx, claim.InviteParams{EntityType: "vendor", EntityRef: ref, Email: email, CreatedBy: by})
		require.NoError(t, err)
		return tok
	}
	accepted := issue("accepted", "2", "one@example.test")
	_, err := m.Consume(ctx, accepted, "1")
	require.NoError(t, err)
	issued := issue("issued", "1", "two@example.test")
	_, err = m.Consume(ctx, issued, "2")
	require.NoError(t, err)
	pending := issue("pending", "1", "three@example.test")
	issue("other", "11", "four@example.test")

	got, err := deletion.Run(ctx, pool, "1", []deletion.Step{{Name: "claim", Deleter: claim.Deleter{}}})
	require.NoError(t, err)
	require.EqualValues(t, 3, got[0].Rows)

	for _, want := range []struct{ ref, by, consumed, email string }{
		{"accepted", "2", claim.DeletedUser, claim.DeletedUser},
		{"issued", "", "2", "two@example.test"},
		{"pending", "", "", "three@example.test"},
		{"other", "11", "", "four@example.test"},
	} {
		h, err := m.History(ctx, "vendor", want.ref)
		require.NoError(t, err)
		require.Len(t, h, 1, want.ref)
		require.Equal(t, want.by, h[0].CreatedBy, want.ref)
		require.Equal(t, want.consumed, h[0].ConsumedBy, want.ref)
		require.Equal(t, want.email, h[0].InvitedEmail, want.ref)
	}
	h, err := m.History(ctx, "vendor", "accepted")
	require.NoError(t, err)
	require.NotNil(t, h[0].ConsumedAt, "that it was claimed is still on record")
	_, err = m.Consume(ctx, pending, "3")
	require.NoError(t, err, "an invitation they issued still works")

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := claim.Deleter{}.DeleteUser(ctx, tx, "")
		return err
	})
	require.ErrorIs(t, err, account.ErrInvalidUserID)
}
