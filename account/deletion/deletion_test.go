package deletion_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
	"github.com/infodancer/web/pgtest"
)

func pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return pgtest.Pool(t, pgtest.WithMigrate(func(ctx context.Context, p *pgxpool.Pool) error {
		_, err := p.Exec(ctx, `
			CREATE TABLE notes (user_id text NOT NULL, body text NOT NULL);
			CREATE TABLE users (id text PRIMARY KEY);
			INSERT INTO users VALUES ('1'), ('2');
			INSERT INTO notes VALUES ('1','a'), ('1','b'), ('2','c');`)
		return err
	}))
}

func table(name, column string) deletion.Step {
	return deletion.Step{Name: name, Deleter: deletion.Func(
		func(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
			tag, err := tx.Exec(ctx, `DELETE FROM `+name+` WHERE `+column+` = $1`, string(id))
			return tag.RowsAffected(), err
		})}
}

func counts(t *testing.T, p *pgxpool.Pool) (notes, users int) {
	t.Helper()
	err := p.QueryRow(context.Background(),
		`SELECT (SELECT count(*) FROM notes), (SELECT count(*) FROM users)`).Scan(&notes, &users)
	if err != nil {
		t.Fatal(err)
	}
	return notes, users
}

var want = []deletion.Result{{Name: "notes", Rows: 2}, {Name: "users", Rows: 1}}

func TestRun_DeletesOneUserEverywhere(t *testing.T) {
	p := pool(t)
	got, err := deletion.Run(context.Background(), p, "1", []deletion.Step{table("notes", "user_id"), table("users", "id")})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("results = %v, want %v", got, want)
	}
	if n, u := counts(t, p); n != 1 || u != 1 {
		t.Errorf("left %d notes and %d users, want the other user's 1 and 1", n, u)
	}
}

func TestPreview_ReportsAndChangesNothing(t *testing.T) {
	p := pool(t)
	got, err := deletion.Preview(context.Background(), p, "1", []deletion.Step{table("notes", "user_id"), table("users", "id")})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("results = %v, want %v", got, want)
	}
	if n, u := counts(t, p); n != 3 || u != 2 {
		t.Errorf("preview changed data: %d notes, %d users", n, u)
	}
}

func TestRun_FailureLeavesEverything(t *testing.T) {
	p := pool(t)
	boom := errors.New("boom")
	for name, fail := range map[string]func(context.CancelFunc) error{
		"error":     func(context.CancelFunc) error { return boom },
		"cancelled": func(cancel context.CancelFunc) error { cancel(); return context.Canceled },
	} {
		ctx, cancel := context.WithCancel(context.Background())
		got, err := deletion.Run(ctx, p, "1", []deletion.Step{
			table("notes", "user_id"),
			{Name: "broken", Deleter: deletion.Func(func(context.Context, pgx.Tx, account.UserID) (int64, error) {
				return 0, fail(cancel)
			})},
		})
		cancel()
		if err == nil || !strings.Contains(err.Error(), "broken") || got != nil {
			t.Errorf("%s: results %v, err %v; want no results and an error naming the step", name, got, err)
		}
		if n, u := counts(t, p); n != 3 || u != 2 {
			t.Errorf("%s: failed run changed data: %d notes, %d users", name, n, u)
		}
	}
	// The connections went back to the pool rather than leaking.
	if n := p.Stat().AcquiredConns(); n != 0 {
		t.Errorf("%d connections still held", n)
	}
}

// noDB fails the test if a run gets as far as opening a transaction.
type noDB struct{ t *testing.T }

func (n noDB) Begin(context.Context) (pgx.Tx, error) {
	n.t.Error("transaction opened for invalid input")
	return nil, errors.New("not reached")
}

func TestRun_RefusesBadInput(t *testing.T) {
	ok := deletion.Step{Name: "a", Deleter: deletion.Func(func(context.Context, pgx.Tx, account.UserID) (int64, error) { return 0, nil })}
	for name, tc := range map[string]struct {
		id    account.UserID
		steps []deletion.Step
	}{
		"empty id":     {"", []deletion.Step{ok}},
		"padded id":    {"1 ", []deletion.Step{ok}},
		"no steps":     {"1", nil},
		"no name":      {"1", []deletion.Step{{Deleter: ok.Deleter}}},
		"no deleter":   {"1", []deletion.Step{{Name: "a"}}},
		"listed twice": {"1", []deletion.Step{ok, ok}},
	} {
		if _, err := deletion.Run(context.Background(), noDB{t}, tc.id, tc.steps); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := deletion.Preview(context.Background(), noDB{t}, tc.id, tc.steps); err == nil {
			t.Errorf("%s: accepted by Preview", name)
		}
	}
}
