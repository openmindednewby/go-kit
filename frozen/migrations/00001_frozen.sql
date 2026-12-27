-- +goose Up
CREATE SCHEMA IF NOT EXISTS platform;
-- +goose StatementBegin
CREATE FUNCTION platform.refuse_change() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF TG_OP = 'DELETE' AND TG_NARGS = 1 AND (to_jsonb(OLD) ->> TG_ARGV[0])::boolean THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION '%.% is frozen: % refused', TG_TABLE_SCHEMA, TG_TABLE_NAME, TG_OP USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION platform.freeze(frozen_table regclass, deletable name DEFAULT NULL) RETURNS void LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_class c WHERE c.oid = frozen_table AND c.relkind = 'r' AND NOT c.relispartition)
        OR EXISTS (SELECT 1 FROM pg_inherits i WHERE frozen_table IN (i.inhparent, i.inhrelid)) THEN
        RAISE EXCEPTION 'freeze %: only a plain table can be frozen, without partitions, parents or children', frozen_table;
    END IF;
    IF deletable IS NOT NULL AND NOT EXISTS (
        SELECT 1 FROM pg_attribute a
        WHERE a.attrelid = frozen_table AND a.attname = deletable AND a.atttypid = 'boolean'::regtype AND a.attnotnull AND a.attnum > 0 AND NOT a.attisdropped
    ) THEN
        RAISE EXCEPTION 'freeze %: column % must exist and be boolean NOT NULL', frozen_table, deletable;
    END IF;
    EXECUTE format('CREATE TRIGGER frozen_rows BEFORE UPDATE OR DELETE ON %s FOR EACH ROW EXECUTE FUNCTION platform.refuse_change(%s)',
        frozen_table, CASE WHEN deletable IS NULL THEN '' ELSE quote_literal(deletable) END);
    EXECUTE format('CREATE TRIGGER frozen_table BEFORE TRUNCATE ON %s FOR EACH STATEMENT EXECUTE FUNCTION platform.refuse_change()', frozen_table);
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION platform.freeze(regclass, name);
DROP FUNCTION platform.refuse_change();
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
