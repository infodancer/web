package media

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/infodancer/web/account"
	"github.com/infodancer/web/media/db"
)

// ErrBlobElsewhere is returned by [Deleter] for an image whose bytes are not in
// Postgres. A deletion that left them behind would not be one.
var ErrBlobElsewhere = errors.New("media: image bytes are not in the Postgres blob store")

// Deleter removes the images that belong to a user, such as their avatar, as
// one step of a deletion.Run. Use one per category whose subject is a user id.
// Do not use it for a category whose subject is some other kind of record.
//
// It needs [PostgresBlobStore], the only blob store that can take part in the
// deletion's transaction. A copy held by a browser or a CDN is out of its reach.
type Deleter struct {
	// Category is the one to clear. Required.
	Category string

	// InUse reports whether anything the host will still serve uses the image.
	// Required. An image uploaded twice is stored once, under the first
	// uploader, so deleting that person's images can take away someone else's.
	// An image in use is kept and no longer says whose it was.
	//
	// It runs inside the deletion's transaction. Put the step after the one
	// that removes the user's own reference to the image, or it finds that.
	InUse func(ctx context.Context, tx pgx.Tx, hash string) (bool, error)
}

// DeleteUser implements the account module's deletion.Deleter. id is the
// subject the images were stored with. The count is images, not rows.
func (d Deleter) DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error) {
	if err := id.Validate(); err != nil {
		return 0, fmt.Errorf("media: delete user: %w", err)
	}
	if d.Category == "" || d.InUse == nil {
		return 0, errors.New("media: delete user: Deleter needs a Category and InUse")
	}
	q := db.New(tx)
	images, err := q.ListObjectsBySubject(ctx, db.ListObjectsBySubjectParams{Category: d.Category, Subject: string(id)})
	if err != nil {
		return 0, fmt.Errorf("media: delete user: list: %w", err)
	}
	for _, img := range images {
		used, err := d.InUse(ctx, tx, img.Hash)
		if err != nil {
			return 0, fmt.Errorf("media: delete user: in use: %w", err)
		}
		if used {
			_, err = q.ForgetSubject(ctx, db.ForgetSubjectParams{Category: d.Category, Hash: img.Hash})
		} else {
			err = deleteImage(ctx, q, d.Category, img.Hash)
		}
		if err != nil {
			return 0, fmt.Errorf("media: delete user: %s: %w", img.Hash, err)
		}
	}
	return int64(len(images)), nil
}

func deleteImage(ctx context.Context, q *db.Queries, category, hash string) error {
	stored, err := q.HasBlob(ctx, db.HasBlobParams{Category: category, Hash: hash})
	if err != nil {
		return err
	}
	if !stored {
		return ErrBlobElsewhere
	}
	hashes, err := q.DeleteVariants(ctx, db.DeleteVariantsParams{Category: category, ParentHash: hash})
	if err != nil {
		return fmt.Errorf("variants: %w", err)
	}
	if _, err := q.DeleteObject(ctx, db.DeleteObjectParams{Category: category, Hash: hash}); err != nil {
		return fmt.Errorf("object: %w", err)
	}
	if _, err := q.DeleteUnusedBlobs(ctx, db.DeleteUnusedBlobsParams{Category: category, Hashes: append(hashes, hash)}); err != nil {
		return fmt.Errorf("bytes: %w", err)
	}
	return nil
}
