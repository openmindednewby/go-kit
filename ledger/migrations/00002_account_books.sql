-- +goose Up
CREATE TABLE account_books (
    account text PRIMARY KEY,
    book    text NOT NULL CHECK (book IN ('demo', 'real'))
);

INSERT INTO account_books (account, book)
SELECT DISTINCT ON (account) account, book FROM entries ORDER BY account, id;

-- +goose Down
DROP TABLE account_books;
