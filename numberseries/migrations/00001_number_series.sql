-- +goose Up
CREATE SCHEMA IF NOT EXISTS platform;
CREATE TABLE platform.number_series (
    tenant_id text NOT NULL CHECK (tenant_id <> ''),
    series    text NOT NULL CHECK (series <> ''),
    last_date date,
    PRIMARY KEY (tenant_id, series)
);
CREATE TABLE platform.number_series_years (
    tenant_id   text NOT NULL,
    series      text NOT NULL,
    year        integer NOT NULL,
    given       bigint NOT NULL CHECK (given >= 0),
    last_number bigint NOT NULL,
    last_date   date NOT NULL,
    no_records  bigint NOT NULL,
    PRIMARY KEY (tenant_id, series, year),
    FOREIGN KEY (tenant_id, series) REFERENCES platform.number_series (tenant_id, series),
    CHECK (extract(year FROM last_date) = year),
    CHECK (last_number >= given),
    CHECK (no_records BETWEEN 0 AND last_number)
);
CREATE TABLE platform.number_series_corrections (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id      text NOT NULL,
    series         text NOT NULL,
    year           integer NOT NULL,
    old_number     bigint NOT NULL,
    new_number     bigint NOT NULL,
    old_date       date,
    new_date       date NOT NULL,
    old_no_records bigint NOT NULL,
    no_records     bigint NOT NULL,
    reason         text NOT NULL CHECK (reason <> ''),
    changed_by     text NOT NULL CHECK (changed_by <> ''),
    changed_at     timestamptz NOT NULL DEFAULT clock_timestamp()
);

-- +goose StatementBegin
CREATE FUNCTION platform.number_series_corrections_refuse_change() RETURNS trigger LANGUAGE plpgsql SET search_path = pg_catalog, pg_temp AS $$
BEGIN
    RAISE EXCEPTION 'number series corrections are append only: % refused', TG_OP USING ERRCODE = 'insufficient_privilege';
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER number_series_corrections_append_only
    BEFORE UPDATE OR DELETE OR TRUNCATE ON platform.number_series_corrections
    FOR EACH STATEMENT EXECUTE FUNCTION platform.number_series_corrections_refuse_change();

-- +goose Down
DROP TABLE platform.number_series_corrections;
DROP FUNCTION platform.number_series_corrections_refuse_change();
DROP TABLE platform.number_series_years;
DROP TABLE platform.number_series;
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
