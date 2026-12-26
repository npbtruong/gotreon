-- +goose Up
-- Orders paid on the page of a provider (VNPay, MoMo): they exist before the money
-- does, and become a payment when the provider confirms.
CREATE TABLE checkouts (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    ref text NOT NULL,
    gateway text NOT NULL,
    user_id integer NOT NULL,
    creator_id integer NOT NULL,
    kind text NOT NULL,
    description text,
    purchase text,
    total integer NOT NULL,
    currency text NOT NULL,
    amount integer NOT NULL,
    status text NOT NULL,
    gateway_ref text,
    method text,
    code text,
    reason text,
    pay_url text,
    retry_url text,
    result_url text,
    payment_id integer,
    expires_at datetime,
    paid_at datetime,
    next_check_at datetime,
    attempts integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_checkouts_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_checkouts_creator FOREIGN KEY (creator_id) REFERENCES creators(id),
    CONSTRAINT fk_checkouts_payment FOREIGN KEY (payment_id) REFERENCES payments(id)
);
CREATE UNIQUE INDEX idx_checkouts_ref ON checkouts(ref);
CREATE INDEX idx_checkouts_user_id ON checkouts(user_id);
CREATE INDEX idx_checkouts_creator_id ON checkouts(creator_id);
CREATE INDEX idx_checkouts_payment_id ON checkouts(payment_id);
CREATE INDEX idx_checkouts_status ON checkouts(status, next_check_at);

-- Members without a saved card pay every period by hand.
ALTER TABLE memberships ADD COLUMN pay_via text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE memberships DROP COLUMN pay_via;
DROP TABLE checkouts;
