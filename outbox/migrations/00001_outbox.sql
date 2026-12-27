-- +goose Up
CREATE SCHEMA IF NOT EXISTS platform;
CREATE TABLE platform.outbox_messages (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id  text NOT NULL CHECK (tenant_id <> ''),
    topic      text NOT NULL CHECK (topic <> ''),
    payload    jsonb NOT NULL,
    due_at     timestamptz NOT NULL DEFAULT now(),
    attempts   integer NOT NULL DEFAULT 0,
    taken_at   timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX outbox_messages_topic_due_at ON platform.outbox_messages (topic, due_at, id);

-- +goose Down
DROP TABLE platform.outbox_messages;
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
