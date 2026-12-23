// Package deletion removes one user from every component a site mounts, in a
// single database transaction.
//
// Each component implements [Deleter]. The host lists them, adds steps for the
// tables it owns, and calls [Run]:
//
//	results, err := deletion.Run(ctx, pool, id, []deletion.Step{
//	    {Name: "profile", Deleter: profiles},
//	    {Name: "apitoken", Deleter: tokens},
//	    {Name: "sessions", Deleter: deletion.Func(deleteSessions)},
//	    {Name: "users", Deleter: deletion.Func(deleteUserRow)},
//	})
//
// Either every step takes effect or none does.
package deletion

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
)

// Deleter removes what one component holds about a user.
//
// DeleteUser does all its work through tx and never commits or rolls it back.
// It returns the number of rows it deleted or changed. A user the component has
// never seen is not an error: it returns 0.
//
// What "removes" means is the component's decision, and its documentation says
// so. Private data is deleted. Content that other people's content depends on
// may stay, with nothing left on it that identifies its author.
type Deleter interface {
	DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error)
}

// Func adapts a function to a [Deleter].
type Func func(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error)

// DeleteUser calls f.
func (f Func) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	return f(ctx, tx, id)
}

// Step is one named entry in a deletion. The name appears in results and
// errors, and must be unique within a run.
type Step struct {
	Name    string
	Deleter Deleter
}

// Result is what one step did.
type Result struct {
	Name string
	Rows int64
}

// Beginner starts a transaction. *pgxpool.Pool and *pgx.Conn satisfy it.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Run performs steps in order in one transaction and commits it. If any step
// fails, nothing is deleted and no results are returned.
//
// Put the host's users row last, so that steps which read it still can.
func Run(ctx context.Context, db Beginner, id account.UserID, steps []Step) ([]Result, error) {
	return run(ctx, db, id, steps, true)
}

// Preview performs the same steps and then rolls them back. The results are the
// counts Run would return, found by doing the work rather than estimating it,
// and a step that would fail in Run fails here too.
func Preview(ctx context.Context, db Beginner, id account.UserID, steps []Step) ([]Result, error) {
	return run(ctx, db, id, steps, false)
}

func run(ctx context.Context, db Beginner, id account.UserID, steps []Step, commit bool) ([]Result, error) {
	if err := id.Validate(); err != nil {
		return nil, fmt.Errorf("deletion: %w", err)
	}
	if err := check(steps); err != nil {
		return nil, err
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("deletion: begin: %w", err)
	}
	// After a commit this does nothing. The context may be the reason a step
	// failed, so the rollback must not depend on it.
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	results := make([]Result, 0, len(steps))
	for _, s := range steps {
		n, err := s.Deleter.DeleteUser(ctx, tx, id)
		if err != nil {
			return nil, fmt.Errorf("deletion: %s: %w", s.Name, err)
		}
		results = append(results, Result{Name: s.Name, Rows: n})
	}
	if !commit {
		return results, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("deletion: commit: %w", err)
	}
	return results, nil
}

// check refuses a list that would quietly do less than it appears to.
func check(steps []Step) error {
	if len(steps) == 0 {
		return errors.New("deletion: no steps")
	}
	seen := make(map[string]bool, len(steps))
	for _, s := range steps {
		if s.Name == "" {
			return errors.New("deletion: a step has no name")
		}
		if s.Deleter == nil {
			return fmt.Errorf("deletion: step %s has no deleter", s.Name)
		}
		if seen[s.Name] {
			return fmt.Errorf("deletion: step %s is listed twice", s.Name)
		}
		seen[s.Name] = true
	}
	return nil
}
