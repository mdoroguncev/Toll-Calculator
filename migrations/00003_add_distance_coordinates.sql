-- +goose Up
ALTER TABLE distance
    ADD COLUMN latitude DOUBLE PRECISION,
    ADD COLUMN longitude DOUBLE PRECISION;

-- +goose Down
ALTER TABLE distance
    DROP COLUMN latitude,
    DROP COLUMN longitude;


