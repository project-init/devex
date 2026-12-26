package main

import (
	"context"
	"database/sql"
)

func booksByAuthor(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "SELECT id FROM authors")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		var title string
		err := db.QueryRowContext(ctx, "SELECT title FROM books WHERE author_id = $1", id).Scan(&title)
		if err != nil {
			return err
		}
	}
	return rows.Err()
}

func touch(ctx context.Context, db *sql.DB, rows []int64) error {
	for _, id := range rows {
		if _, err := db.ExecContext(ctx, "UPDATE authors SET seen = true WHERE id = $1", id); err != nil {
			return err
		}
	}
	return nil
}
