-- +goose Up
CREATE SCHEMA IF NOT EXISTS platform;
CREATE TABLE platform.number_series (
    tenant_id   text NOT NULL CHECK (tenant_id <> ''),
    series      text NOT NULL CHECK (series <> ''),
    year        integer NOT NULL DEFAULT 0,
    last_number bigint NOT NULL DEFAULT 0 CHECK (last_number >= 0),
    last_date   date,
    PRIMARY KEY (tenant_id, series),
    CHECK ((last_number = 0) = (last_date IS NULL)),
    CHECK (last_date IS NULL OR extract(year FROM last_date) = year)
);
CREATE TABLE platform.number_series_years (
    tenant_id   text NOT NULL,
    series      text NOT NULL,
    year        integer NOT NULL,
    last_number bigint NOT NULL CHECK (last_number > 0),
    last_date   date NOT NULL,
    PRIMARY KEY (tenant_id, series, year)
);

-- +goose Down
DROP TABLE platform.number_series_years;
DROP TABLE platform.number_series;
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'platform') THEN
        DROP SCHEMA platform;
    END IF;
END;
$$;
-- +goose StatementEnd
