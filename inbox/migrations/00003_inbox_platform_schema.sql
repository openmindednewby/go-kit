-- +goose Up
CREATE SCHEMA IF NOT EXISTS platform;
ALTER TABLE inbox_events SET SCHEMA platform;
ALTER TABLE inbox_watermarks SET SCHEMA platform;

-- +goose Down
ALTER TABLE platform.inbox_events SET SCHEMA public;
ALTER TABLE platform.inbox_watermarks SET SCHEMA public;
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
