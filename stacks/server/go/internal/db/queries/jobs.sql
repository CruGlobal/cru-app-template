-- name: EnqueueJob :one
INSERT INTO jobs (kind, payload, max_attempts, run_at)
VALUES (sqlc.arg(kind), sqlc.arg(payload), sqlc.arg(max_attempts), now() + make_interval(secs => sqlc.arg(delay_seconds)::float8))
RETURNING id;

-- name: ClaimJob :one
-- Take the next job that is ready: one that is queued and due, or one whose
-- worker went away (its lease ran out). FOR UPDATE SKIP LOCKED is what lets
-- many workers ask at once: each locks the row it picked, and the others
-- step over a locked row instead of waiting for it, so one job goes to
-- exactly one worker. The claim counts the attempt and starts the lease.
UPDATE jobs
SET status = 'running',
    attempts = attempts + 1,
    locked_until = now() + make_interval(secs => sqlc.arg(lease_seconds)::float8)
WHERE id = (
    SELECT j.id
    FROM jobs AS j
    WHERE j.kind = ANY(sqlc.arg(kinds)::text[])
      AND ((j.status = 'queued' AND j.run_at <= now())
        OR (j.status = 'running' AND j.locked_until < now()))
    ORDER BY j.run_at, j.id
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
RETURNING id, kind, payload, status, attempts, max_attempts, run_at, locked_until, last_error, created_at, finished_at;

-- name: FinishJob :execrows
-- The four closing statements below all name the attempt they close. If the
-- lease ran out and another worker took the job, attempts has moved on, no
-- row matches, and the late worker changes nothing.
UPDATE jobs
SET status = 'done', finished_at = now(), locked_until = NULL
WHERE id = sqlc.arg(id) AND status = 'running' AND attempts = sqlc.arg(attempts);

-- name: RetryJob :execrows
UPDATE jobs
SET status = 'queued',
    run_at = now() + make_interval(secs => sqlc.arg(delay_seconds)::float8),
    locked_until = NULL,
    last_error = sqlc.arg(last_error)
WHERE id = sqlc.arg(id) AND status = 'running' AND attempts = sqlc.arg(attempts);

-- name: FailJob :execrows
UPDATE jobs
SET status = 'failed', finished_at = now(), locked_until = NULL, last_error = sqlc.arg(last_error)
WHERE id = sqlc.arg(id) AND status = 'running' AND attempts = sqlc.arg(attempts);

-- name: ReleaseJob :execrows
-- Put a job back untouched when the worker shuts down in the middle of it:
-- the attempt is not counted and the job is ready at once.
UPDATE jobs
SET status = 'queued', attempts = attempts - 1, locked_until = NULL
WHERE id = sqlc.arg(id) AND status = 'running' AND attempts = sqlc.arg(attempts);

-- name: GetJob :one
SELECT id, kind, payload, status, attempts, max_attempts, run_at, locked_until, last_error, created_at, finished_at
FROM jobs
WHERE id = $1;
