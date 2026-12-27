-- +goose Up
CREATE SCHEMA IF NOT EXISTS platform;
CREATE TABLE platform.history_entries (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id    text NOT NULL CHECK (tenant_id <> ''),
    subject_type text NOT NULL CHECK (subject_type <> ''),
    subject_id   text NOT NULL CHECK (subject_id <> ''),
    action       text NOT NULL CHECK (action <> ''),
    actor        text NOT NULL CHECK (actor <> ''),
    occurred_at  timestamptz NOT NULL DEFAULT clock_timestamp(),
    old_values   jsonb,
    new_values   jsonb
);
CREATE INDEX history_entries_subject ON platform.history_entries (tenant_id, subject_type, subject_id, id DESC);

-- +goose StatementBegin
CREATE FUNCTION platform.history_entries_refuse_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'history entries are append only: % refused', TG_OP USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER history_entries_append_only
    BEFORE UPDATE OR DELETE OR TRUNCATE ON platform.history_entries
    FOR EACH STATEMENT EXECUTE FUNCTION platform.history_entries_refuse_change();

-- +goose Down
DROP TABLE platform.history_entries;
DROP FUNCTION platform.history_entries_refuse_change();
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'platform')
        AND NOT EXISTS (SELECT 1 FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'platform') THEN
        DROP SCHEMA platform;
    END IF;
END;
$$;
-- +goose StatementEnd
