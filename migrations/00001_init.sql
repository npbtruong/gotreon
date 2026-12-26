-- +goose Up

CREATE TABLE staff_roles (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    name text NOT NULL,
    description text,
    permissions text,
    is_system numeric NOT NULL DEFAULT false
);

CREATE TABLE users (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    email text NOT NULL,
    username text NOT NULL,
    display_name text NOT NULL,
    password_hash text,
    avatar_url text,
    bio text,
    country text DEFAULT "VN",
    locale text DEFAULT "vi",
    status text NOT NULL DEFAULT "active",
    status_reason text,
    email_verified_at datetime,
    last_login_at datetime,
    totp_secret text,
    totp_enabled numeric,
    recovery_codes text,
    show_memberships numeric NOT NULL,
    profile_public numeric NOT NULL,
    allow_messages numeric NOT NULL,
    show_adult numeric NOT NULL DEFAULT false,
    muted_emails text,
    muted_in_app text,
    staff_role_id integer,
    referred_by integer,
    CONSTRAINT fk_users_staff_role FOREIGN KEY (staff_role_id) REFERENCES staff_roles(id)
);

CREATE TABLE user_identities (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    provider text NOT NULL,
    subject text NOT NULL,
    email text
);

CREATE TABLE sessions (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    token_hash text NOT NULL,
    user_id integer NOT NULL,
    impersonator_id integer,
    user_agent text,
    ip text,
    last_seen_at datetime,
    expires_at datetime
);

CREATE TABLE auth_tokens (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    purpose text NOT NULL,
    token_hash text NOT NULL,
    payload text,
    expires_at datetime,
    used_at datetime
);

CREATE TABLE user_blocks (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    blocker_id integer NOT NULL,
    blocked_id integer NOT NULL,
    CONSTRAINT fk_user_blocks_blocked FOREIGN KEY (blocked_id) REFERENCES users(id)
);

CREATE TABLE addresses (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    full_name text NOT NULL,
    phone text,
    line1 text NOT NULL,
    line2 text,
    city text NOT NULL,
    region text,
    postcode text,
    country text NOT NULL,
    is_default numeric NOT NULL DEFAULT false
);

