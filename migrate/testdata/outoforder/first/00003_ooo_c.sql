-- +goose Up
CREATE TABLE ooo_c (id int PRIMARY KEY);

-- +goose Down
DROP TABLE ooo_c;
