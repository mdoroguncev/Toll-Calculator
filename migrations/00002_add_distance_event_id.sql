-- +goose Up
ALTER TABLE distance ADD COLUMN event_id TEXT UNIQUE;

-- +goose Down
ALTER TABLE distance DROP COLUMN event_id;