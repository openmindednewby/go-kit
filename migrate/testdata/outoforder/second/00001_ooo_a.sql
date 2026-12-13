-- +goose Up
CREATE TABLE ooo_a (id int PRIMARY KEY);

-- +goose Down
DROP TABLE ooo_a;
