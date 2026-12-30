-- The job queue (internal/queue). One row is one piece of background work.
--
--   queued   waiting for run_at
--   running  a worker holds it until locked_until; if the worker dies, the
--            lease runs out and another worker takes the job again
--   done     the handler returned nil
--   failed   every attempt failed; last_error says why
CREATE TABLE jobs (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind         text NOT NULL CHECK (kind <> ''),
    payload      jsonb NOT NULL,
    status       text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed')),
    attempts     integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts integer NOT NULL CHECK (max_attempts > 0),
    run_at       timestamptz NOT NULL DEFAULT now(),
    locked_until timestamptz,
    last_error   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    finished_at  timestamptz
);

-- What a worker looks through to find its next job.
CREATE INDEX jobs_waiting ON jobs (run_at, id) WHERE status IN ('queued', 'running');
