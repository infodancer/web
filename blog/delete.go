package blog

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/blog/db"
)

// Deleter removes a user from blog, as one step of a deletion.Run.
//
// Their author entry is deleted, and so are their drafts and the posts in their
// bin. Published and archived posts stay, under a "Deleted user" author shared
// by everyone who has been deleted, and only an admin can edit them. What a
// post's own text says about its author is not changed, and neither are images
// in it or what the host's Indexer has already stored.
type Deleter struct{}

// DeleteUser implements the account module's deletion.Deleter. id is the
// [User].Key the host's resolver returns.
func (Deleter) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	n, err := deleteUser(ctx, db.New(tx), id)
	if err != nil {
		return 0, fmt.Errorf("blog: delete user: %w", err)
	}
	return n, nil
}

func deleteUser(ctx context.Context, q *db.Queries, id account.UserID) (int64, error) {
	if err := id.Validate(); err != nil {
		return 0, err
	}
	key := string(id)
	total, err := q.DeleteUnpublishedByAuthor(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("drafts: %w", err)
	}
	left, err := q.CountPostsByAuthor(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("count posts: %w", err)
	}
	if left > 0 {
		if err := q.EnsureDeletedAuthor(ctx); err != nil {
			return 0, fmt.Errorf("deleted author: %w", err)
		}
		n, err := q.MovePostsToDeletedAuthor(ctx, key)
		if err != nil {
			return 0, fmt.Errorf("posts: %w", err)
		}
		total += n
	}
	n, err := q.DeleteAuthor(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("author: %w", err)
	}
	return total + n, nil
}
