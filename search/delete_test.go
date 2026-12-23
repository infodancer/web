package search_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/account/deletion"
	"github.com/infodancer/web/pgtest"
	"github.com/infodancer/web/search"
)

func TestDeleter(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.Pool(t)
	m, err := search.New(search.Config{DB: pool, IndexerDB: pool, AutoMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range [][2]string{{"profiles", "1"}, {"profiles", "11"}, {"profiles", "2"}, {"campaigns", "1"}} {
		if _, err := m.Index(ctx, search.IngestDocument{Source: "site", SourceName: d[0], ExternalID: d[1], URL: "/x", Body: "text " + d[1]}); err != nil {
			t.Fatal(err)
		}
	}
	// A hidden document still has its text, so it has to go too.
	if ok, err := m.Delete(ctx, "site", "profiles", "2"); err != nil || !ok {
		t.Fatalf("soft delete = %v, %v", ok, err)
	}
	del := search.Deleter{Source: "site", SourceName: "profiles"}
	for _, id := range []string{"1", "2"} {
		got, err := deletion.Run(ctx, pool, account.UserID(id), []deletion.Step{{Name: "search", Deleter: del}})
		if err != nil || got[0].Rows != 1 {
			t.Fatalf("delete %s = %v, %v; want 1 row", id, got, err)
		}
	}
	rows, err := pool.Query(ctx, `SELECT source_name || '/' || source_key FROM search_documents ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 || left[0] != "campaigns/1" || left[1] != "profiles/11" {
		t.Errorf("left = %v, want campaigns/1 and profiles/11", left)
	}
	for name, bad := range map[string]search.Deleter{"no source": {SourceName: "profiles"}, "no source name": {Source: "site"}} {
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { _, err := bad.DeleteUser(ctx, tx, "11"); return err }); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { _, err := del.DeleteUser(ctx, tx, ""); return err }); err == nil {
		t.Error("empty id accepted")
	}
}
