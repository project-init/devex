-- name: ListAuthors :many
SELECT id, name
FROM authors
ORDER BY name
LIMIT $1;

-- name: ListNamedAuthors :many
-- A comment that says WHERE does not count.
SELECT id, name FROM authors WHERE name = $1;

-- name: GetAuthor :one
SELECT id, name FROM authors WHERE id = $1;

-- name: DeleteAuthor :exec
DELETE FROM authors WHERE id = $1;
