-- +goose Up
-- The guided tours an account has finished or skipped, as a JSON list.
ALTER TABLE users ADD COLUMN seen_tours text;

-- +goose Down
ALTER TABLE users DROP COLUMN seen_tours;
