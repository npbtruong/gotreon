-- +goose Up
-- What was really paid for the current period: upgrades credit the unused part of it.
ALTER TABLE memberships ADD COLUMN period_value integer NOT NULL DEFAULT 0;
UPDATE memberships SET period_value = price_minor - price_minor * discount_pct / 100 WHERE kind = 'paid' AND status IN ('active', 'paused');

-- A scheduled change keeps its own billing cycle instead of guessing it from the price.
ALTER TABLE memberships ADD COLUMN pending_cadence text NOT NULL DEFAULT '';
UPDATE memberships SET pending_cadence = CASE WHEN pending_price = (SELECT price_minor FROM tiers WHERE id = pending_tier_id) THEN 'monthly' ELSE cadence END WHERE pending_tier_id IS NOT NULL;

-- A gift of a better tier runs first; the member's own tier comes back afterwards.
ALTER TABLE memberships ADD COLUMN own_tier_id integer;
ALTER TABLE memberships ADD COLUMN gift_until datetime;
CREATE INDEX idx_memberships_gift_until ON memberships(gift_until);

-- Refuses to overwrite a membership that changed since it was read.
ALTER TABLE memberships ADD COLUMN version integer NOT NULL DEFAULT 0;

-- Time that a redeemed gift added, taken back when the gift is refunded.
ALTER TABLE gifts ADD COLUMN granted integer NOT NULL DEFAULT 0;
UPDATE gifts SET granted = months * 30 * 86400 WHERE status = 'redeemed';

-- The provider has not confirmed this refund yet; staff check it.
ALTER TABLE refunds ADD COLUMN unconfirmed numeric NOT NULL DEFAULT false;

-- Orders paid with real money. Test orders must never meet live keys.
ALTER TABLE checkouts ADD COLUMN live numeric NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE checkouts DROP COLUMN live;
ALTER TABLE refunds DROP COLUMN unconfirmed;
ALTER TABLE gifts DROP COLUMN granted;
ALTER TABLE memberships DROP COLUMN version;
DROP INDEX idx_memberships_gift_until;
ALTER TABLE memberships DROP COLUMN gift_until;
ALTER TABLE memberships DROP COLUMN own_tier_id;
ALTER TABLE memberships DROP COLUMN pending_cadence;
ALTER TABLE memberships DROP COLUMN period_value;
