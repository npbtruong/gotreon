-- +goose Up
-- The English version of a notice. Readers of English see the original while it is empty.
ALTER TABLE announcements ADD COLUMN title_en text;
ALTER TABLE announcements ADD COLUMN body_en text;

-- +goose Down
ALTER TABLE announcements DROP COLUMN body_en;
ALTER TABLE announcements DROP COLUMN title_en;
