package database

import (
	"context"
	"fmt"
)

// BulkError is one row that was not saved, and why.
type BulkError struct {
	Index int    `json:"index"` // position in the request, from 0
	Error string `json:"error"`
}

// BulkReport says what happened to a bulk request. It is ready to send as JSON.
type BulkReport struct {
	Received int         `json:"received"`
	Saved    int64       `json:"saved"`
	Failed   []BulkError `json:"failed"`
}

// BulkOptions changes how Bulk works.
type BulkOptions struct {
	// AllOrNothing saves nothing when any row fails validation.
	AllOrNothing bool
	// Unique turns the insert into an upsert on these columns.
	Unique []string
	// Update lists columns an upsert may overwrite.
	Update []string
	// MaxRows refuses larger requests. Default 5000.
	MaxRows int
}

// Bulk validates every row, then saves the valid ones in one transaction with
// batched inserts (or upserts). It is the core of endpoints like
// POST /api/v1/products/bulk:
//
//	report, err := database.Bulk(ctx, db, rows, validateProduct, database.BulkOptions{})
//	return c.JSON(200, report)
func Bulk[T any](ctx context.Context, db *DB, rows []T, validate func(i int, row T) error, opt BulkOptions) (BulkReport, error) {
	if opt.MaxRows <= 0 {
		opt.MaxRows = 5000
	}
	rep := BulkReport{Received: len(rows), Failed: []BulkError{}}
	if len(rows) > opt.MaxRows {
		return rep, fmt.Errorf("too many rows: %d, the limit is %d", len(rows), opt.MaxRows)
	}
	valid := make([]T, 0, len(rows))
	for i, r := range rows {
		if validate != nil {
			if err := validate(i, r); err != nil {
				rep.Failed = append(rep.Failed, BulkError{Index: i, Error: err.Error()})
				continue
			}
		}
		valid = append(valid, r)
	}
	if len(valid) == 0 || (opt.AllOrNothing && len(rep.Failed) > 0) {
		return rep, nil
	}
	q := For[T](db)
	var err error
	if len(opt.Unique) > 0 {
		rep.Saved, err = q.Upsert(ctx, valid, opt.Unique, opt.Update)
	} else {
		rep.Saved, err = q.CreateMany(ctx, valid)
	}
	return rep, err
}
