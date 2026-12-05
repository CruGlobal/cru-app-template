-- name: ListTasks :many
SELECT id, title, status, created_at, completed_at
FROM tasks
ORDER BY id DESC;

-- name: GetTask :one
SELECT id, title, status, created_at, completed_at
FROM tasks
WHERE id = $1;

-- name: CreateTask :one
INSERT INTO tasks (title)
VALUES ($1)
RETURNING id, title, status, created_at, completed_at;

-- name: CompleteTask :one
-- The status change. The WHERE names the status the row must still have, so
-- when two requests arrive at once the database lets exactly one of them win
-- and the other gets no row back.
UPDATE tasks
SET status = 'done', completed_at = now()
WHERE id = $1 AND status = 'open'
RETURNING id, title, status, created_at, completed_at;
