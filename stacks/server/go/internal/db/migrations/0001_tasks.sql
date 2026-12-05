-- The example app's one table. Replace it with the app's own schema, one file
-- per migration, named NNNN_what.sql. Files run in name order, each in its own
-- transaction, and a file that has run is never edited.
CREATE TABLE tasks (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    title        text NOT NULL CHECK (title <> ''),
    status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz
);