CREATE TABLE privacy_requests (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    kind text NOT NULL,
    status text NOT NULL DEFAULT "pending",
    due_at datetime,
    completed_at datetime,
    file_path text,
    CONSTRAINT fk_privacy_requests_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE categories (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    slug text NOT NULL,
    name text NOT NULL,
    icon text NOT NULL DEFAULT "sparkles",
    description text,
    position integer NOT NULL DEFAULT 0,
    active numeric NOT NULL
);

CREATE TABLE plans (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    code text NOT NULL,
    name text NOT NULL,
    description text,
    fee_bps integer NOT NULL,
    processing_bps integer NOT NULL,
    processing_fixed integer NOT NULL DEFAULT 0,
    is_default numeric NOT NULL DEFAULT false,
    active numeric NOT NULL,
    position integer NOT NULL DEFAULT 0
);

CREATE TABLE creators (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    slug text NOT NULL,
    name text NOT NULL,
    tagline text,
    about_html text,
    avatar_url text,
    cover_url text,
    intro_video text,
    accent_color text NOT NULL DEFAULT "#176B55",
    layout text NOT NULL DEFAULT "grid",
    currency text NOT NULL DEFAULT "USD",
    country text DEFAULT "VN",
    category_id integer,
    tags text,
    status text NOT NULL DEFAULT "draft",
    status_reason text,
    published_at datetime,
    is_verified numeric NOT NULL DEFAULT false,
    is_featured numeric NOT NULL DEFAULT false,
    is_adult numeric NOT NULL DEFAULT false,
    show_member_count numeric NOT NULL,
    show_earnings numeric NOT NULL DEFAULT false,
    comment_policy text NOT NULL DEFAULT "members",
    message_policy text NOT NULL DEFAULT "members",
    blocked_words text,
    hold_links numeric NOT NULL,
    allow_gifts numeric NOT NULL,
    allow_discovery numeric NOT NULL,
    welcome_message text,
    plan_id integer,
    billing_paused_to datetime,
    auto_payout numeric NOT NULL DEFAULT false,
    member_count integer NOT NULL DEFAULT 0,
    paid_count integer NOT NULL DEFAULT 0,
    post_count integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_creators_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_creators_category FOREIGN KEY (category_id) REFERENCES categories(id),
    CONSTRAINT fk_creators_plan FOREIGN KEY (plan_id) REFERENCES plans(id)
);

CREATE TABLE creator_links (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    label text NOT NULL,
    url text NOT NULL,
    position integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_creators_links FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE creator_team_members (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    user_id integer,
    email text NOT NULL,
    role text NOT NULL,
    token_hash text,
    accepted_at datetime,
    CONSTRAINT fk_creator_team_members_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_creator_team_members_creator FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE creator_recommendations (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    recommended_id integer NOT NULL,
    note text,
    CONSTRAINT fk_creator_recommendations_recommended FOREIGN KEY (recommended_id) REFERENCES creators(id)
);

CREATE TABLE goals (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    kind text NOT NULL,
    title text NOT NULL,
    description text,
    target integer NOT NULL,
    reached_at datetime
);

CREATE TABLE milestones (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    kind text NOT NULL,
    value integer NOT NULL
);

CREATE TABLE verifications (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    kind text NOT NULL,
    legal_name text NOT NULL,
    entity_type text,
    country text,
    tax_form text,
    secret_enc text,
    last4 text,
    document_id text,
    status text NOT NULL DEFAULT "pending",
    note text,
    reviewed_by integer,
    reviewed_at datetime,
    CONSTRAINT fk_verifications_creator FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE referrals (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    referrer_id integer NOT NULL,
    user_id integer NOT NULL,
    status text NOT NULL DEFAULT "joined",
    rewarded_at datetime,
    CONSTRAINT fk_referrals_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE benefits (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    title text NOT NULL,
    description text,
    kind text NOT NULL DEFAULT "digital",
    deliverable numeric NOT NULL DEFAULT false
);

CREATE TABLE tiers (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    name text NOT NULL,
    description text,
    price_minor integer NOT NULL,
    annual_enabled numeric NOT NULL DEFAULT false,
    annual_discount integer NOT NULL DEFAULT 0,
    trial_days integer NOT NULL DEFAULT 0,
    seat_limit integer NOT NULL DEFAULT 0,
    image_url text,
    position integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT "draft",
    needs_shipping numeric NOT NULL DEFAULT false,
    recommended numeric NOT NULL DEFAULT false,
    welcome_message text,
    CONSTRAINT fk_creators_tiers FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE tier_benefits (
    tier_id integer,
    benefit_id integer,
    PRIMARY KEY (tier_id,benefit_id),
    CONSTRAINT fk_tier_benefits_tier FOREIGN KEY (tier_id) REFERENCES tiers(id),
    CONSTRAINT fk_tier_benefits_benefit FOREIGN KEY (benefit_id) REFERENCES benefits(id)
);

CREATE TABLE payment_methods (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    gateway text NOT NULL,
    token text NOT NULL,
    brand text,
    last4 text,
    exp_month integer,
    exp_year integer,
    is_default numeric NOT NULL DEFAULT false
);

CREATE TABLE promotions (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    title text NOT NULL,
    kind text NOT NULL,
    scope text NOT NULL DEFAULT "membership",
    code text,
    tier_id integer,
    percent_off integer NOT NULL DEFAULT 0,
    periods integer NOT NULL,
    trial_days integer NOT NULL DEFAULT 0,
    max_redemptions integer NOT NULL DEFAULT 0,
    redeemed integer NOT NULL DEFAULT 0,
    starts_at datetime,
    ends_at datetime,
    active numeric NOT NULL,
    retention numeric NOT NULL DEFAULT false,
    CONSTRAINT fk_promotions_tier FOREIGN KEY (tier_id) REFERENCES tiers(id)
);

CREATE TABLE promotion_redemptions (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    promotion_id integer NOT NULL,
    user_id integer NOT NULL,
    saved_minor integer NOT NULL DEFAULT 0
);

CREATE TABLE memberships (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    creator_id integer NOT NULL,
    tier_id integer,
    kind text NOT NULL,
    status text NOT NULL,
    cadence text NOT NULL DEFAULT "monthly",
    price_minor integer NOT NULL DEFAULT 0,
    currency text,
    joined_at datetime,
    period_start datetime,
    period_end datetime,
    ended_at datetime,
    paused_until datetime,
    cancel_at_end numeric NOT NULL DEFAULT false,
    pending_tier_id integer,
    pending_price integer NOT NULL DEFAULT 0,
    trial_used numeric NOT NULL DEFAULT false,
    payment_method_id integer,
    retry_count integer NOT NULL DEFAULT 0,
    next_retry_at datetime,
    promotion_id integer,
    discount_pct integer NOT NULL DEFAULT 0,
    discount_left integer NOT NULL DEFAULT 0,
    lifetime_minor integer NOT NULL DEFAULT 0,
    address_id integer,
    creator_note text,
    email_posts numeric NOT NULL,
    notify_posts numeric NOT NULL,
    is_blocked numeric NOT NULL DEFAULT false,
    CONSTRAINT fk_memberships_tier FOREIGN KEY (tier_id) REFERENCES tiers(id),
    CONSTRAINT fk_memberships_address FOREIGN KEY (address_id) REFERENCES addresses(id),
    CONSTRAINT fk_memberships_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_memberships_creator FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE membership_events (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    membership_id integer NOT NULL,
    creator_id integer NOT NULL,
    user_id integer NOT NULL,
    kind text NOT NULL,
    tier_id integer,
    from_tier_id integer,
    amount_minor integer NOT NULL DEFAULT 0,
    note text,
    CONSTRAINT fk_membership_events_tier FOREIGN KEY (tier_id) REFERENCES tiers(id),
    CONSTRAINT fk_membership_events_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE exit_surveys (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    membership_id integer NOT NULL,
    user_id integer NOT NULL,
    reason text NOT NULL,
    comment text,
    CONSTRAINT fk_exit_surveys_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE segments (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    name text NOT NULL,
    query text NOT NULL
);

CREATE TABLE benefit_deliveries (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    benefit_id integer NOT NULL,
    membership_id integer NOT NULL,
    period text NOT NULL,
    tracking text,
    delivered_by integer
);

CREATE TABLE automations (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    trigger text NOT NULL,
    delay_days integer NOT NULL DEFAULT 0,
    subject text NOT NULL,
    body text NOT NULL,
    promotion_id integer,
    enabled numeric NOT NULL,
    sent_count integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_automations_promotion FOREIGN KEY (promotion_id) REFERENCES promotions(id)
);

CREATE TABLE automation_runs (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    automation_id integer NOT NULL,
    event_id integer NOT NULL
);

CREATE TABLE media (
    id text,
    created_at datetime,
    user_id integer NOT NULL,
    creator_id integer,
    kind text NOT NULL,
    name text NOT NULL,
    mime text NOT NULL,
    size integer NOT NULL,
    path text NOT NULL,
    poster_path text,
    captions_path text,
    width integer,
    height integer,
    duration integer,
    alt text,
    is_public numeric NOT NULL DEFAULT false,
    PRIMARY KEY (id)
);

CREATE TABLE tags (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    slug text NOT NULL,
    name text NOT NULL
);

CREATE TABLE niches (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    slug text NOT NULL,
    name text NOT NULL,
    description text,
    cover_url text,
    rules text,
    category_id integer,
    created_by integer,
    status text NOT NULL DEFAULT "active",
    member_count integer NOT NULL DEFAULT 0,
    post_count integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_niches_category FOREIGN KEY (category_id) REFERENCES categories(id)
);

CREATE TABLE niche_members (
    niche_id integer,
    user_id integer,
    role text NOT NULL DEFAULT "member",
    created_at datetime,
    PRIMARY KEY (niche_id,user_id)
);

CREATE TABLE posts (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    author_id integer NOT NULL,
    kind text NOT NULL,
    title text,
    body_html text,
    teaser text,
    cover_url text,
    embed_url text,
    status text NOT NULL DEFAULT "draft",
    access text NOT NULL DEFAULT "public",
    price_minor integer NOT NULL DEFAULT 0,
    publish_at datetime,
    published_at datetime,
    public_at datetime,
    is_drop numeric NOT NULL DEFAULT false,
    is_pinned numeric NOT NULL DEFAULT false,
    is_adult numeric NOT NULL DEFAULT false,
    allow_comments numeric NOT NULL,
    email_members numeric NOT NULL,
    notified_at datetime,
    season integer NOT NULL DEFAULT 0,
    episode integer NOT NULL DEFAULT 0,
    duration integer NOT NULL DEFAULT 0,
    import_id text,
    niche_id integer,
    source_post_id integer,
    like_count integer NOT NULL DEFAULT 0,
    comment_count integer NOT NULL DEFAULT 0,
    view_count integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_posts_creator FOREIGN KEY (creator_id) REFERENCES creators(id),
    CONSTRAINT fk_posts_niche FOREIGN KEY (niche_id) REFERENCES niches(id),
    CONSTRAINT fk_posts_source_post FOREIGN KEY (source_post_id) REFERENCES posts(id)
);

CREATE TABLE post_tags (
    post_id integer,
    tag_id integer,
    PRIMARY KEY (post_id,tag_id),
    CONSTRAINT fk_post_tags_post FOREIGN KEY (post_id) REFERENCES posts(id),
    CONSTRAINT fk_post_tags_tag FOREIGN KEY (tag_id) REFERENCES tags(id)
);

CREATE TABLE post_tiers (
    post_id integer,
    tier_id integer,
    PRIMARY KEY (post_id,tier_id),
    CONSTRAINT fk_post_tiers_post FOREIGN KEY (post_id) REFERENCES posts(id),
    CONSTRAINT fk_post_tiers_tier FOREIGN KEY (tier_id) REFERENCES tiers(id)
);

CREATE TABLE post_media (
    post_id integer,
    media_id text,
    role text NOT NULL DEFAULT "main",
    position integer NOT NULL DEFAULT 0,
    PRIMARY KEY (post_id,media_id),
    CONSTRAINT fk_post_media_media FOREIGN KEY (media_id) REFERENCES media(id),
    CONSTRAINT fk_posts_media FOREIGN KEY (post_id) REFERENCES posts(id)
);

CREATE TABLE post_collaborators (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    post_id integer NOT NULL,
    creator_id integer NOT NULL,
    status text NOT NULL DEFAULT "pending",
    CONSTRAINT fk_post_collaborators_creator FOREIGN KEY (creator_id) REFERENCES creators(id),
    CONSTRAINT fk_posts_collaborators FOREIGN KEY (post_id) REFERENCES posts(id)
);

CREATE TABLE collections (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    title text NOT NULL,
    description text,
    cover_url text,
    position integer NOT NULL DEFAULT 0,
    is_published numeric NOT NULL,
    CONSTRAINT fk_collections_creator FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE collection_posts (
    collection_id integer,
    post_id integer,
    position integer NOT NULL DEFAULT 0,
    PRIMARY KEY (collection_id,post_id)
);

CREATE TABLE polls (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    post_id integer NOT NULL,
    multi_choice numeric NOT NULL DEFAULT false,
    ends_at datetime,
    CONSTRAINT fk_posts_poll FOREIGN KEY (post_id) REFERENCES posts(id)
);

CREATE TABLE poll_options (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    poll_id integer NOT NULL,
    label text NOT NULL,
    position integer NOT NULL DEFAULT 0,
    vote_count integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_polls_options FOREIGN KEY (poll_id) REFERENCES polls(id)
);

CREATE TABLE poll_votes (
    poll_id integer,
    option_id integer,
    user_id integer,
    created_at datetime,
    PRIMARY KEY (poll_id,option_id,user_id)
);

CREATE TABLE livestreams (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    post_id integer NOT NULL,
    starts_at datetime,
    status text NOT NULL DEFAULT "scheduled",
    stream_url text,
    replay_url text,
    qa_enabled numeric NOT NULL,
    chat_enabled numeric NOT NULL,
    started_at datetime,
    ended_at datetime,
    peak_viewers integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_posts_live FOREIGN KEY (post_id) REFERENCES posts(id)
);

CREATE TABLE live_questions (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    post_id integer NOT NULL,
    user_id integer NOT NULL,
    body text NOT NULL,
    votes integer NOT NULL DEFAULT 0,
    answered numeric NOT NULL DEFAULT false,
    CONSTRAINT fk_live_questions_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE live_question_votes (
    question_id integer,
    user_id integer,
    PRIMARY KEY (question_id,user_id)
);

CREATE TABLE comments (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    post_id integer NOT NULL,
    user_id integer NOT NULL,
    parent_id integer,
    body text NOT NULL,
    like_count integer NOT NULL DEFAULT 0,
    is_pinned numeric NOT NULL DEFAULT false,
    loved numeric NOT NULL DEFAULT false,
    status text NOT NULL DEFAULT "visible",
    edited_at datetime,
    CONSTRAINT fk_comments_post FOREIGN KEY (post_id) REFERENCES posts(id),
    CONSTRAINT fk_comments_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE likes (
    user_id integer,
    target_type text,
    target_id integer,
    created_at datetime,
    PRIMARY KEY (user_id,target_type,target_id)
);

CREATE TABLE bookmarks (
    user_id integer,
    post_id integer,
    created_at datetime,
    PRIMARY KEY (user_id,post_id)
);

CREATE TABLE boosts (
    creator_id integer,
    post_id integer,
    created_at datetime,
    PRIMARY KEY (creator_id,post_id),
    CONSTRAINT fk_boosts_creator FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE page_views (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    day text NOT NULL,
    creator_id integer NOT NULL,
    post_id integer NOT NULL DEFAULT 0,
    visitor text NOT NULL,
    source text NOT NULL DEFAULT "direct"
);

CREATE TABLE progresses (
    user_id integer,
    post_id integer,
    seconds integer NOT NULL DEFAULT 0,
    total integer NOT NULL DEFAULT 0,
    updated_at datetime,
    PRIMARY KEY (user_id,post_id),
    CONSTRAINT fk_progresses_post FOREIGN KEY (post_id) REFERENCES posts(id)
);

CREATE TABLE conversations (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    user_id integer NOT NULL,
    last_message text,
    last_at datetime,
    user_unread integer NOT NULL DEFAULT 0,
    creator_unread integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_conversations_creator FOREIGN KEY (creator_id) REFERENCES creators(id),
    CONSTRAINT fk_conversations_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE broadcasts (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    author_id integer NOT NULL,
    audience text NOT NULL,
    tier_id integer,
    body text NOT NULL,
    recipients integer NOT NULL DEFAULT 0
);

CREATE TABLE messages (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    conversation_id integer NOT NULL,
    sender_id integer NOT NULL,
    from_creator numeric NOT NULL DEFAULT false,
    body text NOT NULL,
    media_id text,
    broadcast_id integer,
    deleted_at datetime,
    CONSTRAINT fk_messages_media FOREIGN KEY (media_id) REFERENCES media(id)
);

CREATE TABLE chats (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    name text NOT NULL,
    description text,
    access text NOT NULL DEFAULT "members",
    position integer NOT NULL DEFAULT 0,
    slow_mode integer NOT NULL DEFAULT 0,
    read_only numeric NOT NULL DEFAULT false,
    archived numeric NOT NULL DEFAULT false,
    last_at datetime,
    CONSTRAINT fk_chats_creator FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE chat_tiers (
    chat_id integer,
    tier_id integer,
    PRIMARY KEY (chat_id,tier_id),
    CONSTRAINT fk_chat_tiers_chat FOREIGN KEY (chat_id) REFERENCES chats(id),
    CONSTRAINT fk_chat_tiers_tier FOREIGN KEY (tier_id) REFERENCES tiers(id)
);

CREATE TABLE chat_messages (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    chat_id integer,
    post_id integer,
    user_id integer NOT NULL,
    reply_to_id integer,
    body text NOT NULL,
    media_id text,
    is_pinned numeric NOT NULL DEFAULT false,
    deleted_at datetime,
    CONSTRAINT fk_chat_messages_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_chat_messages_reply_to FOREIGN KEY (reply_to_id) REFERENCES chat_messages(id),
    CONSTRAINT fk_chat_messages_media FOREIGN KEY (media_id) REFERENCES media(id)
);

CREATE TABLE chat_reactions (
    message_id integer,
    user_id integer,
    emoji text,
    PRIMARY KEY (message_id,user_id,emoji)
);

CREATE TABLE chat_reads (
    chat_id integer,
    user_id integer,
    last_read integer NOT NULL DEFAULT 0,
    muted numeric NOT NULL DEFAULT false,
    PRIMARY KEY (chat_id,user_id)
);

CREATE TABLE chat_bans (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    user_id integer NOT NULL,
    until datetime,
    reason text,
    CONSTRAINT fk_chat_bans_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE notifications (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    kind text NOT NULL,
    actor_id integer,
    params text,
    url text,
    read_at datetime,
    CONSTRAINT fk_notifications_actor FOREIGN KEY (actor_id) REFERENCES users(id)
);

CREATE TABLE payments (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    invoice text NOT NULL,
    user_id integer NOT NULL,
    creator_id integer NOT NULL,
    kind text NOT NULL,
    cadence text,
    tier_id integer,
    item_id integer,
    description text,
    currency text NOT NULL,
    subtotal integer NOT NULL,
    discount integer NOT NULL DEFAULT 0,
    tax integer NOT NULL DEFAULT 0,
    tax_name text,
    total integer NOT NULL,
    platform_fee integer NOT NULL DEFAULT 0,
    processing_fee integer NOT NULL DEFAULT 0,
    creator_net integer NOT NULL DEFAULT 0,
    refunded integer NOT NULL DEFAULT 0,
    status text NOT NULL,
    gateway text,
    gateway_ref text,
    method_label text,
    failure_reason text,
    CONSTRAINT fk_payments_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_payments_creator FOREIGN KEY (creator_id) REFERENCES creators(id),
    CONSTRAINT fk_payments_tier FOREIGN KEY (tier_id) REFERENCES tiers(id)
);

CREATE TABLE refunds (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    payment_id integer NOT NULL,
    amount integer NOT NULL,
    reason text,
    issued_by integer,
    gateway_ref text
);

CREATE TABLE disputes (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    payment_id integer NOT NULL,
    reason text NOT NULL,
    evidence text,
    status text NOT NULL DEFAULT "open",
    resolved_at datetime,
    CONSTRAINT fk_disputes_payment FOREIGN KEY (payment_id) REFERENCES payments(id)
);

CREATE TABLE ledger_entries (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    kind text NOT NULL,
    amount integer NOT NULL,
    currency text NOT NULL,
    payment_id integer,
    payout_id integer,
    description text,
    available_at datetime
);

CREATE TABLE payout_methods (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    kind text NOT NULL,
    holder_name text NOT NULL,
    bank_name text,
    account_enc text NOT NULL,
    last4 text,
    is_default numeric NOT NULL DEFAULT false
);

CREATE TABLE payouts (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    amount integer NOT NULL,
    fee integer NOT NULL DEFAULT 0,
    currency text NOT NULL,
    method_id integer,
    method_label text,
    status text NOT NULL DEFAULT "requested",
    reference text,
    note text,
    processed_by integer,
    processed_at datetime,
    automatic numeric NOT NULL DEFAULT false,
    CONSTRAINT fk_payouts_creator FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE products (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    title text NOT NULL,
    description text,
    kind text NOT NULL DEFAULT "download",
    price_minor integer NOT NULL,
    cover_url text,
    collection_id integer,
    member_percent integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT "draft",
    is_adult numeric NOT NULL DEFAULT false,
    sales_count integer NOT NULL DEFAULT 0,
    CONSTRAINT fk_products_creator FOREIGN KEY (creator_id) REFERENCES creators(id),
    CONSTRAINT fk_products_collection FOREIGN KEY (collection_id) REFERENCES collections(id)
);

CREATE TABLE product_media (
    product_id integer,
    media_id text,
    PRIMARY KEY (product_id,media_id),
    CONSTRAINT fk_product_media_product FOREIGN KEY (product_id) REFERENCES products(id),
    CONSTRAINT fk_product_media_media FOREIGN KEY (media_id) REFERENCES media(id)
);

CREATE TABLE purchases (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    creator_id integer NOT NULL,
    item_type text NOT NULL,
    item_id integer NOT NULL,
    payment_id integer NOT NULL,
    active numeric NOT NULL,
    CONSTRAINT fk_purchases_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE gifts (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    tier_id integer NOT NULL,
    buyer_id integer NOT NULL,
    months integer NOT NULL,
    code text NOT NULL,
    recipient_email text,
    message text,
    from_creator numeric NOT NULL DEFAULT false,
    status text NOT NULL DEFAULT "active",
    payment_id integer,
    redeemed_by integer,
    redeemed_at datetime,
    expires_at datetime,
    CONSTRAINT fk_gifts_creator FOREIGN KEY (creator_id) REFERENCES creators(id),
    CONSTRAINT fk_gifts_tier FOREIGN KEY (tier_id) REFERENCES tiers(id),
    CONSTRAINT fk_gifts_buyer FOREIGN KEY (buyer_id) REFERENCES users(id)
);

CREATE TABLE currencies (
    code text,
    name text NOT NULL,
    rate_to_usd real NOT NULL,
    min_price integer NOT NULL,
    min_payout integer NOT NULL,
    active numeric NOT NULL,
    PRIMARY KEY (code)
);

CREATE TABLE tax_rates (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    country text NOT NULL,
    name text NOT NULL,
    rate_bps integer NOT NULL,
    active numeric NOT NULL
);

CREATE TABLE audit_logs (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    actor_id integer,
    action text NOT NULL,
    target_type text,
    target_id integer,
    detail text,
    ip text,
    CONSTRAINT fk_audit_logs_actor FOREIGN KEY (actor_id) REFERENCES users(id)
);

CREATE TABLE reports (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    reporter_id integer,
    target_type text NOT NULL,
    target_id integer NOT NULL,
    creator_id integer,
    reason text NOT NULL,
    details text,
    excerpt text,
    url text,
    status text NOT NULL DEFAULT "open",
    resolution text,
    handled_by integer,
    handled_at datetime,
    CONSTRAINT fk_reports_reporter FOREIGN KEY (reporter_id) REFERENCES users(id),
    CONSTRAINT fk_reports_handler FOREIGN KEY (handled_by) REFERENCES users(id)
);

CREATE TABLE strikes (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    report_id integer,
    reason text NOT NULL,
    issued_by integer,
    expires_at datetime,
    appeal_text text,
    appeal_status text,
    appeal_reply text,
    CONSTRAINT fk_strikes_creator FOREIGN KEY (creator_id) REFERENCES creators(id)
);

CREATE TABLE blocked_terms (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    term text NOT NULL,
    action text NOT NULL DEFAULT "hold"
);

CREATE TABLE support_tickets (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    subject text NOT NULL,
    category text NOT NULL,
    priority text NOT NULL DEFAULT "normal",
    status text NOT NULL DEFAULT "open",
    payment_id integer,
    assignee_id integer,
    CONSTRAINT fk_support_tickets_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_support_tickets_assignee FOREIGN KEY (assignee_id) REFERENCES users(id)
);

CREATE TABLE ticket_messages (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    ticket_id integer NOT NULL,
    user_id integer NOT NULL,
    body text NOT NULL,
    is_staff numeric NOT NULL DEFAULT false,
    internal numeric NOT NULL DEFAULT false,
    CONSTRAINT fk_ticket_messages_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_support_tickets_messages FOREIGN KEY (ticket_id) REFERENCES support_tickets(id)
);

CREATE TABLE settings (
    key text,
    value text,
    updated_at datetime,
    PRIMARY KEY (key)
);

CREATE TABLE feature_flags (
    key text,
    description text,
    enabled numeric NOT NULL,
    rollout integer NOT NULL,
    updated_at datetime,
    PRIMARY KEY (key)
);

CREATE TABLE articles (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    kind text NOT NULL,
    slug text NOT NULL,
    title text NOT NULL,
    section text,
    excerpt text,
    body_html text,
    published numeric NOT NULL DEFAULT false,
    position integer NOT NULL DEFAULT 0,
    author_id integer,
    helpful integer NOT NULL DEFAULT 0,
    unhelpful integer NOT NULL DEFAULT 0
);

CREATE TABLE announcements (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    title text NOT NULL,
    body text,
    link_url text,
    audience text NOT NULL DEFAULT "all",
    level text NOT NULL DEFAULT "info",
    starts_at datetime,
    ends_at datetime,
    active numeric NOT NULL
);

CREATE TABLE email_templates (
    key text,
    name text NOT NULL,
    subject text NOT NULL,
    body text NOT NULL,
    updated_at datetime,
    PRIMARY KEY (key)
);

CREATE TABLE emails (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    recipient text NOT NULL,
    subject text NOT NULL,
    html text NOT NULL,
    kind text,
    status text NOT NULL DEFAULT "queued",
    attempts integer NOT NULL DEFAULT 0,
    next_at datetime,
    sent_at datetime,
    error text
);

CREATE TABLE job_runs (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    name text NOT NULL,
    status text NOT NULL,
    affected integer,
    millis integer,
    error text
);

CREATE TABLE o_auth_clients (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    name text NOT NULL,
    description text,
    client_id text NOT NULL,
    secret_hash text NOT NULL,
    redirect_uris text,
    active numeric NOT NULL,
    CONSTRAINT fk_o_auth_clients_user FOREIGN KEY (user_id) REFERENCES users(id)
);

CREATE TABLE o_auth_codes (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    code_hash text NOT NULL,
    client_id integer NOT NULL,
    user_id integer NOT NULL,
    scopes text,
    redirect_uri text,
    code_challenge text,
    expires_at datetime,
    used_at datetime
);

CREATE TABLE api_tokens (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    client_id integer,
    name text,
    prefix text,
    token_hash text NOT NULL,
    refresh_hash text,
    scopes text,
    expires_at datetime,
    last_used_at datetime,
    revoked_at datetime,
    CONSTRAINT fk_api_tokens_user FOREIGN KEY (user_id) REFERENCES users(id),
    CONSTRAINT fk_api_tokens_client FOREIGN KEY (client_id) REFERENCES o_auth_clients(id)
);

CREATE TABLE webhooks (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    creator_id integer NOT NULL,
    url text NOT NULL,
    events text,
    secret_enc text,
    format text NOT NULL DEFAULT "json",
    active numeric NOT NULL,
    failures integer NOT NULL DEFAULT 0
);

CREATE TABLE webhook_deliveries (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    webhook_id integer NOT NULL,
    event text NOT NULL,
    payload text NOT NULL,
    status text NOT NULL DEFAULT "queued",
    code integer,
    attempts integer NOT NULL DEFAULT 0,
    next_at datetime,
    error text,
    CONSTRAINT fk_webhook_deliveries_webhook FOREIGN KEY (webhook_id) REFERENCES webhooks(id)
);

CREATE TABLE feed_tokens (
    id integer PRIMARY KEY AUTOINCREMENT,
    created_at datetime,
    updated_at datetime,
    user_id integer NOT NULL,
    creator_id integer NOT NULL,
    token text NOT NULL
);

CREATE UNIQUE INDEX idx_staff_roles_name ON staff_roles(name);

CREATE INDEX idx_staff_roles_created_at ON staff_roles(created_at);

CREATE INDEX idx_users_referred_by ON users(referred_by);

CREATE INDEX idx_users_staff_role_id ON users(staff_role_id);

CREATE INDEX idx_users_status ON users(status);

CREATE UNIQUE INDEX idx_users_username ON users(username);

CREATE UNIQUE INDEX idx_users_email ON users(email);

CREATE INDEX idx_users_created_at ON users(created_at);

CREATE UNIQUE INDEX idx_identity ON user_identities(provider,subject);

CREATE INDEX idx_user_identities_user_id ON user_identities(user_id);

CREATE INDEX idx_user_identities_created_at ON user_identities(created_at);

CREATE INDEX idx_sessions_expires_at ON sessions(expires_at);

CREATE INDEX idx_sessions_user_id ON sessions(user_id);

CREATE UNIQUE INDEX idx_sessions_token_hash ON sessions(token_hash);

CREATE INDEX idx_sessions_created_at ON sessions(created_at);

CREATE UNIQUE INDEX idx_auth_tokens_token_hash ON auth_tokens(token_hash);

CREATE INDEX idx_auth_tokens_purpose ON auth_tokens(purpose);

CREATE INDEX idx_auth_tokens_user_id ON auth_tokens(user_id);

CREATE INDEX idx_auth_tokens_created_at ON auth_tokens(created_at);

CREATE INDEX idx_user_blocks_blocked_id ON user_blocks(blocked_id);

CREATE UNIQUE INDEX idx_block ON user_blocks(blocker_id,blocked_id);

CREATE INDEX idx_user_blocks_created_at ON user_blocks(created_at);

CREATE INDEX idx_addresses_user_id ON addresses(user_id);

CREATE INDEX idx_addresses_created_at ON addresses(created_at);

CREATE INDEX idx_privacy_requests_status ON privacy_requests(status);

CREATE INDEX idx_privacy_requests_user_id ON privacy_requests(user_id);

CREATE INDEX idx_privacy_requests_created_at ON privacy_requests(created_at);

CREATE UNIQUE INDEX idx_categories_slug ON categories(slug);

CREATE INDEX idx_categories_created_at ON categories(created_at);

CREATE UNIQUE INDEX idx_plans_code ON plans(code);

CREATE INDEX idx_plans_created_at ON plans(created_at);

CREATE INDEX idx_creators_is_adult ON creators(is_adult);

CREATE INDEX idx_creators_is_featured ON creators(is_featured);

CREATE INDEX idx_creators_status ON creators(status);

CREATE INDEX idx_creators_category_id ON creators(category_id);

CREATE UNIQUE INDEX idx_creators_slug ON creators(slug);

CREATE UNIQUE INDEX idx_creators_user_id ON creators(user_id);

CREATE INDEX idx_creators_created_at ON creators(created_at);

CREATE INDEX idx_creator_links_creator_id ON creator_links(creator_id);

CREATE INDEX idx_creator_links_created_at ON creator_links(created_at);

CREATE INDEX idx_creator_team_members_token_hash ON creator_team_members(token_hash);

CREATE INDEX idx_creator_team_members_user_id ON creator_team_members(user_id);

CREATE INDEX idx_creator_team_members_creator_id ON creator_team_members(creator_id);

CREATE INDEX idx_creator_team_members_created_at ON creator_team_members(created_at);

CREATE UNIQUE INDEX idx_reco ON creator_recommendations(creator_id,recommended_id);

CREATE INDEX idx_creator_recommendations_created_at ON creator_recommendations(created_at);

CREATE INDEX idx_goals_creator_id ON goals(creator_id);

CREATE INDEX idx_goals_created_at ON goals(created_at);

CREATE UNIQUE INDEX idx_milestone ON milestones(creator_id,kind,value);

CREATE INDEX idx_milestones_created_at ON milestones(created_at);

CREATE INDEX idx_verifications_status ON verifications(status);

CREATE INDEX idx_verifications_kind ON verifications(kind);

CREATE INDEX idx_verifications_creator_id ON verifications(creator_id);

CREATE INDEX idx_verifications_created_at ON verifications(created_at);

CREATE UNIQUE INDEX idx_referrals_user_id ON referrals(user_id);

CREATE INDEX idx_referrals_referrer_id ON referrals(referrer_id);

CREATE INDEX idx_referrals_created_at ON referrals(created_at);

CREATE INDEX idx_benefits_creator_id ON benefits(creator_id);

CREATE INDEX idx_benefits_created_at ON benefits(created_at);

CREATE INDEX idx_tiers_status ON tiers(status);

CREATE INDEX idx_tiers_creator_id ON tiers(creator_id);

CREATE INDEX idx_tiers_created_at ON tiers(created_at);

CREATE INDEX idx_payment_methods_user_id ON payment_methods(user_id);

CREATE INDEX idx_payment_methods_created_at ON payment_methods(created_at);

CREATE INDEX idx_promotions_code ON promotions(code);

CREATE INDEX idx_promotions_creator_id ON promotions(creator_id);

CREATE INDEX idx_promotions_created_at ON promotions(created_at);

CREATE UNIQUE INDEX idx_redemption ON promotion_redemptions(promotion_id,user_id);

CREATE INDEX idx_promotion_redemptions_created_at ON promotion_redemptions(created_at);

CREATE INDEX idx_memberships_promotion_id ON memberships(promotion_id);

CREATE INDEX idx_memberships_next_retry_at ON memberships(next_retry_at);

CREATE INDEX idx_memberships_period_end ON memberships(period_end);

CREATE INDEX idx_memberships_status ON memberships(status);

CREATE INDEX idx_memberships_kind ON memberships(kind);

CREATE INDEX idx_memberships_tier_id ON memberships(tier_id);

CREATE INDEX idx_memberships_creator_id ON memberships(creator_id);

CREATE UNIQUE INDEX idx_member ON memberships(user_id,creator_id);

CREATE INDEX idx_memberships_created_at ON memberships(created_at);

CREATE INDEX idx_membership_events_kind ON membership_events(kind);

CREATE INDEX idx_membership_events_user_id ON membership_events(user_id);

CREATE INDEX idx_membership_events_creator_id ON membership_events(creator_id);

CREATE INDEX idx_membership_events_membership_id ON membership_events(membership_id);

CREATE INDEX idx_membership_events_created_at ON membership_events(created_at);

CREATE INDEX idx_exit_surveys_membership_id ON exit_surveys(membership_id);

CREATE INDEX idx_exit_surveys_creator_id ON exit_surveys(creator_id);

CREATE INDEX idx_exit_surveys_created_at ON exit_surveys(created_at);

CREATE INDEX idx_segments_creator_id ON segments(creator_id);

CREATE INDEX idx_segments_created_at ON segments(created_at);

CREATE UNIQUE INDEX idx_delivery ON benefit_deliveries(benefit_id,membership_id,period);

CREATE INDEX idx_benefit_deliveries_created_at ON benefit_deliveries(created_at);

CREATE INDEX idx_automations_trigger ON automations(trigger);

CREATE INDEX idx_automations_creator_id ON automations(creator_id);

CREATE INDEX idx_automations_created_at ON automations(created_at);

CREATE UNIQUE INDEX idx_autorun ON automation_runs(automation_id,event_id);

CREATE INDEX idx_automation_runs_created_at ON automation_runs(created_at);

CREATE INDEX idx_media_kind ON media(kind);

CREATE INDEX idx_media_creator_id ON media(creator_id);

CREATE INDEX idx_media_user_id ON media(user_id);

CREATE INDEX idx_media_created_at ON media(created_at);

CREATE UNIQUE INDEX idx_tags_slug ON tags(slug);

CREATE INDEX idx_tags_created_at ON tags(created_at);

CREATE INDEX idx_niches_status ON niches(status);

CREATE UNIQUE INDEX idx_niches_slug ON niches(slug);

CREATE INDEX idx_niches_created_at ON niches(created_at);

CREATE INDEX idx_niche_members_user_id ON niche_members(user_id);

CREATE INDEX idx_posts_niche_id ON posts(niche_id);

CREATE INDEX idx_posts_import_id ON posts(import_id);

CREATE INDEX idx_posts_is_adult ON posts(is_adult);

CREATE INDEX idx_posts_publish_at ON posts(publish_at);

CREATE INDEX idx_posts_kind ON posts(kind);

CREATE INDEX idx_post_feed ON posts(creator_id,status,published_at);

CREATE INDEX idx_posts_created_at ON posts(created_at);

CREATE INDEX idx_post_collaborators_creator_id ON post_collaborators(creator_id);

CREATE UNIQUE INDEX idx_collab ON post_collaborators(post_id,creator_id);

CREATE INDEX idx_post_collaborators_created_at ON post_collaborators(created_at);

CREATE INDEX idx_collections_creator_id ON collections(creator_id);

CREATE INDEX idx_collections_created_at ON collections(created_at);

CREATE INDEX idx_collection_posts_post_id ON collection_posts(post_id);

CREATE UNIQUE INDEX idx_polls_post_id ON polls(post_id);

CREATE INDEX idx_polls_created_at ON polls(created_at);

CREATE INDEX idx_poll_options_poll_id ON poll_options(poll_id);

CREATE INDEX idx_poll_options_created_at ON poll_options(created_at);

CREATE INDEX idx_livestreams_status ON livestreams(status);

CREATE UNIQUE INDEX idx_livestreams_post_id ON livestreams(post_id);

CREATE INDEX idx_livestreams_created_at ON livestreams(created_at);

CREATE INDEX idx_live_questions_post_id ON live_questions(post_id);

CREATE INDEX idx_live_questions_created_at ON live_questions(created_at);

CREATE INDEX idx_comments_status ON comments(status);

CREATE INDEX idx_comments_parent_id ON comments(parent_id);

CREATE INDEX idx_comments_user_id ON comments(user_id);

CREATE INDEX idx_comments_post_id ON comments(post_id);

CREATE INDEX idx_comments_created_at ON comments(created_at);

CREATE INDEX idx_boosts_post_id ON boosts(post_id);

CREATE UNIQUE INDEX idx_view ON page_views(creator_id,post_id,visitor,day);

CREATE INDEX idx_page_views_created_at ON page_views(created_at);

CREATE INDEX idx_progresses_updated_at ON progresses(updated_at);

CREATE INDEX idx_conversations_last_at ON conversations(last_at);

CREATE INDEX idx_conversations_user_id ON conversations(user_id);

CREATE UNIQUE INDEX idx_conv ON conversations(creator_id,user_id);

CREATE INDEX idx_conversations_created_at ON conversations(created_at);

CREATE INDEX idx_broadcasts_creator_id ON broadcasts(creator_id);

CREATE INDEX idx_broadcasts_created_at ON broadcasts(created_at);

CREATE INDEX idx_messages_broadcast_id ON messages(broadcast_id);

CREATE INDEX idx_messages_conversation_id ON messages(conversation_id);

CREATE INDEX idx_messages_created_at ON messages(created_at);

CREATE INDEX idx_chats_creator_id ON chats(creator_id);

CREATE INDEX idx_chats_created_at ON chats(created_at);

CREATE INDEX idx_chat_messages_user_id ON chat_messages(user_id);

CREATE INDEX idx_chat_messages_post_id ON chat_messages(post_id);

CREATE INDEX idx_chat_messages_chat_id ON chat_messages(chat_id);

CREATE INDEX idx_chat_messages_created_at ON chat_messages(created_at);

CREATE UNIQUE INDEX idx_ban ON chat_bans(creator_id,user_id);

CREATE INDEX idx_chat_bans_created_at ON chat_bans(created_at);

CREATE INDEX idx_notif ON notifications(user_id,read_at);

CREATE INDEX idx_notifications_created_at ON notifications(created_at);

CREATE INDEX idx_payments_gateway_ref ON payments(gateway_ref);

CREATE INDEX idx_payments_status ON payments(status);

CREATE INDEX idx_payments_tier_id ON payments(tier_id);

CREATE INDEX idx_payments_kind ON payments(kind);

CREATE INDEX idx_payments_creator_id ON payments(creator_id);

CREATE INDEX idx_payments_user_id ON payments(user_id);

CREATE UNIQUE INDEX idx_payments_invoice ON payments(invoice);

CREATE INDEX idx_payments_created_at ON payments(created_at);

CREATE INDEX idx_refunds_payment_id ON refunds(payment_id);

CREATE INDEX idx_refunds_created_at ON refunds(created_at);

CREATE INDEX idx_disputes_status ON disputes(status);

CREATE UNIQUE INDEX idx_disputes_payment_id ON disputes(payment_id);

CREATE INDEX idx_disputes_created_at ON disputes(created_at);

CREATE INDEX idx_ledger_entries_payout_id ON ledger_entries(payout_id);

CREATE INDEX idx_ledger_entries_payment_id ON ledger_entries(payment_id);

CREATE INDEX idx_ledger_entries_kind ON ledger_entries(kind);

CREATE INDEX idx_ledger ON ledger_entries(creator_id,available_at);

CREATE INDEX idx_ledger_entries_created_at ON ledger_entries(created_at);

CREATE INDEX idx_payout_methods_creator_id ON payout_methods(creator_id);

CREATE INDEX idx_payout_methods_created_at ON payout_methods(created_at);

CREATE INDEX idx_payouts_status ON payouts(status);

CREATE INDEX idx_payouts_creator_id ON payouts(creator_id);

CREATE INDEX idx_payouts_created_at ON payouts(created_at);

CREATE INDEX idx_products_status ON products(status);

CREATE INDEX idx_products_creator_id ON products(creator_id);

CREATE INDEX idx_products_created_at ON products(created_at);

CREATE INDEX idx_purchases_payment_id ON purchases(payment_id);

CREATE INDEX idx_purchases_creator_id ON purchases(creator_id);

CREATE UNIQUE INDEX idx_purchase ON purchases(user_id,item_type,item_id);

CREATE INDEX idx_purchases_created_at ON purchases(created_at);

CREATE INDEX idx_gifts_status ON gifts(status);

CREATE UNIQUE INDEX idx_gifts_code ON gifts(code);

CREATE INDEX idx_gifts_buyer_id ON gifts(buyer_id);

CREATE INDEX idx_gifts_creator_id ON gifts(creator_id);

CREATE INDEX idx_gifts_created_at ON gifts(created_at);

CREATE UNIQUE INDEX idx_tax_rates_country ON tax_rates(country);

CREATE INDEX idx_tax_rates_created_at ON tax_rates(created_at);

CREATE INDEX idx_audit_target ON audit_logs(target_type,target_id);

CREATE INDEX idx_audit_logs_action ON audit_logs(action);

CREATE INDEX idx_audit_logs_actor_id ON audit_logs(actor_id);

CREATE INDEX idx_audit_logs_created_at ON audit_logs(created_at);

CREATE INDEX idx_reports_status ON reports(status);

CREATE INDEX idx_reports_creator_id ON reports(creator_id);

CREATE INDEX idx_report_target ON reports(target_type,target_id);

CREATE INDEX idx_reports_reporter_id ON reports(reporter_id);

CREATE INDEX idx_reports_created_at ON reports(created_at);

CREATE INDEX idx_strikes_creator_id ON strikes(creator_id);

CREATE INDEX idx_strikes_created_at ON strikes(created_at);

CREATE UNIQUE INDEX idx_blocked_terms_term ON blocked_terms(term);

CREATE INDEX idx_blocked_terms_created_at ON blocked_terms(created_at);

CREATE INDEX idx_support_tickets_status ON support_tickets(status);

CREATE INDEX idx_support_tickets_category ON support_tickets(category);

CREATE INDEX idx_support_tickets_user_id ON support_tickets(user_id);

CREATE INDEX idx_support_tickets_created_at ON support_tickets(created_at);

CREATE INDEX idx_ticket_messages_ticket_id ON ticket_messages(ticket_id);

CREATE INDEX idx_ticket_messages_created_at ON ticket_messages(created_at);

CREATE INDEX idx_articles_published ON articles(published);

CREATE INDEX idx_articles_section ON articles(section);

CREATE UNIQUE INDEX idx_articles_slug ON articles(slug);

CREATE INDEX idx_articles_kind ON articles(kind);

CREATE INDEX idx_articles_created_at ON articles(created_at);

CREATE INDEX idx_announcements_created_at ON announcements(created_at);

CREATE INDEX idx_email_queue ON emails(status,next_at);

CREATE INDEX idx_emails_kind ON emails(kind);

CREATE INDEX idx_emails_created_at ON emails(created_at);

CREATE INDEX idx_job_runs_name ON job_runs(name);

CREATE INDEX idx_job_runs_created_at ON job_runs(created_at);

CREATE UNIQUE INDEX idx_o_auth_clients_client_id ON o_auth_clients(client_id);

CREATE INDEX idx_o_auth_clients_user_id ON o_auth_clients(user_id);

CREATE INDEX idx_o_auth_clients_created_at ON o_auth_clients(created_at);

CREATE INDEX idx_o_auth_codes_client_id ON o_auth_codes(client_id);

CREATE UNIQUE INDEX idx_o_auth_codes_code_hash ON o_auth_codes(code_hash);

CREATE INDEX idx_o_auth_codes_created_at ON o_auth_codes(created_at);

CREATE INDEX idx_api_tokens_refresh_hash ON api_tokens(refresh_hash);

CREATE UNIQUE INDEX idx_api_tokens_token_hash ON api_tokens(token_hash);

CREATE INDEX idx_api_tokens_client_id ON api_tokens(client_id);

CREATE INDEX idx_api_tokens_user_id ON api_tokens(user_id);

CREATE INDEX idx_api_tokens_created_at ON api_tokens(created_at);

CREATE INDEX idx_webhooks_creator_id ON webhooks(creator_id);

CREATE INDEX idx_webhooks_created_at ON webhooks(created_at);

CREATE INDEX idx_hook_queue ON webhook_deliveries(status,next_at);

CREATE INDEX idx_webhook_deliveries_webhook_id ON webhook_deliveries(webhook_id);

CREATE INDEX idx_webhook_deliveries_created_at ON webhook_deliveries(created_at);

CREATE UNIQUE INDEX idx_feed_tokens_token ON feed_tokens(token);

CREATE UNIQUE INDEX idx_feed ON feed_tokens(user_id,creator_id);

CREATE INDEX idx_feed_tokens_created_at ON feed_tokens(created_at);

