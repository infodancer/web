package apitoken

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/apitoken/db"
)

// Deleter removes a user from apitoken, as one step of a deletion.Run. Every
// token they hold is deleted, revoked ones included, and stops working when the
// deletion commits.
type Deleter struct{}

// DeleteUser implements the account module's deletion.Deleter. id is the user
// key the tokens were minted for.
func (Deleter) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	if err := id.Validate(); err != nil {
		return 0, fmt.Errorf("apitoken: delete user: %w", err)
	}
	n, err := db.New(tx).DeleteTokensForUser(ctx, string(id))
	if err != nil {
		return 0, fmt.Errorf("apitoken: delete user: %w", err)
	}
	return n, nil
}
