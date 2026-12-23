package notify

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/notify/db"
)

// Deleter removes a user from notify, as one step of a deletion.Run.
//
// It deletes what was delivered to them and their admin read position. It also
// deletes every event they caused or that is about them, from everyone's feed.
// An event's title and payload are free text the host wrote, and may name the
// person or hold their email address; notify cannot tell, so none are kept.
//
// Two things it does not reach. An event caused by someone else may mention the
// user in its title or payload. And rows written before v0.4 that
// [AdoptLegacyUsers] has not converted do not say which user they belong to.
type Deleter struct{}

// DeleteUser implements the account module's deletion.Deleter. The count
// includes other people's deliveries of the events it removes.
func (Deleter) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	if err := id.Validate(); err != nil {
		return 0, fmt.Errorf("notify: delete user: %w", err)
	}
	q := db.New(tx)
	var total int64
	for _, step := range []struct {
		name string
		run  func(context.Context, string) (int64, error)
	}{
		{"deliveries", q.DeleteUserDeliveries},
		{"events", q.DeleteUserEvents},
		{"read position", q.DeleteUserCursor},
	} {
		n, err := step.run(ctx, string(id))
		if err != nil {
			return 0, fmt.Errorf("notify: delete user: %s: %w", step.name, err)
		}
		total += n
	}
	return total, nil
}
