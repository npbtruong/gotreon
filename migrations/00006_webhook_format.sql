-- +goose Up
-- Webhooks have one format: signed JSON.
ALTER TABLE webhooks DROP COLUMN format;

-- +goose Down
ALTER TABLE webhooks ADD COLUMN format text NOT NULL DEFAULT 'json';
