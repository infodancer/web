package claim

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/claim/db"
)

// DeletedUser is what ConsumedBy and InvitedEmail read after the person who
// accepted an invitation has been deleted. It is not a valid email address, and
// no invitation waiting on an address can match it.
const DeletedUser = "deleted user"

// Deleter removes a user from claim, as one step of a deletion.Run.
//
// Invitations are an audit record and are kept: that something was claimed, and
// when, stays true. What identifies the user is cleared. CreatedBy becomes empty
// on invitations they issued. ConsumedBy and InvitedEmail become [DeletedUser]
// on invitations they accepted.
//
// It finds only invitations whose CreatedBy or ConsumedBy is exactly id, so the
// host must pass its user id for both. An invitation sent to the user's address
// that they never accepted is not found.
type Deleter struct{}

// DeleteUser implements the account module's deletion.Deleter.
func (Deleter) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	if err := id.Validate(); err != nil {
		return 0, fmt.Errorf("claim: delete user: %w", err)
	}
	n, err := db.New(tx).ForgetUser(ctx, db.ForgetUserParams{UserID: string(id), Placeholder: DeletedUser})
	if err != nil {
		return 0, fmt.Errorf("claim: delete user: %w", err)
	}
	return n, nil
}
