-- +goose Up
CREATE TABLE seqlog_entries (
    stream      text NOT NULL,
    seq         bigint NOT NULL CHECK (seq > 0),
    epoch       bigint NOT NULL,
    msg_id      text NOT NULL,
    payload     bytea NOT NULL,
    appended_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (stream, seq),
    CONSTRAINT seqlog_entries_stream_msg_id_key UNIQUE (stream, msg_id)
);

CREATE TABLE seqlog_snapshots (
    stream     text NOT NULL,
    seq        bigint NOT NULL CHECK (seq > 0),
    epoch      bigint NOT NULL,
    state      bytea NOT NULL,
    state_hash bytea NOT NULL,
    taken_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (stream, seq)
);

-- +goose StatementBegin
CREATE FUNCTION seqlog_insert_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'seqlog: % is insert-only', TG_TABLE_NAME;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER seqlog_entries_insert_only BEFORE UPDATE OR DELETE ON seqlog_entries
    FOR EACH ROW EXECUTE FUNCTION seqlog_insert_only();
CREATE TRIGGER seqlog_entries_no_truncate BEFORE TRUNCATE ON seqlog_entries
    FOR EACH STATEMENT EXECUTE FUNCTION seqlog_insert_only();

-- +goose StatementBegin
DO $$
DECLARE
    grantee_name text;
BEGIN
    FOR grantee_name IN
        SELECT DISTINCT grantee FROM information_schema.role_table_grants
        WHERE table_schema = current_schema()
          AND table_name = 'seqlog_entries'
          AND privilege_type IN ('UPDATE', 'DELETE', 'TRUNCATE')
          AND grantee <> current_user
    LOOP
        EXECUTE format('REVOKE UPDATE, DELETE, TRUNCATE ON seqlog_entries FROM %I', grantee_name);
    END LOOP;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE seqlog_snapshots;
DROP TABLE seqlog_entries;
DROP FUNCTION seqlog_insert_only();
