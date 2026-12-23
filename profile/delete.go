package profile

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/profile/db"
)

// Deleter removes a user from profile, as one step of a deletion.Run. Their
// profile is deleted and its handle becomes free for someone else to claim.
//
// An uploaded avatar's image is held by the media module, not here. It stays in
// the host's media stores at its old URL.
type Deleter struct{}

// DeleteUser implements the account module's deletion.Deleter. id is the
// [User].Key the host's resolver returns.
func (Deleter) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	if err := id.Validate(); err != nil {
		return 0, fmt.Errorf("profile: delete user: %w", err)
	}
	n, err := db.New(tx).DeleteProfile(ctx, string(id))
	if err != nil {
		return 0, fmt.Errorf("profile: delete user: %w", err)
	}
	return n, nil
}
