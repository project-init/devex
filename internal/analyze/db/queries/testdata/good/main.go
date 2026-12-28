package main

import (
	"context"
	"database/sql"
)

func booksByAuthor(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "SELECT a.id, b.title FROM authors a JOIN books b ON b.author_id = a.id")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			return err
		}
	}
	return rows.Err()
}

func touch(ctx context.Context, db *sql.DB, ids []int64) error {
	for _, id := range ids {
		_ = id // a loop that is not over rows may run a statement per item
	}
	_, err := db.ExecContext(ctx, "UPDATE authors SET seen = true WHERE id = ANY($1)", ids)
	return err
}
