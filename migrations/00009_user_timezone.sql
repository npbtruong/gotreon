-- +goose Up
-- The zone in which an account reads times. It follows the device until its owner
-- chooses one in the settings.
ALTER TABLE users ADD COLUMN timezone text NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN timezone_fixed numeric NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE users DROP COLUMN timezone_fixed;
ALTER TABLE users DROP COLUMN timezone;
