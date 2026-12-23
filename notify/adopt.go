package notify

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/notify/db"
)

// AdoptLegacyUsers converts rows written before v0.4, which named people by
// issuer and subject, to the host's user ids. Until a row is converted it is in
// nobody's feed. Call it after [Migrate]; it is safe to call on every start and
// does one small query once nothing is left to convert.
//
// ids holds every pair the host ever passed as an Identity, whether that was a
// login's issuer and subject or a scheme of the host's own. moved counts rows
// converted. unmatched counts rows still naming someone ids does not list; they
// are left as they are.
//
// Everything happens in one transaction, and a list that names two users for
// one pair is refused before anything changes.
func AdoptLegacyUsers(ctx context.Context, pool *pgxpool.Pool, ids []account.LegacyIdentity) (moved, unmatched int64, err error) {
	if err := account.ValidateLegacy(ids); err != nil {
		return 0, 0, fmt.Errorf("notify: adopt: %w", err)
	}
	left, err := db.New(pool).CountLegacy(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("notify: adopt: count: %w", err)
	}
	if left == 0 {
		return 0, 0, nil
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		for _, l := range ids {
			n, err := adoptOne(ctx, q, l)
			if err != nil {
				return fmt.Errorf("user %q: %w", string(l.UserID), err)
			}
			moved += n
		}
		unmatched, err = q.CountLegacy(ctx)
		return err
	})
	if err != nil {
		return 0, 0, fmt.Errorf("notify: adopt: %w", err)
	}
	return moved, unmatched, nil
}

func adoptOne(ctx context.Context, q *db.Queries, l account.LegacyIdentity) (int64, error) {
	id := string(l.UserID)
	if err := q.MergeDeliveries(ctx, db.MergeDeliveriesParams{UserID: id, Issuer: l.Issuer, Subject: l.Subject}); err != nil {
		return 0, fmt.Errorf("merge deliveries: %w", err)
	}
	var total int64
	for _, step := range []struct {
		name string
		run  func() (int64, error)
	}{
		{"merged deliveries", func() (int64, error) {
			return q.DropMergedDeliveries(ctx, db.DropMergedDeliveriesParams{UserID: id, Issuer: l.Issuer, Subject: l.Subject})
		}},
		{"deliveries", func() (int64, error) {
			return q.AdoptDeliveries(ctx, db.AdoptDeliveriesParams{UserID: id, Issuer: l.Issuer, Subject: l.Subject})
		}},
		{"actors", func() (int64, error) {
			return q.AdoptActor(ctx, db.AdoptActorParams{UserID: id, Issuer: l.Issuer, Subject: l.Subject})
		}},
		{"subjects", func() (int64, error) {
			return q.AdoptSubject(ctx, db.AdoptSubjectParams{UserID: id, Issuer: l.Issuer, Subject: l.Subject})
		}},
		{"read position", func() (int64, error) {
			return q.AdoptCursor(ctx, db.AdoptCursorParams{UserID: id, Issuer: l.Issuer, Subject: l.Subject})
		}},
	} {
		n, err := step.run()
		if err != nil {
			return 0, fmt.Errorf("%s: %w", step.name, err)
		}
		total += n
	}
	if err := q.DropLegacyCursor(ctx, db.DropLegacyCursorParams{Issuer: l.Issuer, Subject: l.Subject}); err != nil {
		return 0, fmt.Errorf("old read position: %w", err)
	}
	return total, nil
}
