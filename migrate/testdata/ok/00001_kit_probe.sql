-- +goose Up
CREATE TABLE kit_probe (id int PRIMARY KEY);

-- +goose Down
DROP TABLE kit_probe;
