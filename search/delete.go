package search

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/search/store"
)

// Deleter removes a user's own document, such as their profile, as one step of
// a deletion.Run. It is for a source whose ExternalID is the user's id.
//
// Unlike [Module.Delete], which hides a document and keeps its text, this
// removes the row and its chunks, including a document already hidden. It does
// not look for the user in documents about other things.
type Deleter struct {
	Source, SourceName string // both required, as passed when indexing
}

// DeleteUser implements the account module's deletion.Deleter.
func (d Deleter) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	if err := id.Validate(); err != nil {
		return 0, fmt.Errorf("search: delete user: %w", err)
	}
	if d.Source == "" || d.SourceName == "" {
		return 0, errors.New("search: delete user: Deleter needs a Source and SourceName")
	}
	n, err := store.New(tx).PurgeDocument(ctx, store.PurgeDocumentParams{
		Source: d.Source, SourceName: d.SourceName, SourceKey: string(id),
	})
	if err != nil {
		return 0, fmt.Errorf("search: delete user: %w", err)
	}
	return n, nil
}
