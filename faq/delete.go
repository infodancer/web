package faq

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/faq/store"
)

// Deleter removes a user from faq, as one step of a deletion.Run.
//
// Their name, id and votes are deleted. Their questions, answers and comments
// stay, because other people's answers and accepted answers hang off them, and
// show "deleted user" as the author. What a post's own text says about its
// author is not changed.
//
// A user recorded before v0.2 that [AdoptLegacyUsers] has not converted is not
// found.
type Deleter struct{}

// DeleteUser implements the account module's deletion.Deleter.
func (Deleter) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	if err := id.Validate(); err != nil {
		return 0, fmt.Errorf("faq: delete user: %w", err)
	}
	q := store.New(tx)
	u, err := q.GetUserByUserID(ctx, string(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("faq: delete user: %w", err)
	}
	posts, err := reassign(ctx, q, u.ID, nil)
	if err != nil {
		return 0, fmt.Errorf("faq: delete user: %w", err)
	}
	rest, err := removeUser(ctx, q, u.ID)
	if err != nil {
		return 0, fmt.Errorf("faq: delete user: %w", err)
	}
	return posts + rest, nil
}
