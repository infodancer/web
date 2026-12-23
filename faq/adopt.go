package faq

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/faq/store"
)

// AdoptLegacyUsers converts users recorded before v0.2, which identified them by
// a hash of their login's issuer and subject, to the host's user ids. Until a
// user is converted, their next post creates a second user and their old posts
// are not theirs to edit. Call it after [Module.Migrate] and before serving; it
// is safe to call on every start and does one small query once nothing is left.
//
// ids holds a login for each of the host's users, and one more for each issuer
// they were known by before. Two logins that turn out to be one person are
// merged, keeping one vote per answer and none on their own.
//
// moved counts users converted or merged. unmatched counts those whose login is
// not in ids; they are left as they are. Everything happens in one transaction,
// and a list that names two users for one login is refused before anything
// changes.
func AdoptLegacyUsers(ctx context.Context, pool *pgxpool.Pool, ids []account.LegacyIdentity) (moved, unmatched int64, err error) {
	if err := account.ValidateLegacy(ids); err != nil {
		return 0, 0, fmt.Errorf("faq: adopt: %w", err)
	}
	st := store.NewStore(pool)
	left, err := st.CountLegacyUsers(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("faq: adopt: count: %w", err)
	}
	if left == 0 {
		return 0, 0, nil
	}
	err = st.WithTx(ctx, func(q *store.Queries) error {
		for _, l := range ids {
			ok, err := adoptOne(ctx, q, l)
			if err != nil {
				return fmt.Errorf("user %q: %w", string(l.UserID), err)
			}
			if ok {
				moved++
			}
		}
		unmatched, err = q.CountLegacyUsers(ctx)
		return err
	})
	if err != nil {
		return 0, 0, fmt.Errorf("faq: adopt: %w", err)
	}
	return moved, unmatched, nil
}

func adoptOne(ctx context.Context, q *store.Queries, l account.LegacyIdentity) (bool, error) {
	hash := sha256.Sum256([]byte(l.Issuer + ":" + l.Subject))
	old, err := q.GetUserBySubHash(ctx, hash[:])
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("find old user: %w", err)
	}

	cur, err := q.GetUserByUserID(ctx, string(l.UserID))
	if errors.Is(err, pgx.ErrNoRows) {
		if err := q.SetUserID(ctx, store.SetUserIDParams{ID: old.ID, UserID: string(l.UserID)}); err != nil {
			return false, fmt.Errorf("set user id: %w", err)
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("find current user: %w", err)
	}

	if _, err := reassign(ctx, q, old.ID, &cur.ID); err != nil {
		return false, err
	}
	if err := q.ReassignVotes(ctx, store.ReassignVotesParams{FromID: old.ID, ToID: cur.ID}); err != nil {
		return false, fmt.Errorf("votes: %w", err)
	}
	if err := q.DeleteSelfVotes(ctx, cur.ID); err != nil {
		return false, fmt.Errorf("votes on their own answers: %w", err)
	}
	if _, err := removeUser(ctx, q, old.ID); err != nil {
		return false, err
	}
	return true, nil
}

// reassign moves authorship and edits from one user to another, or to nobody.
func reassign(ctx context.Context, q *store.Queries, from int64, to *int64) (int64, error) {
	questions, err := q.ReassignQuestions(ctx, store.ReassignQuestionsParams{FromID: from, ToID: to})
	if err != nil {
		return 0, fmt.Errorf("questions: %w", err)
	}
	answers, err := q.ReassignAnswers(ctx, store.ReassignAnswersParams{FromID: from, ToID: to})
	if err != nil {
		return 0, fmt.Errorf("answers: %w", err)
	}
	comments, err := q.ReassignComments(ctx, store.ReassignCommentsParams{FromID: from, ToID: to})
	if err != nil {
		return 0, fmt.Errorf("comments: %w", err)
	}
	return questions + answers + comments, nil
}

// removeUser deletes a user's remaining votes and then the user.
func removeUser(ctx context.Context, q *store.Queries, id int64) (int64, error) {
	votes, err := q.DeleteVotesBy(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("votes: %w", err)
	}
	users, err := q.DeleteUserRow(ctx, id)
	if err != nil {
		return 0, fmt.Errorf("user: %w", err)
	}
	return votes + users, nil
}
