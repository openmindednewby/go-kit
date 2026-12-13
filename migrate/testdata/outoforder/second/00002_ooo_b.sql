-- +goose Up
CREATE TABLE ooo_b (id int PRIMARY KEY);

-- +goose Down
DROP TABLE ooo_b;
