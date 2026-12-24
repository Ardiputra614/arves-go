package database

import "context"

// Taken reports whether another row already has val in col, for fields that
// must be unique. except is the ID of the row being edited, 0 for a new one:
//
//	if taken, err := database.Taken[Post](ctx, db, "slug", in.Slug, post.ID); err != nil {
//	    return err
//	} else if taken {
//	    return validate.Errors{"slug": {"sudah dipakai"}}
//	}
//
// Two requests at the same moment can both get false, so keep a unique index
// on the column as well.
func Taken[T any](ctx context.Context, db *DB, col string, val any, except int64) (bool, error) {
	q := For[T](db).Where(col, val)
	if except != 0 {
		q = q.Where("id", "!=", except)
	}
	return q.Exists(ctx)
}
